# HANDOFF — PDF Workbench

Session notes for whoever picks this up next. Last updated **2026-12-05**.

Start with `AGENTS.md` (orientation card) and `.specify/memory/constitution.md` (non-negotiables). This file only records what those do not: what is actually on disk, what was decided, and what is still open.

---

## Task queue state

| Task | Status | Where |
|---|---|---|
| T001 module skeleton | **Done, committed** | `d3c6383`, follow-up `9b37a12` |
| T004 engine locator + runner | **Done, committed** | `71c119c`, follow-up `77f47aa` |
| T002 fixture generator | **Code written, uncommitted, box unticked** | `testdata/fixtures/generate.go`, `generate_test.go` (untracked) |
| T003 safefile guards + publisher | **Done, uncommitted, box ticked** | `internal/safefile/publish.go`, `publish_test.go` (untracked) |
| T005 pickers | Not started | — |

`git status` at handoff: branch `main`, clean except `?? internal/safefile/` and `?? testdata/`.

Whole repo is green: `go build ./...` exit 0, `go test ./...` passes for `internal/engine` and `internal/safefile`.

**Next unblocked work:** T002 and T003 only need committing; T005 is next in the wave. T007 is blocked on T002+T003+T004 all landing.

---

## T003 — what exists and what was decided

### Surface (contract §1.1, nothing added beyond it)

```go
func SameFile(pathA, pathB string) (bool, error)
func ValidateOutputPath(outputPath string, inputPaths []string) error
func NextAvailablePath(candidate string) string
func Publish(validatedScratchFile string, destPath string, inputPaths []string) error
```

### Decisions taken this session

1. **Case-insensitivity is simulated, not probed.** One unexported package var, `foldCase = runtime.GOOS == "windows"`, flipped from `publish_test.go` via `withCaseFolding(t, on)`. Probing the real volume was rejected: it would make the Windows-only test unfalsifiable on macOS, and the behaviour must be deterministic on both filesystems. If a future task needs a real probe, this var is the seam.
2. **`ValidateOutputPath` returns the contract's exact sentence** `Cannot overwrite an original input PDF. Please choose a new file name.` so T008 can pass it straight through for `SAME_AS_INPUT`. The test keeps its own copy of that literal (`contractOverwriteMessage`) so wording drift from the contract fails the build rather than being silently accepted.
3. **No `ErrOverwritesInput` sentinel.** Out of contract. If T008 finds string matching awkward, adding it is a contract change — raise it, don't slip it in.
4. **Comparison fails closed.** If `SameFile` cannot compare, `ValidateOutputPath` refuses the write. A failed save costs the user a retry; a wrong guess destroys an original.
5. **`SameFile` also checks hard links** (`os.SameFile`) after the path comparison, so a second name for an input is caught.
6. **`Publish` copies, the scratch file survives.** Temp sibling `.<base>.*.tmp` created in the destination folder (same volume, so `os.Rename` is atomic), `Sync` → `Chmod 0644` → `Close` → re-validate → rename. `os.CreateTemp` gives `0600`, hence the explicit chmod.
7. **Rename falls back to a direct copy** because `os.Rename` is refused on some network shares; destination is removed afterwards only if it did not exist before.
8. **Overwriting an existing destination is allowed** — the OS Save dialogue already prompted (`OFN_OVERWRITEPROMPT`). `NextAvailablePath` is the only suffixing route.
9. **`ValidateOutputPath` runs twice** in `Publish`: once before the temp file is created, once immediately before the rename. Closes the window where the user re-picks the input mid-save.
10. **No `os.MkdirAll`.** The Save dialogue guarantees an existing folder; a missing folder gets a plain-English error.

### Tests — 13 funcs, 22 assertions, all passing

`go test ./internal/safefile -v` → PASS, exit 0. Symlink cases `t.Skipf` when `os.Symlink` fails (Windows without developer mode) rather than failing the build.

Assertions worth knowing about, because they encode the safety property: rejection tests re-read the input and confirm its bytes are unchanged, and write tests assert no `.tmp` file is left in the destination folder.

---

## Gotchas that cost time or will cost time

- **Do not run `go mod tidy`.** `golang.org/x/sys v0.50.0` is still marked `// indirect` and **nothing imports it yet** — T004 used stdlib `syscall.SysProcAttr` for `HideWindow`. Tidy would drop the dependency and force a re-fetch. Leave it until a task actually imports `x/sys`.
- **`go.mod` says `go 1.27.3`**, `AGENTS.md` says `1.27`. Toolchain is genuinely 1.27.3 darwin/arm64. Not a conflict, just don't "fix" it.
- **macOS temp paths resolve through symlinks** (`/tmp` → `/private/tmp`, `/var` → `/private/var`). `t.TempDir()` therefore differs from `EvalSymlinks` output; `canonicalise` resolves the *parent* when the path itself does not exist, which is what makes this work. Do not "simplify" that fallback away.
- **`filepath.Ext` keeps the leading dot.** Suffixing needs `strings.TrimSuffix(filepath.Base(candidate), ext)` for the stem — otherwise you get `report.pdf (1)`.
- **Dangling symlinks count as occupied.** `NextAvailablePath` uses `os.Lstat`, not `os.Stat`.
- **Same-package test files share the namespace.** A test const with the same name as an implementation const is a redeclaration error, not shadowing. Cost one red build this session.
- **UK English in strings, US English in identifiers** — `organise`/`licence` in messages, `canonicalise` is a local name but exported identifiers stay US-neutral. Contract wording is the exception: copy it verbatim from `contracts/api-and-engines.md`.

---

## Verification commands that actually work here

```bash
go test ./internal/safefile -v                      # T003
go test ./...                                       # all current packages
go vet ./internal/safefile
gofmt -l internal/safefile/
GOOS=windows GOARCH=amd64 go build ./...            # cross-compile check
GOOS=windows GOARCH=amd64 go build -ldflags "-H=windowsgui" -o dist/PDFWorkbench.exe ./cmd/pdfworkbench
```

Environment: `qpdf 12.4.2`, `gs 10.08.0` both on PATH. Neither is exercised by T003 or T004 yet — first real use is T007.

---

## Open decisions waiting for a human

1. **Commit T002 + T003.** Both are complete and untracked. T002's `testdata/` was being edited concurrently by another agent; check `testdata/fixtures/` is in its final state before staging it in the same commit.
2. **Whether T008 should get an exported sentinel error** for the `SAME_AS_INPUT` mapping (see decision 3 above).
3. **`Publish` returns `nil` when the destination already is the scratch file** (a no-op rather than an error). Nothing in the contract covers this; flag it if T008's flow can ever reach that state, because silently "succeeding" there could mask a path bug upstream.

---

## Autonomous round — 2026-12-13 (Codey, owner away)

Orchestration used: Rex panes with OpenCode wrapper (T002/T003, earlier round), then no-Rex round — **Codey's Little Helper** (`pleakley-2`, solar-mini free on Nous) coded T006/T009 in its sandbox clone, Codey transplanted + verified; Codey coded T007/T008/T010/T011/T012 directly; original **Pleakley** tested. FreeBuff is **not** to be used for multiplexed orchestration (against its policies, owner ruling).

Committed this round (see `git log`):

- `3239d99` T007 qpdf inspect/merge/check (`internal/engine/qpdf.go`). Note: qpdf *recovers* truncated PDFs (`--show-npages` exit 3, accepted per contract §2 Step B), so truncated is **not** an `ErrInvalidPDF` inspect case — non-PDF files are.
- `f9b1235` T009 vendored PDF.js 4.10.38 (`internal/server/web/vendor/pdfjs/`). Integration note: `app.js` must set `workerSrc` to the `.min` worker explicitly (done in T011).
- `f049ab7` T006 `--self-check` wiring + `scripts/package-windows.ps1` + GitHub Actions workflow. **Written, not executed anywhere** (no PowerShell/Windows here, no GitHub remote): first real proof on first push.
- `78bf20f` T008 loopback server (all 8 endpoints, token auth, CSP, pinned `.mjs` MIME). Decrypt-for-streaming lives in `server.go` (`decryptToScratch`) to keep T008's file scope.
- `c42b23c` T010 core UI; `fa0e1a4` T011 thumbnails/delete/insert (range input validated 1..pageCount); `ee31c78` T012 desktop lifecycle — deviation: platform helpers live in `cmd/pdfworkbench/platform_unix.go` / `platform_windows.go` (build constraints make single-file impossible for MessageBoxW); `server.Done()` added to support quit→exit.

Open items:

1. **T013** adversarial suite — done (`6123e4d`, follow-up `2ce7ad7`). Note: the original Pleakley profile could not *author* it (free flat model spent 45 min in design monologue, never wrote a file); Codey wrote the suite and Pleakley audited it, finding two real gaps (registration fields not asserted; password-artefact check only covered `pdfwb-pw-` dirs) — both fixed.
2. **T014** public GitHub repo + CI green gate — **done**. `https://github.com/adamfloater/pdf-workbench` (public). First CI run failed on two real bugs, both fixed in `0f6e39a`: (a) `scripts/package-windows.ps1` downloaded into `$WorkDir` before creating it ("Could not find a part of the path"); (b) `runner.go` used a fixed `cmd.WaitDelay = 2s`, which stacked on top of a short context deadline and made `SelfCheck` return at 2.1s vs the 2.0s assertion — now `waitDelayFor(ctx)` clamps the delay inside the caller's deadline (floor 100ms so it never becomes "wait forever"). Runs `49149045123` and `49149775743` both green on macos-latest + windows-latest. Native Windows evidence: `--self-check` printed the bundled `PDFWorkbench\bin\qpdf.exe` 12.4.2 and `bin\gswin64c.exe` 10.08.0, then full `go test ./... -v` passed. Artefact `PDFWorkbench-win64.zip` (25.6 MB, 13 files) contains `PDFWorkbench.exe`, `bin/qpdf.exe`+`qpdf30.dll`+mingw runtime DLLs, `bin/gswin64c.exe`+`gsdll64.dll`, and the three `LICENSES/` files — plus `zlib-flate.exe` and `fix-qdf.exe`, which ride along on the `bin/*.exe` glob.
3. ~~`TestSelfCheckDefaultTimeout` flake margin~~ — fixed by the same `waitDelayFor` change; no longer margin-dependent.
4. ~~`package-windows.ps1` leaves the stage folder~~ — `/PDFWorkbench/` now gitignored (`199de4b`); the folder is still kept on disk deliberately for inspection.
