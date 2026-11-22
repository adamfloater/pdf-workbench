# Contracts: Go Interfaces, HTTP API & CLI Flags (`001-merge-and-organise`)

**Authority:** Every agent implementing tasks `T001`–`T014` MUST follow the exact names, JSON keys, and CLI arguments in this document. Do not rename fields or invent alternative routes.

---

## 1. Go Package Signatures

### 1.1 `internal/safefile` (`package safefile`)

```go
package safefile

// SameFile reports whether pathA and pathB refer to the same file path,
// resolving symlinks where target exists and comparing parent +clean basename
// case-insensitively on Windows when target does not yet exist.
func SameFile(pathA, pathB string) (bool, error)

// ValidateOutputPath returns a plain-English error if outputPath is empty,
// points to an existing directory, or matches any path in inputPaths via SameFile.
func ValidateOutputPath(outputPath string, inputPaths []string) error

// NextAvailablePath returns candidate unchanged if it does not exist on disk;
// otherwise returns "<dir>/<stem> (1).pdf", "<dir>/<stem> (2).pdf", etc.
func NextAvailablePath(candidate string) string

// Publish copies validatedScratchFile to destPath via a temporary sibling file
// in filepath.Dir(destPath) followed by os.Rename (falling back to safe copy if
// rename is rejected on a network share), after re-checking ValidateOutputPath.
func Publish(validatedScratchFile string, destPath string, inputPaths []string) error
```

### 1.2 `internal/engine` (`package engine`)

```go
package engine

import (
	"context"
	"time"
)

type EngineStatus struct {
	QpdfPath    string `json:"qpdfPath"`
	QpdfVersion string `json:"qpdfVersion"`
	GsPath      string `json:"gsPath"`
	GsVersion   string `json:"gsVersion"`
}

type Runner struct {
	QpdfBin        string
	GsBin          string
	DefaultTimeout time.Duration // default 120 * time.Second
}

// Locate resolves <exeDir>/bin/qpdf.exe & gswin64c.exe on Windows (falling back
// to PATH only when PDFWB_ALLOW_PATH_FALLBACK=1 in tests), and qpdf & gs via
// exec.LookPath on non-Windows.
func Locate() (*Runner, error)

// SelfCheck runs --version on both qpdf and gs and populates EngineStatus.
func (r *Runner) SelfCheck(ctx context.Context) (*EngineStatus, error)

type EncryptionState string

const (
	EncryptionNone            EncryptionState = "none"             // qpdf --requires-password exit 2
	EncryptionOwnerRestricted EncryptionState = "owner_restricted" // qpdf --requires-password exit 3 (empty user pw)
	EncryptionUserPassword    EncryptionState = "user_password"    // qpdf --requires-password exit 0 (needs password)
)

type InspectResult struct {
	PageCount       int             `json:"pageCount"`
	EncryptionState EncryptionState `json:"encryptionState"`
}

type PageSlice struct {
	InputPath string `json:"inputPath"`
	Password  string `json:"-"`     // optional user open password; never serialised to logs
	Pages     []int  `json:"pages"` // 1-based page numbers in exact desired output order, e.g. [1, 3, 2]
}

type MergeResult struct {
	OutputPath string   `json:"outputPath"`
	PageCount  int      `json:"pageCount"`
	SizeBytes  int64    `json:"sizeBytes"`
	Warnings   []string `json:"warnings,omitempty"`
}

func (r *Runner) InspectPDF(ctx context.Context, path string, password string) (*InspectResult, error)
func (r *Runner) CheckPDF(ctx context.Context, path string) (warnings []string, err error)
func (r *Runner) MergePages(ctx context.Context, slices []PageSlice, destPath string) (*MergeResult, error)
```

### 1.3 `internal/dialog` (`package dialog`)

```go
package dialog

import "errors"

var ErrCanceled = errors.New("dialog canceled by user")

type Picker interface {
	OpenPDFs(title string) ([]string, error)
	SavePDF(title string, defaultDir string, defaultName string) (string, error)
	RevealInFolder(filePath string) error
}

func NewNativePicker() Picker
```

---

## 2. Verified `qpdf` CLI Recipes & Exit Codes

**CRITICAL — Verified against `qpdf 12.4.2` (`qpdf --help=--requires-password` & `--help=exit-status`):**

1. **Non-hanging execution rule:**
   * Always set `cmd.Stdin = nil` (`os.DevNull`).
   * Pass passwords **only** via `--password-file=<tempFile>` where `<tempFile>` is created inside the scratch dir with mode `0600`, contains `<password>\n`, and is deleted via `defer os.Remove(...)` immediately after the command exits. Never put passwords on the command line (`--password=...` leaks in process listings).

2. **Step A — Check password status (`--requires-password`):**
   * Without password: `qpdf --requires-password -- <inputPath>`
   * With supplied password: `qpdf --password-file=<pwFile> --requires-password -- <inputPath>`
   * **Exit codes (NOTE: `0` is NOT "unencrypted" here!):**
     * Exit `2` → File is **not encrypted** (`EncryptionNone`). Proceed to page count.
     * Exit `3` → File is encrypted, and supplied password (or empty password) **is valid** (`EncryptionOwnerRestricted` when password was `""`, or unlocked `EncryptionUserPassword` when password was non-empty). Proceed to page count.
     * Exit `0` → A user access password (other than supplied) **is required**! Return `InspectResult{PageCount: 0, EncryptionState: EncryptionUserPassword}` with `err == nil` when password was `""`, or return `ErrIncorrectPassword` when a non-empty password was tried.
     * Any other exit / stderr on corrupt file → Return `ErrInvalidPDF` with plain-English message.

3. **Step B — Count pages (`--show-npages`):**
   * `qpdf [--password-file=<pwFile>] --show-npages -- <inputPath>`
   * Stdout trims to integer `N` (`>= 1`). Exit `0` or `3` accepted; exit `2` returns `ErrInvalidPDF`.

4. **Step C — Merge & slice pages into scratch output:**
   * If any input slice carries a `Password != ""` (or `EncryptionOwnerRestricted` causes assembly restriction errors), first decrypt that source into a temporary scratch copy (`qpdf [--password-file=<pwFile>] --decrypt -- <inputPath> <scratchUnlockedN.pdf>`) — this never touches the original input file and lets `qpdf --pages` combine multiple differently-encrypted inputs cleanly without password clashes!
   * Assemble pages in exact requested order:
     `qpdf --empty --pages <file1> <csvPages1> <file2> <csvPages2> ... -- <scratchMerged.pdf>`
     *(Example: `Slices: [{A.pdf, [1,3]}, {B.pdf, [2]}, {A.pdf, [4]}]` → `qpdf --empty --pages A.pdf 1,3 B.pdf 2 A.pdf 4 -- scratchMerged.pdf`)*
   * Exit `0` = clean; Exit `3` = succeeded with recoverable warnings (collect plain-English warning note); Exit `2` = failed.

5. **Step D — Independent structural check before publish:**
   * `qpdf --check -- <scratchMerged.pdf>` (exit `0` or `3` required; exit `2` aborts publish) AND `--show-npages` MUST equal `sum(len(slice.Pages))`.
   * Call `safefile.Publish(scratchMerged, destPath, allOriginalInputPaths)`.

---

## 3. Loopback HTTP & JSON Contract (`internal/server`)

### Security & Headers
* Listener binds `127.0.0.1:0` (unless `--addr 127.0.0.1:<port>` passed in dev).
* `GET /` serves `index.html` with `<meta name="workbench-token" content="<32-byte-hex-random>">` injected and `Content-Security-Policy: default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'`.
* Every `/api/*` request MUST carry header `X-Workbench-Token: <token>` (except `GET /api/pdf` ONLY if fetched via `fetch()` with `X-Workbench-Token` — **require `X-Workbench-Token` on ALL `/api/*` routes**, since `PDF.js` `getDocument({ url, httpHeaders: { 'X-Workbench-Token': token } })` supports custom headers natively!). Missing/wrong token returns `403 Forbidden`.
* Error responses on all `/api/*` endpoints use JSON:
  ```json
  { "error": "Plain-English UK message suitable for direct display in the UI.", "code": "INVALID_PDF" }
  ```

### Endpoints

1. **`GET /api/health`** → `200 OK`
   ```json
   {
     "version": "0.1.0",
     "engines": {
       "qpdfVersion": "12.4.2",
       "gsVersion": "10.08.0"
     }
   }
   ```

2. **`POST /api/pick-files`** (opens native OS multi-PDF picker, inspects selected files, registers them in session memory)
   * Request body: `{}`
   * Response `200 OK` (if user cancels OS dialogue, returns `{"canceled": true, "documents": []}` — NOT an error banner):
   ```json
   {
     "canceled": false,
     "documents": [
       {
         "id": "doc_1",
         "filename": "Contract.pdf",
         "sizeBytes": 482910,
         "pageCount": 12,
         "encryptionState": "none",
         "requiresPassword": false
       },
       {
         "id": "doc_2",
         "filename": "LockedBankStatement.pdf",
         "sizeBytes": 120400,
         "pageCount": 0,
         "encryptionState": "user_password",
         "requiresPassword": true
       }
     ],
     "rejected": [
       { "filename": "Broken.pdf", "reason": "Could not read 'Broken.pdf' — this file does not appear to be a valid PDF." }
     ]
   }
   ```
   *(Test hook: For headless automated tests without a GUI desktop, `POST /api/documents` with `{"paths": ["/abs/a.pdf"]}` registers paths directly using the exact same response shape; only enabled on loopback with valid `X-Workbench-Token`.)*

3. **`POST /api/unlock`** (submits user open password for a `requiresPassword: true` document)
   * Request:
     ```json
     { "docId": "doc_2", "password": "user-typed-secret" }
     ```
   * Response `200 OK` on right password:
     ```json
     {
       "id": "doc_2",
       "filename": "LockedBankStatement.pdf",
       "sizeBytes": 120400,
       "pageCount": 4,
       "encryptionState": "user_password",
       "requiresPassword": false
     }
     ```
   * Response `422 Unprocessable Entity` on wrong password:
     ```json
     { "error": "Incorrect password for 'LockedBankStatement.pdf'. Please try again or remove this file.", "code": "WRONG_PASSWORD" }
     ```

4. **`GET /api/pdf?docId=doc_1`** (streams PDF bytes read-only so `PDF.js` renders thumbnails)
   * Requires `X-Workbench-Token` header.
   * If `doc_1` was unlocked via `/api/unlock`, streams a temporary decrypted copy from scratch (or serves bytes while frontend passes password — **stream decrypted scratch bytes** so password never round-trips back to browser JS!).
   * Opens source file read-only, streams response, closes handle immediately.

5. **`POST /api/pick-save`** (opens native OS `Save As` PDF dialogue)
   * Request: `{ "defaultName": "Merged Document.pdf" }`
   * Response `200 OK`:
     ```json
     { "canceled": false, "outputPath": "C:\\Users\\Ada\\Documents\\Merged Document.pdf" }
     ```
   * If selected `outputPath` matches any registered input document (`safefile.ValidateOutputPath`), immediately returns `400 Bad Request`:
     ```json
     { "error": "Cannot overwrite an original input PDF. Please choose a new file name.", "code": "SAME_AS_INPUT" }
     ```

6. **`POST /api/merge`** (executes ordered page assembly and publishes output)
   * Request:
     ```json
     {
       "slices": [
         { "docId": "doc_1", "pages": [1, 2, 4] },
         { "docId": "doc_2", "pages": [1, 2, 3, 4] },
         { "docId": "doc_1", "pages": [5, 6] }
       ],
       "outputPath": "C:\\Users\\Ada\\Documents\\Merged Document.pdf"
     }
     ```
   * Response `200 OK`:
     ```json
     {
       "outputPath": "C:\\Users\\Ada\\Documents\\Merged Document.pdf",
       "filename": "Merged Document.pdf",
       "pageCount": 9,
       "sizeBytes": 591204,
       "warnings": []
     }
     ```

7. **`POST /api/reveal`** (highlights saved output file in Explorer / Finder)
   * Request: `{ "path": "C:\\Users\\Ada\\Documents\\Merged Document.pdf" }`
   * Security check: `path` MUST equal a `MergeResult.OutputPath` produced in the current session (never allow arbitrary path execution).
   * Response `200 OK`: `{ "ok": true }`

8. **`POST /api/quit`** (gracefully shuts down local server)
   * Request: `{}` → Response `200 OK`: `{ "ok": true }`
