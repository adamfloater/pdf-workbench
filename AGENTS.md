# AGENTS.md — PDF Workbench

Orientation card for any coding or QA agent (`codey`, `pleakley`, `opencode`, subagents, Kanban workers).

## Read Before Touching Code
1. `.specify/memory/constitution.md` — Non-negotiable safety, stack, and spelling rules.
2. `specs/001-merge-and-organise/tasks.md` — Ordered task queue, `[P]` parallel flags, and explicit dependencies.
3. `specs/001-merge-and-organise/contracts/api-and-engines.md` — Exact Go types, JSON schemas, and `qpdf`/`gs` CLI flags. Do **not** invent field names or flags outside this file.
4. `ROADMAP.md` & `PLAN.md` — Full multi-phase context (Phases 0–5).

## Hard Rules (Summary)
* **Scope lock:** Touch **only** the file paths named in your assigned task (`T00X`). Do not implement later phases early.
* **Originals are read-only:** Never write to or overwrite an input PDF. Write to scratch temp first, verify with `qpdf --check`, then publish to a distinct path.
* **No extra dependencies:** Go `1.27` stdlib + `golang.org/x/sys` only. Vanilla HTML/CSS/JS + local `PDF.js` only.
* **Never hang:** Child processes (`qpdf`, `gs`) must run with `stdin` closed (or bound to an explicit non-blocking buffer), context timeout, and `HideWindow: true` on Windows.
* **Spelling:** **UK English** in UI strings, errors, and docs (`organise`, `licence`); **US English** in Go/JS identifiers.

## Standard Verification Commands
* Run fast local unit & integration suite (macOS / Linux):
  `go test ./... -v`
* Verify Windows `x86_64` cross-compilation from macOS:
  `GOOS=windows GOARCH=amd64 go build -ldflags "-H=windowsgui" -o dist/PDFWorkbench.exe ./cmd/pdfworkbench`
