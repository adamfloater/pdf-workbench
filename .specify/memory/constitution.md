# PDF Workbench Constitution

## Core Principles

### I. Originals Are Sacred (NON-NEGOTIABLE)
Input PDFs are strictly read-only. No code path may ever open an input file with write permissions, pass an input path as an output argument, or overwrite an existing file silently.
* Canonical path checks (`filepath.EvalSymlinks` plus case-insensitive comparison on Windows) MUST reject any output destination equal to any input path.
* All engine operations MUST write into an isolated per-job scratch directory first, pass structural validation (`qpdf --check` + expected page count), and only then publish to a non-colliding output path.
* Every integration test MUST verify that the `SHA-256` digest of every input fixture is identical before and after execution (across success, error, and cancellation).

### II. 100% Local, Offline & Private (NON-NEGOTIABLE)
All document processing runs strictly on the local machine with zero cloud calls, zero external AI APIs, zero CDNs, and zero telemetry.
* The local UI server MUST bind exclusively to loopback (`127.0.0.1`) and enforce a per-launch random token header (`X-Workbench-Token`) on all `/api/*` endpoints.
* All frontend libraries (including `PDF.js`) MUST be bundled locally inside `embed.FS`.
* Git repositories and GitHub Actions MUST contain **synthetic test PDFs only** — real office documents never leave the user's machine.

### III. Portable Zero-Admin Windows Target & Non-Hanging Processes
The shipped artefact is a portable Windows 64-bit (`x86_64`) folder (`PDFWorkbench-win64.zip`) runnable by a standard office user without administrator rights, installers, or pre-installed runtimes.
* `PDFWorkbench.exe` MUST compile with `-ldflags "-H=windowsgui"` and spawn every child process (`qpdf.exe`, `gswin64c.exe`) on Windows with `SysProcAttr{HideWindow: true}` (`CREATE_NO_WINDOW`) so console windows never flash.
* Subprocesses MUST NEVER block waiting for interactive terminal input (`stdin` closed or bound cleanly, explicit context timeouts). Password-protected PDFs MUST be detected up front (`qpdf --requires-password`) and surfaced to the user in the UI rather than hanging.

### IV. Stdlib-First Minimalism (Ponytail)
Write the smallest, cleanest, most boring code that solves the exact spec requirement.
* Backend uses Go `1.27` standard library plus `golang.org/x/sys` (for Win32 syscalls on Windows) — adding any other Go module requires explicit product-owner approval.
* Frontend uses vanilla HTML, CSS, and ES modules with bundled `PDF.js` — no React/Vue/Vite/npm build step required to build `PDFWorkbench.exe`.
* No speculative abstractions: do not invent interfaces with single implementations, plugin registries, or features belonging to later roadmap phases.

### V. Test-First & Three-Tier Verification (Codey + CI + Pleakley)
Code without a runnable check is unfinished.
* **Red-Green TDD:** Write or extend the automated test first, confirm it fails, write minimal passing code, and verify `go test ./...` passes before marking a task complete.
* **Environment honesty:** macOS test passes (`MAC`) prove cross-platform logic only; native `x86_64` Windows compilation and integration tests run in GitHub Actions (`windows-latest`); independent adversarial testing runs via `pleakley`; final acceptance rests on owner smoke-testing on a real Windows PC.

### VI. Plain-English Office UX & Spelling Split
The UI serves general office users, not developers.
* Never display CLI flags, `qpdf`/`gs` stderr dumps, or Go stack traces as primary user messages — translate errors into plain, actionable sentences.
* **Spelling convention:** Use **UK English** in all UI copy, user messages, comments, and markdown documentation (`organise`, `licence`, `colour`, `cancelled`), and **US English** in code identifiers (`Organize` avoided in favour of neutral names like `MergePlan`, `ColorMode`, `Canceled`).

### VII. True Destructive Redaction (NON-NEGOTIABLE for Phase 4)
Cosmetic black rectangles drawn over live PDF text are forbidden.
* Any blackout/redaction feature MUST physically remove covered text glyphs, overlapping annotations, and covered image pixels from the PDF content streams and purge incremental-save/object remnants *before* applying `256-bit AES` permission locks (`crypto/rand` ephemeral owner password, never logged or persisted).
* Automated post-redaction checks MUST verify that redacted text cannot be extracted even after stripping owner permissions.

## Licensing & Distribution Constraints
* Project licence is **AGPL-3.0**, hosted in a public GitHub repository (`adamfloater/pdf-workbench`), satisfying Ghostscript (`gswin64c.exe` / `gsdll64.dll`) and Phase 4 MuPDF (`mutool.exe`) AGPL-3.0 obligations at £0 commercial cost.
* Every distributed `.zip` MUST include `LICENSES/` containing AGPL-3.0 (PDF Workbench + Ghostscript + MuPDF when bundled) and Apache-2.0 (`qpdf` + `PDF.js`) notices.

## Task Execution Discipline (For Coding Agents)
* Read `specs/<active-feature>/contracts/` before editing any Go struct, HTTP route, or JS fetch call — contracts are the single source of truth across tasks.
* Modify **only** the files listed in your assigned task ID (`T00X`) so parallel tasks (`[P]`) never collide in Git.
* Never weaken, skip, or delete an existing test to turn a red suite green.

## Governance
This Constitution supersedes ad-hoc agent preferences. Any change to stack dependencies, licensing, privacy boundaries, or original-file safety rules requires explicit approval from the product owner (`Stitch-Adjacent`) and a version bump here.

**Version**: 1.0.0 | **Ratified**: 2026-11-21 | **Last Amended**: 2026-11-21
