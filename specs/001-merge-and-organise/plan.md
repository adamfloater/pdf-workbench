# Implementation Plan: Portable Harness & Core PDF Merge/Organise (Phases 0–1)

**Branch**: `001-merge-and-organise` | **Date**: 2026-11-21 | **Spec**: `specs/001-merge-and-organise/spec.md`
**Input**: Feature specification from `specs/001-merge-and-organise/spec.md`

## Summary

Deliver the portable Windows `x86_64` build/CI pipeline (**Phase 0**) and the complete PDF Merge & Organise application (**Phase 1 / `v0.1.0`**) as a single Go `1.27` executable (`PDFWorkbench.exe`) serving an embedded vanilla HTML/CSS/JS + offline `PDF.js` UI over `127.0.0.1`, backed by bundled `qpdf` (`v12.4.2`) and Ghostscript (`10.08.0`) binaries in `./bin/`.

## Technical Context

**Language/Version**: Go `1.27` (`go 1.27.3` verified locally), Vanilla ES2022 JS / HTML5 / CSS3
**Primary Dependencies**:
* Go modules: Go stdlib + `golang.org/x/sys` (Win32 `comdlg32.dll` native file dialogues & process flags only)
* Bundled Windows `x86_64` binaries (verified on GitHub Releases 2026-11-21):
  * `qpdf`: `qpdf/qpdf` release `v12.4.2` → `qpdf-12.4.2-mingw64.zip` (MinGW build includes its own runtime DLLs in `bin/`, avoiding missing MSVC redistributable errors on bare office PCs)
  * `Ghostscript`: `ArtifexSoftware/ghostpdl-downloads` release `gs10080` → `gs10080w64.exe` (7-Zip extractable archive providing `bin/gswin64c.exe` + `bin/gsdll64.dll`, bundled in Phase 0 so the portable zip layout is proven once for all phases)
* Bundled Frontend library: `pdfjs-dist` (Apache-2.0, `pdf.min.mjs` + `pdf.worker.min.mjs` embedded in `internal/server/web/vendor/pdfjs/`)

**Storage**: Stateless local filesystem; temporary scratch directories created per operation via `os.MkdirTemp("", "pdfwb-*")` and removed via `defer os.RemoveAll(...)`; in-memory session document registry only.
**Testing**: `go test ./...` (unit + integration against real `qpdf`/`gs` binaries on macOS and GitHub Actions `windows-latest` using deterministic synthetic PDFs generated in Go).
**Target Platform**: Windows 10/11 64-bit (`windows/amd64`) portable `.zip`; developer inner loop on macOS (`darwin/arm64`).
**Project Type**: Local desktop utility (native Go binary + loopback browser UI + native OS file dialogues).
**Performance Goals**: Startup to browser open `< 1s`; structural merge of 50 pages `< 3s`; password check `< 2s`.
**Constraints**: Zero admin rights, zero installer, 100% offline (`Content-Security-Policy: default-src 'self' blob: data:`), originals strictly read-only, `CREATE_NO_WINDOW` on all child processes.

## Constitution Check

* **I. Originals Are Sacred**: PASS — `internal/safefile` enforces canonical path inequality + scratch-first write + `qpdf --check` before copy; integration suite verifies input `SHA-256` digests.
* **II. 100% Local, Offline & Private**: PASS — `127.0.0.1:0` listener + `X-Workbench-Token` header + strict offline CSP + bundled `PDF.js` + synthetic fixtures only.
* **III. Portable Zero-Admin Windows Target**: PASS — `-H=windowsgui` + `HideWindow: true` + self-contained `mingw64` `qpdf` DLLs + non-hanging `--requires-password` check.
* **IV. Stdlib-First Minimalism (Ponytail)**: PASS — 4 focused internal packages (`safefile`, `engine`, `dialog`, `server`), zero web frameworks, zero npm runtime build.
* **V. Test-First & Three-Tier Verification**: PASS — every task in `tasks.md` pairs implementation with a `go test` check, CI runs on `windows-latest`, and final tasks belong to `pleakley`.
* **VI. Plain-English UX & Spelling Split**: PASS — error translator maps engine exit codes to plain UK-English sentences; Go/JS identifiers use US/neutral names.

## Project Structure

### Documentation (this feature)

```text
specs/001-merge-and-organise/
├── spec.md                      # Feature requirements & acceptance scenarios
├── plan.md                      # Architecture & pinned binary sources (this file)
├── contracts/
│   └── api-and-engines.md       # Single source of truth: Go types, HTTP JSON, qpdf flags
└── tasks.md                     # Dependency-mapped task queue for agents
```

### Source Code (repository root)

```text
PDFWorkBench/
├── AGENTS.md
├── LICENSE                      # AGPL-3.0
├── PLAN.md
├── ROADMAP.md
├── go.mod
├── go.sum
├── cmd/
│   └── pdfworkbench/
│       └── main.go              # --self-check flag, loopback startup, browser open, shutdown
├── internal/
│   ├── safefile/
│   │   ├── publish.go           # Canonical path guard, non-colliding names, atomic/safe publish
│   │   └── publish_test.go
│   ├── engine/
│   │   ├── runner.go            # Binary locator (<exe>/bin vs PATH), context timeout, closed stdin
│   │   ├── exec_windows.go      # //go:build windows -> SysProcAttr{HideWindow: true}
│   │   ├── exec_unix.go         # //go:build !windows
│   │   ├── qpdf.go              # Inspect, password check, merge/slice pages, --check
│   │   └── qpdf_test.go
│   ├── dialog/
│   │   ├── dialog.go            # Shared option structs
│   │   ├── dialog_windows.go    # //go:build windows -> Win32 GetOpenFileNameW / GetSaveFileNameW / explorer /select
│   │   ├── dialog_darwin.go     # //go:build darwin -> osascript + open -R
│   │   └── dialog_other.go      # //go:build !windows && !darwin -> clean stub for Linux CI if ever run
│   └── server/
│       ├── server.go            # Token middleware, document registry, JSON & /api/pdf handlers
│       ├── server_test.go
│       └── web/
│           ├── index.html       # Single-page Merge & Organise UI (token meta placeholder)
│           ├── style.css        # Clean, high-legibility office styling
│           ├── app.js           # Document list, reorder, password modal, page drawer, insert modal
│           └── vendor/
│               └── pdfjs/       # pdf.min.mjs, pdf.worker.min.mjs, LICENSE
├── testdata/
│   └── fixtures/
│       ├── generate.go          # Pure-Go minimal valid/corrupt PDF builder + qpdf encrypted builders
│       └── generate_test.go
├── tests/
│   └── integration/
│       └── merge_adversarial_test.go   # Pleakley's SHA-256, hostile-path & page-order suite
├── scripts/
│   └── package-windows.ps1      # Downloads pinned qpdf + gs, verifies, packs PDFWorkbench-win64.zip
└── .github/
    └── workflows/
        └── build-and-test.yml   # macos-latest + windows-latest test & portable zip artefact
```

**Structure Decision**: Single Go module (`pdfworkbench`) at repository root with `internal/` package boundaries chosen so leaf packages (`safefile`, `engine/runner`, `dialog`, `testdata/fixtures`) have **zero cross-dependencies** and can be implemented in parallel by independent agents without merge conflicts.
