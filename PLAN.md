# PDF Workbench — Technical Plan

**Basis:** `PDF Workbench — Product Specification v1.2.txt`
**Target platform:** Windows 64-bit (`x86_64`), portable `.zip` folder (no installer, no admin rights, no pre-installed runtime)
**Licence & repository:** Public GitHub repository under `adamfloater` (**AGPL-3.0**, compatible with bundled Ghostscript)
**Prior explorations:** `/Users/Shared/AI_Infrastructure/projects/FreeBuffTesting/PDFWorkbench` is retired and ignored. This folder is the sole project root.

---

## 1. Goal & Scope

Build a small, reliable, offline Windows utility for general office users that handles three jobs cleanly:

1. **Merge and organise PDFs** — add/remove/reorder files, preview and delete individual pages, insert pages from another PDF, optionally reduce output size, and choose where to save.
2. **Reduce PDF file size** — single file or batch, configurable target defaulting to **25 MB** (`26,214,400` bytes / 25 MiB so outputs stay safely under strict 25 MB email/portal ceilings), stopping with a plain-English explanation if hitting the target would make pages unreadable.
3. **Investigate and repair problematic PDFs** — rebuild broken PDFs via a `PDF → PostScript → PDF` round-trip, keeping originals untouched and making the rebuilt file easy to locate.
4. **Redact (permanent blackout + auto permission-lock) & manage basic permissions (Phase 4)** — select text or draw blackout boxes to permanently destroy underlying text/pixels (`mutool` true redaction) and save automatically locked with `256-bit AES` permissions using an ephemeral `crypto/rand` strong owner password (zero user password handling); plus strip basic owner restrictions (`qpdf --decrypt`) on unrestricted-open PDFs.

---

## 2. Architecture & Tech Stack

Leanest stack that cross-compiles cleanly from macOS to Windows `x86_64` with near-zero long-term maintenance churn:

* **Backend & launcher (`Go 1.27`):**
  * Compiles to a single native `PDFWorkbench.exe` (`GOOS=windows GOARCH=amd64`, `-ldflags "-H=windowsgui"` so no black console window appears).
  * Starts a loopback-only HTTP server on `127.0.0.1:0` (ephemeral port), opens the user's default browser (Edge/Chrome) to the session URL, and shuts down cleanly when quit from the UI (or after an idle-disconnect grace timer when all tabs close).
  * Uses OS-native file and folder pickers triggered from the backend so the app works directly on local/network paths without uploading multi-hundred-MB files into browser memory, and so originals are never touched.
* **Frontend (`Vanilla HTML + CSS + JS` embedded via Go `embed.FS`):**
  * Zero Node build chain required at runtime; static assets live inside `PDFWorkbench.exe`.
  * Bundled local copy of **PDF.js** (`pdf.min.mjs` + worker) renders crisp page thumbnails directly in the browser with zero external network calls (works completely offline).
* **Bundled PDF engines (invoked as child processes, never linked in-process):**
  * **`qpdf` (Apache-2.0):** Fast, lossless structural PDF merge, page deletion, page insertion, page-count inspection (`--show-npages` / `--json`), and output structural verification (`--check`).
  * **Ghostscript `gswin64c.exe` + `gsdll64.dll` (AGPL-3.0):**
    * **Size reduction (§2.2):** Stepped image-downsampling presets (`pdfwrite` with controlled colour/greyscale/mono DPI ceilings and JPEG quality) evaluated against the user's target size, plus a minimum-DPI readability floor so fine print is never silently destroyed.
    * **PostScript repair (§2.3):** Two-stage rebuild: `PDF → PostScript` (`ps2write`) into job scratch, followed by `PostScript → PDF` (`pdfwrite`) with sensible office defaults (and support for mapping Adobe Distiller `.joboptions` settings if needed).

---

## 3. Portable Windows Layout

Modelled directly on **PDFTK Builder Portable** (already proven to run without admin rights or policy blocks on the target work Windows environment):

```text
PDFWorkbench/
├── PDFWorkbench.exe          # Go launcher + embedded web UI
├── bin/
│   ├── qpdf.exe              # Official qpdf win-x64 binary + required runtime DLLs
│   ├── gswin64c.exe          # Official Ghostscript win-x64 console binary
│   └── gsdll64.dll           # Ghostscript engine DLL
└── LICENSES/                 # AGPL-3.0, Apache-2.0, PDF.js Apache-2.0 notices
```

* **Zero system footprint:** Extracted anywhere a standard user can write (Desktop, Documents, USB stick). No registry keys, no `%ProgramFiles%`, no `.NET` or Python runtime required.
* **Engine resolution:** On Windows, `PDFWorkbench.exe` resolves engines exclusively relative to its own executable directory (`<exe_dir>\bin\...`). On macOS during development, it falls back to Homebrew binaries on `PATH` (`qpdf`, `gs`).
* **Hidden child consoles on Windows:** A build-tagged `internal/proc/exec_windows.go` sets `SysProcAttr{HideWindow: true}` (`CREATE_NO_WINDOW`) on every `qpdf` and `gswin64c` call so background work never flashes terminal windows on screen.

---

## 4. Non-Negotiable Safety & Privacy Invariants

1. **Originals are read-only forever:**
   * Input paths are never passed as output arguments.
   * Canonical path comparison (`filepath.EvalSymlinks` + case-insensitive normalisation on Windows) rejects any save path that matches any input file.
   * Output paths never silently overwrite an existing file either: if `merged.pdf` already exists, default naming proposes `merged (1).pdf` or requires a fresh save filename.
   * Every automated test hashes input fixtures (`SHA-256`) before and after execution and fails if a single byte or timestamp of an original was altered.
2. **Scratch-then-verify publishing:**
   * Engines write into an isolated per-job temporary folder first.
   * Every candidate output is checked with `qpdf --check` (exit `0` clean, exit `3` recoverable warnings surfaced clearly, exit `2` rejected) and expected page count before copying to the user's chosen destination.
3. **100% local, zero cloud:**
   * Server binds strictly to `127.0.0.1` and requires a random per-launch token header (`X-Workbench-Token`) on all API requests to block cross-tab local CSRF.
   * Zero external fonts, zero CDNs, zero telemetry, zero cloud/AI calls.
   * Repository and GitHub Actions hold **synthetic test PDFs only** — real office documents never leave the local PC.

---

## 5. Planned Repository Layout

```text
PDFWorkBench/
├── PDF Workbench — Product Specification v1.2.txt
├── PLAN.md
├── ROADMAP.md
├── LICENSE
├── go.mod
├── cmd/
│   └── pdfworkbench/
│       └── main.go              # Entrypoint, loopback listener, browser launch, shutdown
├── internal/
│   ├── engine/
│   │   ├── runner.go            # Engine path discovery, timeouts, cancellation
│   │   ├── exec_windows.go      # HideWindow / CREATE_NO_WINDOW on Windows
│   │   ├── exec_unix.go         # Standard exec on macOS/Linux
│   │   ├── qpdf.go              # Inspect, merge, slice/insert pages, structural check
│   │   └── ghostscript.go       # Stepped size reduction + PDF -> PS -> PDF repair
│   ├── safefile/
│   │   └── publish.go           # Input!=output guard, non-overwriting save, scratch cleanup
│   ├── dialog/
│   │   ├── dialog_windows.go    # Native Windows open-file / save-file / folder pickers + Explorer reveal
│   │   └── dialog_darwin.go     # macOS osascript equivalents for local dev
│   ├── server/
│   │   ├── server.go            # HTTP routes, session token middleware, static embed
│   │   └── web/                 # index.html, app.js, style.css, vendor/pdfjs/
├── scripts/
│   └── package-windows.ps1      # Assembles PDFWorkbench-win64.zip in GitHub Actions
├── testdata/
│   └── generate_fixtures.go     # Deterministic synthetic PDF fixture generator for tests
└── .github/
    └── workflows/
        └── build-and-test.yml   # macOS + Windows x86_64 CI matrix & portable .zip artefact
```

---

## 6. Build, Test & Maintenance Workflow (No Local VM Needed)

* **Roles:**
  * **Codey (`codey`):** Builds each vertical slice incrementally with Go unit tests, keeps code minimal, and maintains the Windows packaging workflow.
  * **Pleakley (`pleakley`):** Independent QA gate at the end of every slice — generates edge-case synthetic PDFs (encrypted, corrupt, 50+ MB high-DPI scans, spaces/Unicode filenames, locked/read-only inputs), runs API + headless UI tests locally on macOS, and verifies the GitHub Actions `windows-latest` test logs and `.zip` artefact.
  * **Owner (`Stitch-Adjacent`):** Downloads `PDFWorkbench-win64.zip` from GitHub Actions/Releases, runs a quick real-world check on Windows (standard user account, UI clarity, document legibility), and signs off before the next slice starts.
* **Why Mac + GitHub Actions replaces a local UTM VM:**
  * Fast inner loop on macOS (`go test ./...` runs in under 2 seconds against Homebrew `qpdf` and `gs`).
  * GitHub Actions `windows-latest` exercises the real `x86_64` `PDFWorkbench.exe` alongside real Windows `qpdf.exe` and `gswin64c.exe` on native Windows paths, catching path-quoting, DLL, and file-locking bugs automatically at **£0 cost** on a public repo.
  * Real Windows smoke-testing by the owner covers the one layer CI cannot simulate (corporate endpoint policies, SmartScreen, and human readability judgement).

---

## 7. Measured vs Assumed (Pre-Implementation Baseline)

### Measured (21 November 2026)
* **Development host:** macOS 26.6.2 (`arm64`, Apple M4 Pro, 24 GiB RAM, 68 GiB free disk on `/`).
* **Local toolchains verified runnable:** `go 1.27.3`, `qpdf 12.4.2`, Ghostscript `10.08.0`, `gh` CLI authenticated to `adamfloater` with `repo` and `workflow` scopes.
* **Target work environment signal:** Portable unzipped Windows utilities that launch companion CLI binaries (specifically **PDFTK Builder**) run cleanly on the target work PC without admin rights.

### Assumed — To Verify in Early Slices
* **Ghostscript portable extraction on Windows:** Official Ghostscript Windows installer (`gs10080w64.exe`) is a 7-Zip/NSIS archive from which `gswin64c.exe` and `gsdll64.dll` can be cleanly extracted in `package-windows.ps1` without running an installer — verify in **Phase 0 CI** that `gswin64c.exe -version` exits `0` from the extracted portable folder on `windows-latest`.
* **Native Windows file dialogues without CGO bloat:** Calling Win32 `GetOpenFileNameW` / `GetSaveFileNameW` (`comdlg32.dll`) via Go `syscall`/`golang.org/x/sys/windows` opens clean native Windows file pickers with zero PowerShell startup lag — verify responsiveness in **Phase 1 Windows smoke test**.
* **Readability floor for §2.2 size reduction:** A minimum preset floor of ~120–150 DPI avoids silently producing illegible office text; exact step ladder to be calibrated with synthetic small-print PDFs in **Phase 2** and owner eye-check.
* **PostScript repair defaults (§2.3):** Standard `ps2write` → `pdfwrite` resolves structural corruption on problematic PDFs without needing custom Distiller `.joboptions` initially — owner can supply `.joboptions` in **Phase 3** if specific office files require custom parameters.
