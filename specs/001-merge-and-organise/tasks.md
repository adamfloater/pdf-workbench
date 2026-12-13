---
description: "Dependency-ordered task list for Phases 0 & 1 (001-merge-and-organise)"
---

# Tasks: Portable Harness & Core PDF Merge/Organise (`001-merge-and-organise`)

**Input**: `spec.md`, `plan.md`, and `contracts/api-and-engines.md` in `specs/001-merge-and-organise/`
**Contract Authority**: `specs/001-merge-and-organise/contracts/api-and-engines.md` — every task MUST implement exact names and schemas defined there.

## Execution Order, Parallelism & Dependencies (At a Glance)

Tasks marked **`[P]`** touch completely disjoint files and **can be developed simultaneously by separate agents/models** once their listed `Depends on` tasks finish.

```text
Wave 1 (Bootstrap — run first, sequential)
  └── T001  Repo, LICENSE, go.mod & directory skeleton

Wave 2 (Foundational Leaf Packages — ALL 4 RUN IN PARALLEL [P])
  ├── T002 [P]  Synthetic PDF fixture generator (testdata/fixtures/)      [Depends: T001]
  ├── T003 [P]  Safe path guard & atomic publisher (internal/safefile/)   [Depends: T001]
  ├── T004 [P]  Engine locator & HideWindow runner (internal/engine/)     [Depends: T001]
  └── T005 [P]  Native Windows/macOS dialogues (internal/dialog/)         [Depends: T001]

Wave 3 (Core Engine, Vendor Assets & Windows CI — ALL 3 RUN IN PARALLEL [P])
  ├── T006 [P]  CLI --self-check + Windows packager + GitHub Actions CI   [Depends: T004]
  ├── T007 [P]  qpdf inspect, password, merge/slice & check               [Depends: T002, T003, T004]
  └── T009 [P]  Bundle offline PDF.js assets (web/vendor/pdfjs/)          [Depends: T001]

Wave 4 (HTTP Loopback Server — sequential)
  └── T008      Loopback HTTP server, token auth & JSON/PDF endpoints     [Depends: T003, T005, T007]

Wave 5 (Frontend Slices & Desktop Launcher — sequential on web/)
  ├── T010      Merge & reorder UI + password prompt + Save/Show Folder   [Depends: T008]
  ├── T011      Page thumbnail drawer, delete pages & insert from PDF     [Depends: T009, T010]
  └── T012      Full desktop launcher (browser open + quit/idle timer)    [Depends: T006, T008, T010]

Wave 6 (Pleakley Independent QA & Windows Artefact Gate)
  ├── T013      Pleakley adversarial SHA-256, password & page-order suite [Depends: T011, T012]
  └── T014      GitHub push, green windows-latest CI & .zip inspection    [Depends: T006, T013]
```

**Model Tier Tags:**
* `[Tier: Cheap]` — Self-contained Go/HTML/JS logic with pinned contracts; safe to hand off to fast/inexpensive coding models.
* `[Tier: Standard]` — Tricky Win32 syscall buffers (`T005`), PowerShell binary packaging (`T006`), or adversarial QA (`T013`–`T014`); assign to Codey/OpenCode primary model or Pleakley.

---

## Wave 1: Bootstrap (Sequential Prerequisite)

- [x] **T001** `[Tier: Cheap]` Initialise Git repo, AGPL-3.0 licence, and Go module skeleton
  * **Depends on:** None
  * **Files to create:** `go.mod`, `.gitignore`, `LICENSE`, `cmd/pdfworkbench/main.go` (minimal stub printing version)
  * **Details:**
    * Initialise git repo (`main` branch) if `.git/` does not exist; do NOT push yet.
    * `go mod init pdfworkbench` targeting Go `1.27`; run `go get golang.org/x/sys@latest`.
    * Add `.gitignore` ignoring `dist/`, `bin/`, `*.exe`, `*.zip`, `.DS_Store`, and scratch dirs.
    * Add full GNU `AGPL-3.0` text in `LICENSE`.
  * **Verify:** `go build ./cmd/pdfworkbench` and `GOOS=windows GOARCH=amd64 go build -ldflags "-H=windowsgui" -o dist/PDFWorkbench.exe ./cmd/pdfworkbench` both exit `0` (clean `dist/` afterwards).

---

## Wave 2: Foundational Leaf Packages (All 4 Parallel `[P]`)

- [x] **T002** `[P]` `[Tier: Cheap]` Build deterministic synthetic PDF fixture generator for tests
  * **Depends on:** `T001`
  * **Files to create:** `testdata/fixtures/generate.go`, `testdata/fixtures/generate_test.go`
  * **Details:**
    * Write pure-Go helpers that generate valid minimal PDFs with `N` pages where each page embeds a visible distinct page marker string (e.g. `DOC_A_PAGE_1`, `DOC_A_PAGE_2`) so tests can verify exact page order after merge/delete/insert!
    * Add helpers using `qpdf` (`exec.LookPath("qpdf")`) in test temp dirs to generate: (a) an owner-restricted PDF with empty user password (`qpdf --encrypt "" "owner123" 256 --print=none --modify=none -- <in> <out>`), (b) a user-password-locked PDF (`qpdf --encrypt "secret42" "owner123" 256 -- <in> <out>`), and (c) a truncated/corrupt PDF and a non-PDF file with `.pdf` extension.
  * **Verify:** `go test ./testdata/fixtures -v` passes and asserts `qpdf --check` succeeds on generated valid multi-page PDFs.

- [ ] **T003** `[P]` `[Tier: Cheap]` Implement safe path guards & scratch-to-destination publisher
  * **Depends on:** `T001`
  * **Files to create:** `internal/safefile/publish.go`, `internal/safefile/publish_test.go`
  * **Details:**
    * Implement exact `SameFile`, `ValidateOutputPath`, `NextAvailablePath`, and `Publish` functions from `contracts/api-and-engines.md` §1.1.
    * Write TDD tests first covering: identical path rejected, symlink-to-input rejected, case-variant path rejected when simulating Windows case-insensitivity, existing directory rejected, `NextAvailablePath` producing `report (1).pdf` / `report (2).pdf`, and `Publish` leaving existing destination untouched if scratch source is missing.
  * **Verify:** `go test ./internal/safefile -v` passes 100%.

- [x] **T004** `[P]` `[Tier: Cheap]` Implement subprocess runner, binary locator & Windows `HideWindow`
  * **Depends on:** `T001`
  * **Files to create:** `internal/engine/runner.go`, `internal/engine/exec_windows.go`, `internal/engine/exec_unix.go`, `internal/engine/runner_test.go`
  * **Details:**
    * Implement `Locate()` and `(*Runner).SelfCheck(ctx)` per `contracts/api-and-engines.md` §1.2.
    * `exec_windows.go` (`//go:build windows`) MUST set `cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}`.
    * Runner helper `runCmd(ctx, bin, args...)` MUST always set `cmd.Stdin = nil`, enforce `DefaultTimeout` (`120s`) if `ctx` has no deadline, and capture bounded `stdout`/`stderr`.
  * **Verify:** `go test ./internal/engine -run TestSelfCheck -v` passes against local `qpdf` & `gs`, AND `GOOS=windows GOARCH=amd64 go test -c ./internal/engine -o dist/engine_win.test.exe` compiles cleanly without errors.

- [ ] **T005** `[P]` `[Tier: Standard]` Implement native OS file/save pickers & folder reveal
  * **Depends on:** `T001`
  * **Files to create:** `internal/dialog/dialog.go`, `internal/dialog/dialog_windows.go`, `internal/dialog/dialog_darwin.go`, `internal/dialog/dialog_other.go`, `internal/dialog/dialog_test.go`
  * **Details:**
    * Implement `Picker` interface from `contracts/api-and-engines.md` §1.3 (`OpenPDFs`, `SavePDF`, `RevealInFolder`).
    * `dialog_windows.go` (`//go:build windows`): Call Win32 `comdlg32.dll` `GetOpenFileNameW` (`OFN_ALLOWMULTISELECT | OFN_EXPLORER | OFN_FILEMUSTEXIST | OFN_PATHMUSTEXIST | OFN_NOCHANGEDIR`, 64 KB UTF-16 buffer, parsing both single-file path and directory+null-separated multi-file list!) and `GetSaveFileNameW` (`OFN_OVERWRITEPROMPT | OFN_EXPLORER | OFN_PATHMUSTEXIST | OFN_NOCHANGEDIR`, default `.pdf` extension). Extract the UTF-16 multi-select buffer parser into a pure helper `parseMultiSelectUTF16([]uint16) []string` so unit tests run on every OS! For `RevealInFolder`, invoke `explorer.exe` with `/select,<cleanAbsPath>` (`HideWindow: true`).
    * `dialog_darwin.go` (`//go:build darwin`): `osascript` `choose file of type {"com.adobe.pdf"} with multiple selections allowed`, `choose file name`, and `open -R <path>`.
  * **Verify:** `go test ./internal/dialog -v` (testing UTF-16 single & multi-file buffer parsing edge cases including spaces/Unicode) AND `GOOS=windows GOARCH=amd64 go build ./internal/dialog` both pass.

---

## Wave 3: Core Engine, Offline Assets & Portable Windows CI (All 3 Parallel `[P]`)

- [ ] **T006** `[P]` `[US1]` `[Tier: Standard]` Wire `--self-check`, `package-windows.ps1` & GitHub Actions `windows-latest` CI
  * **Depends on:** `T004`
  * **Files to create/modify:** `cmd/pdfworkbench/main.go`, `scripts/package-windows.ps1`, `.github/workflows/build-and-test.yml`
  * **Details:**
    * Add `--self-check` flag to `cmd/pdfworkbench/main.go`: calls `engine.Locate()` + `SelfCheck(ctx)`, prints JSON `EngineStatus` to stdout (useful when invoked from CI), and exits `0` on success or `1` on failure.
    * `scripts/package-windows.ps1`:
      1. Builds `PDFWorkbench/PDFWorkbench.exe` (`-ldflags "-H=windowsgui"`).
      2. Downloads pinned `qpdf-12.4.2-mingw64.zip` from `https://github.com/qpdf/qpdf/releases/download/v12.4.2/qpdf-12.4.2-mingw64.zip`, extracts `bin/*.exe` and `bin/*.dll` into `PDFWorkbench/bin/`.
      3. Downloads pinned `gs10080w64.exe` from `https://github.com/ArtifexSoftware/ghostpdl-downloads/releases/download/gs10080/gs10080w64.exe`, extracts `bin/gswin64c.exe` and `bin/gsdll64.dll` via `7z x` (pre-installed on GitHub `windows-latest`) into `PDFWorkbench/bin/`.
      4. Copies `LICENSE` (AGPL-3.0) + Apache-2.0 (`qpdf` / `PDF.js`) notices into `PDFWorkbench/LICENSES/`.
      5. Runs `PDFWorkbench\PDFWorkbench.exe --self-check` on the Windows runner and asserts `$LASTEXITCODE -eq 0`!
      6. Zips `PDFWorkbench/` into `dist/PDFWorkbench-win64.zip`.
    * `.github/workflows/build-and-test.yml`: Matrix running `go test ./... -v` on `macos-latest` (`brew install qpdf ghostscript`) AND `windows-latest` (running `scripts/package-windows.ps1`, setting `PATH` / test env to the extracted `PDFWorkbench/bin`, running `go test ./... -v`, and uploading `PDFWorkbench-win64.zip` via `actions/upload-artifact@v4`).
  * **Verify:** `go run ./cmd/pdfworkbench --self-check` exits `0` locally on macOS and prints both `qpdf` and `gs` versions.

- [ ] **T007** `[P]` `[US2]` `[US4]` `[Tier: Cheap]` Implement `qpdf` inspect, password unlock, page-slice merge & `--check`
  * **Depends on:** `T002`, `T003`, `T004`
  * **Files to create:** `internal/engine/qpdf.go`, `internal/engine/qpdf_test.go`
  * **Details:**
    * Implement `InspectPDF`, `CheckPDF`, and `MergePages` in `internal/engine/qpdf.go` following **every** CLI flag and exit-code rule in `contracts/api-and-engines.md` §1.2 & §2 (especially `--requires-password` exit codes `2`=none, `3`=valid/owner-only, `0`=user-password-required, `--password-file` `0600` cleanup, pre-decrypting encrypted inputs into scratch before `--empty --pages`, post-merge `qpdf --check` + page-count assertion, and `safefile.Publish`).
    * Write table-driven tests in `qpdf_test.go` using `testdata/fixtures` covering:
      * Unencrypted inspect, owner-restricted inspect (`exit 3` → `EncryptionOwnerRestricted` without password), user-password inspect without password (`exit 0` → `EncryptionUserPassword` in `<2s`), wrong password (`ErrIncorrectPassword`), right password (`pageCount` returned, temp password file deleted).
      * Multi-PDF merge, out-of-order page slicing (`[3, 1]`), inserting pages from doc B into the middle of doc A (`[{A,[1]}, {B,[1,2]}, {A,[2,3]}]`), merging an unlocked password-protected PDF with a normal PDF, rejecting `destPath == inputPath`, and verifying input `SHA-256` hashes remain untouched.
  * **Verify:** `go test ./internal/engine -v` passes 100%.

- [ ] **T009** `[P]` `[US3]` `[Tier: Cheap]` Vendor offline `PDF.js` module & worker into `web/vendor/pdfjs/`
  * **Depends on:** `T001`
  * **Files to create:** `internal/server/web/vendor/pdfjs/pdf.min.mjs`, `internal/server/web/vendor/pdfjs/pdf.worker.min.mjs`, `internal/server/web/vendor/pdfjs/LICENSE`
  * **Details:**
    * Download a current pinned `pdfjs-dist` release tarball from npm registry (`https://registry.npmjs.org/pdfjs-dist/-/pdfjs-dist-4.10.38.tgz` or verified latest 4.x/5.x `.mjs` build), extract **only** `build/pdf.min.mjs`, `build/pdf.worker.min.mjs`, and `LICENSE` into `internal/server/web/vendor/pdfjs/`. Do NOT leave `node_modules/` or `package.json` in the repo.
  * **Verify:** Confirm both `.mjs` files and `LICENSE` exist on disk and contain zero external `https://` script/worker imports.

---

## Wave 4: Loopback HTTP Server (Sequential)

- [ ] **T008** `[US2]` `[US3]` `[US4]` `[Tier: Cheap]` Implement loopback HTTP server, session token auth & JSON/PDF endpoints
  * **Depends on:** `T003`, `T005`, `T007`
  * **Files to create:** `internal/server/server.go`, `internal/server/server_test.go`, `internal/server/web/index.html` (minimal placeholder containing `<meta name="workbench-token" content="{{TOKEN}}">` until `T010` replaces it)
  * **Details:**
    * Implement all 8 endpoints + `/api/documents` test registration hook + `X-Workbench-Token` check + strict offline `Content-Security-Policy` exactly as specified in `contracts/api-and-engines.md` §3.
    * Ensure `.mjs` static files serve with `Content-Type: text/javascript; charset=utf-8` (`mime.AddExtensionType` or explicit check — Windows registry sometimes lacks `.mjs` MIME mappings, which breaks ES module imports in Edge/Chrome if omitted!).
    * Write `httptest` tests in `server_test.go` using a mock `dialog.Picker` and real `engine.Runner` + `testdata/fixtures`:
      * `403` without `X-Workbench-Token`; `200` with token.
      * Registering normal + user-password + corrupt PDFs; unlocking with wrong (`422`) then right (`200`) password; streaming `GET /api/pdf?docId=...` (including unlocked PDF returning valid unencrypted PDF bytes); rejecting `pick-save` when path equals input (`400`); executing `POST /api/merge` and verifying output; rejecting `POST /api/reveal` on an unmerged arbitrary path (`403`).
  * **Verify:** `go test ./internal/server -v` passes 100%.

---

## Wave 5: Frontend Slices & Desktop Launcher (Sequential on `web/` & `main.go`)

- [ ] **T010** `[US2]` `[US4]` `[Tier: Cheap]` Build core Merge & Reorder UI, Password Modal & Save/Reveal flow
  * **Depends on:** `T008`
  * **Files to modify/create:** `internal/server/web/index.html`, `internal/server/web/style.css`, `internal/server/web/app.js`
  * **Details:**
    * Build a clean, calm, office-friendly UI (UK English copy throughout, high-contrast legible buttons, zero technical jargon):
      * Header: **PDF Workbench** title + subtle **Quit** button (`POST /api/quit`).
      * Toolbar: **Add PDFs…** (`POST /api/pick-files`), **Insert Pages from PDF…** placeholder hook for `T011`, **Clear List**.
      * Ordered Document / Slice List showing order number, filename, kept page summary (e.g. `12 pages` or `Pages 1–3, 5`), **Move Up**, **Move Down**, **Pages ▾** toggle hook for `T011`, and **Remove**.
      * **Password Prompt Modal**: Automatically opens whenever `/api/pick-files` returns any document with `requiresPassword: true`; lets user enter password (**Unlock** via `POST /api/unlock`) or **Skip File**; displays inline message on wrong password and never hangs.
      * Rejected files notice: Plain-English dismissible alert listing any corrupt/unreadable files skipped during selection.
      * Bottom action bar: Total documents & total output pages counter + **Merge & Save PDF…** button (triggers `POST /api/pick-save`, then `POST /api/merge` with busy indicator).
      * Result banner: Displays output filename, page count, formatted MB/KB size, any warnings, and **Show in Folder** button (`POST /api/reveal`).
  * **Verify:** `go test ./...` passes and manual/automated fetch check confirms `<meta name="workbench-token">` and `.js`/`.css` assets serve with `200 OK`.

- [ ] **T011** `[US3]` `[Tier: Cheap]` Add offline `PDF.js` page thumbnails, individual page deletion & "Insert Pages from PDF"
  * **Depends on:** `T009`, `T010`
  * **Files to modify:** `internal/server/web/index.html`, `internal/server/web/style.css`, `internal/server/web/app.js`
  * **Details:**
    * Wire local `./vendor/pdfjs/pdf.min.mjs` + `./vendor/pdfjs/pdf.worker.min.mjs` using `pdfjsLib.getDocument({ url: '/api/pdf?docId=' + id, httpHeaders: { 'X-Workbench-Token': token } })`.
    * **Expandable Page Drawer (`Pages ▾`)** on any item in the list: lazily renders crisp page thumbnails with page numbers and a **Delete / Restore** toggle on each page; updates the slice's `pages` array and disables **Merge & Save PDF…** with *"Keep at least one page to save a PDF"* if 0 pages remain across the whole plan.
    * **Insert Pages from PDF…**: Lets user choose the insertion point (after item `k` or even split a document slice around a specific page!), opens native PDF picker (`POST /api/pick-files`), unlocks if password-protected, shows thumbnail picker + optional page-range input (e.g. `All pages` or `1-3, 5` validated against `1..pageCount`), and inserts the new slice at the exact chosen position in the plan.
  * **Verify:** `go test ./...` passes; verify zero `http://`/`https://` external URLs exist anywhere under `internal/server/web/`.

- [ ] **T012** `[US1]` `[US2]` `[Tier: Cheap]` Complete `cmd/pdfworkbench/main.go` desktop lifecycle
  * **Depends on:** `T006`, `T008`, `T010`
  * **Files to modify:** `cmd/pdfworkbench/main.go`
  * **Details:**
    * Preserve `--self-check`, `--addr` (default `127.0.0.1:0`), and `--no-browser` flags.
    * On normal launch: run `engine.Locate()`, start `internal/server` on `127.0.0.1:0`, open the session URL in the OS default browser (`rundll32 url.dll,FileProtocolHandler <url>` with `HideWindow: true` on Windows; `open <url>` on macOS), and shut down cleanly when `/api/quit` is called or on `SIGINT`/`SIGTERM`.
    * If `engine.Locate()` fails on Windows (e.g. user dragged `PDFWorkbench.exe` out of its folder leaving `bin/` behind), display a plain-English native Windows `MessageBoxW` (`user32.dll`) explaining *"PDF Workbench could not find its 'bin' folder. Please extract the entire ZIP folder before opening PDFWorkbench.exe."* (since `-H=windowsgui` has no console to print errors to!).
  * **Verify:** `go test ./...` passes and `GOOS=windows GOARCH=amd64 go build -ldflags "-H=windowsgui" -o dist/PDFWorkbench.exe ./cmd/pdfworkbench` succeeds cleanly (remove `dist/` after check).

---

## Wave 6: Pleakley Independent QA & Windows CI Release Gate

- [ ] **T013** `[Pleakley]` `[Tier: Standard]` Adversarial integration & UI verification suite
  * **Depends on:** `T011`, `T012`
  * **Files to create:** `tests/integration/merge_adversarial_test.go`
  * **Details:**
    * Independent QA agent (`pleakley`) builds end-to-end tests exercising the live loopback HTTP server + real `qpdf` engine + headless browser (or full API + DOM/PDF.js check):
      1. **Original Immutability (`SHA-256`):** Hash every input PDF (including read-only `0444` files) before and after merge, page delete, page insert, wrong password, corrupt input, and cancelled context — assert 100% identical bytes.
      2. **Page-Content Order Proof:** Extract text/page markers from merged output after complex `[DocA p1, DocB p2, DocA p3]` assembly (deleting `DocA p2`) and assert exact output page order `[DOC_A_PAGE_1, DOC_B_PAGE_2, DOC_A_PAGE_3]`.
      3. **Hostile Filenames:** Spaces, apostrophes, `#`, `&`, `(1)`, Unicode (`Café — Résumé.pdf`).
      4. **Password Non-Hang Guarantee:** Assert user-password PDF inspection completes in `< 2s` with `requiresPassword: true`, rejects wrong password, unlocks with right password, and leaves zero `0600` password files behind in scratch.
      5. **Offline & `.mjs` MIME Check:** Assert `GET /vendor/pdfjs/pdf.min.mjs` returns `javascript` MIME type and `Content-Security-Policy` blocks external origins.
  * **Verify:** `go test ./... -v` passes 100% with zero skipped assertions.

- [ ] **T014** `[Pleakley / Codey]` `[Tier: Standard]` Create public GitHub repo, push & verify green `windows-latest` portable `.zip`
  * **Depends on:** `T006`, `T013`
  * **Files:** Repository & CI verification (no new code unless fixing a real `windows-latest` failure)
  * **Details:**
    * Create public GitHub repository `adamfloater/pdf-workbench` (`gh repo create adamfloater/pdf-workbench --public --source=. --push`) once approved by owner.
    * Watch GitHub Actions run (`gh run watch`) on both `macos-latest` and `windows-latest`.
    * Download the built `PDFWorkbench-win64.zip` artefact (`gh run download`), inspect its file list (`PDFWorkbench.exe`, `bin/qpdf.exe`, `bin/*.dll`, `bin/gswin64c.exe`, `bin/gsdll64.dll`, `LICENSES/`), and confirm `--self-check` + full `go test ./...` passed natively on `x86_64` Windows before handing the `.zip` link to `Stitch-Adjacent` for real-world `v0.1.0` testing.
  * **Verify:** `gh run list --limit 1` shows `completed / success` across both OS jobs and `PDFWorkbench-win64.zip` artefact is attached.
