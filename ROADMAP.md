# PDF Workbench — Roadmap

Incremental delivery aligned with **Product Specification v1.2 (§4)**. Every phase produces a working, testable artefact before moving on.

**Workflow per phase:**
`Codey builds slice + unit tests` → `GitHub Actions builds & tests win-x64 .zip` → `Pleakley runs adversarial test pass` → `Owner smoke-tests on Windows & approves next phase`

---

## Phase 0 — Repository, Engine Harness & Portable Windows CI
**Objective:** Prove end-to-end portable Windows packaging and engine execution before building features.

* **Tasks:**
  1. Initialise Git repository in `/Users/Shared/AI_Infrastructure/projects/Hermes Workspace/PDFWorkBench`, add `AGPL-3.0` `LICENSE`, `.gitignore`, and `go.mod`, and publish public repo `adamfloater/pdf-workbench` on GitHub.
  2. Build `internal/engine` runner (`exec_windows.go` with `HideWindow: true`, `exec_unix.go` for macOS) that locates bundled `bin/qpdf.exe` and `bin/gswin64c.exe` on Windows or `PATH` equivalents on macOS, and reports engine versions.
  3. Build `testdata/generate_fixtures.go` to create deterministic synthetic PDFs at test time (multi-page text PDFs, mixed orientation PDFs, high-DPI image PDFs, malformed PDFs) so no real documents are ever needed in git.
  4. Write `.github/workflows/build-and-test.yml` + `scripts/package-windows.ps1` to:
     * Cross-compile `PDFWorkbench.exe` (`win-x64`, `-H=windowsgui`).
     * Download and pin official Windows `x86_64` `qpdf` and Ghostscript binaries + licence notices into `PDFWorkbench/bin/` and `PDFWorkbench/LICENSES/`.
     * Run `go test ./...` on both `macos-latest` and `windows-latest` against the assembled portable folder.
     * Upload `PDFWorkbench-win64.zip` as a downloadable build artefact.
* **Pleakley gate:** Verify CI runs green on `windows-latest`, confirm `PDFWorkbench-win64.zip` contains all required DLLs/licences, and verify a `--self-check` CLI flag exits `0` on native `x86_64` Windows.
* **Completion criterion:** Downloadable `PDFWorkbench-win64.zip` starts up cleanly, verifies both bundled engines (`qpdf` and Ghostscript), and shuts down without flashing console windows.

---

## Phase 1 — Core Merge & Organise PDFs (Spec §2.1 — First Usable Release `v0.1.0`)
**Objective:** Ship a complete, everyday-usable Windows app for combining, ordering, and trimming PDFs.

* **Tasks:**
  1. **Safe file publishing (`internal/safefile`):** Implement read-only input check, canonical input≠output guard, non-overwriting output path check, scratch temp execution, and `qpdf --check` post-validation.
  2. **Merge & page-plan engine (`internal/engine/qpdf.go`):** Given an ordered page plan across 1..N source PDFs, assemble the output PDF supporting:
     * Document-level add, remove, and drag/button reorder.
     * Expanding any document to delete individual pages.
     * Inserting pages (all or selected range) from another PDF at any position.
  3. **Native OS dialogues (`internal/dialog`):** Native multi-file PDF picker (`Open`), native `Save As` PDF picker (defaulting to a safe new filename), and `Show in Folder` (`explorer.exe /select,...` on Windows).
  4. **Embedded Web UI (`internal/server` + `web/`):**
     * Clean, jargon-free single-screen layout with token-protected loopback API (`127.0.0.1`).
     * Bundled offline `PDF.js` page thumbnail previews so users can see exactly which pages they are keeping, deleting, or inserting before saving.
     * Clear success banner with output size, page count, and **Show in Folder** button; plain-English error messages for unreadable PDFs.
     * **User-access password handling (never hang):** Detect user-password-protected PDFs immediately on add (`qpdf --requires-password` exit `0`), prompt the user in the UI to enter the password (passed safely via `--password-file`, never interactive stdin), or let them cancel/skip the file cleanly.
* **Pleakley gate:**
  * Automated assertions across normal, rotated, encrypted (must refuse cleanly), corrupt, and awkward-filename (`spaces`, `Unicode`, `#`, `(1)`) fixtures.
  * Verify `SHA-256` of every input PDF is byte-for-byte identical after merge, page deletion, page insertion, error, and mid-run cancellation.
  * Verify expected output page count and order match the submitted page plan on both macOS and `windows-latest`.
* **Owner gate (`v0.1.0`):** Download `PDFWorkbench-win64.zip` and test real office workflow on Windows (including work PC). *(Note: optional inline size-reduction toggle from §2.1 lights up in Phase 2 once the compression engine lands.)*

---

## Phase 2 — Reduce PDF File Size (Spec §2.2 + §2.1 Size Hook — `v0.2.0`)
**Objective:** Reliable single-file and batch size reduction with a **25 MB** default target and an honest readability floor.

* **Tasks:**
  1. **Compression ladder (`internal/engine/ghostscript.go` + `qpdf.go`):**
     * Step 0: Lossless structural cleanup (`qpdf --object-streams=generate --compress-streams=y`) — if already at or below target size, stop immediately with zero quality loss.
     * Steps 1–3: Stepped Ghostscript `pdfwrite` downsampling tiers (e.g. *High / 200 DPI*, *Balanced / 150 DPI*, *Compact / 120 DPI* readability floor) run in scratch space until the output meets the target MB (`1 MB = 1,048,576 bytes`).
     * Never upsample low-DPI images; if input is already under target (or compression makes a tiny vector PDF larger), explain clearly and copy/keep lossless output rather than inflating the file.
     * **Quality floor protection:** If even the lowest safe tier (`120 DPI` floor) stays above the requested MB target, do **not** crush images into unreadable mush — report the smallest readable size achieved, explain clearly why the target could not be reached cleanly, and let the user decide whether to keep that readable copy.
  2. **Batch runner:** Process multiple PDFs sequentially with per-file progress, cancellation support, chosen output folder, safe non-overwriting output names (e.g. `<name>_reduced.pdf`), and summary results per file.
  3. **UI integration:**
     * Dedicated **Reduce File Size** tab (single or multiple PDFs, target size input defaulting to `25` MB, output folder picker, per-file before/after size report).
     * Wire the **"Reduce file size"** option directly into the **Merge & Organise** tab (§2.1) so users can shrink either an individual source document or the final merged PDF in one step.
* **Pleakley gate:**
  * Test against synthetic 30–60 MB high-DPI scan fixtures, fine-print (6–7 pt) fixtures, already-small text PDFs, and impossible targets (e.g. asking for `0.1 MB` on a 50-page scan to verify the plain-English quality refusal fires instead of producing illegible pages).
  * Verify batch partial-failure isolation (one bad file in a batch of five fails cleanly while the other four succeed; originals untouched).
* **Owner gate (`v0.2.0`):** Eye-check legibility of compressed real-world PDFs on Windows and confirm target-miss wording is clear for office users.

---

## Phase 3 — Investigate & Repair Problematic PDFs (Spec §2.3 — `v0.3.0`)
**Objective:** Rebuild misbehaving PDFs via a clean `PDF → PostScript → PDF` round-trip.

* **Tasks:**
  1. **PostScript round-trip engine (`internal/engine/ghostscript.go`):**
     * Stage 1: Convert selected input PDF to temporary PostScript in scratch (`-sDEVICE=ps2write`).
     * Stage 2: Distil temporary PostScript back to a fresh PDF (`-sDEVICE=pdfwrite` with standard font embedding, compatibility level `1.7`, auto-rotate off/page-by-page preserved, lossless/high-quality image defaults).
     * Stage 3: Validate the recreated PDF (`qpdf --check` + non-zero page count check), clean up the intermediate `.ps` file (which can be large), and publish to the user's chosen save location (defaulting to `<name>_repaired.pdf`).
     * Keep Distiller-equivalent flags in a clean, isolated parameter struct so owner-supplied **Adobe Distiller `.joboptions`** values can be plugged in directly if needed.
  2. **Repair UI tab:**
     * Select one (or more) problematic PDFs, choose where to save, run rebuild with clear stage progress (`Converting to PostScript…` → `Rebuilding PDF…` → `Checking output…`).
     * Report clear pass/fail status, page count before/after, output file size, plain-English explanation if a file is too damaged (or password-locked) to convert, and one-click **Show in Folder**.
* **Pleakley gate:**
  * Test with structurally quirky/damaged synthetic PDFs, verify intermediate `.ps` scratch files are always deleted even on failure/cancellation, verify originals remain untouched, and confirm clear failure reporting on truncated/non-PDF inputs.
* **Owner gate (`v0.3.0`):** Test against real problematic office PDFs that misbehave when printing or opening; decide whether default rebuild settings suffice or if your Adobe Distiller config should be mapped in.

---

## Phase 4 — Permanent PDF Redaction (Blackout + Auto Permission-Lock) & Basic Restriction Removal (`v0.4.0`)
**Spec:** `specs/004-redact-and-permissions/spec.md`
**Objective:** Let office users permanently black out sensitive sections of PDFs (destroying underlying text/pixels and auto-locking output permissions with a strong generated password), and strip nuisance basic permissions on incoming PDFs when needed.

* **Tasks:**
  1. **True destructive redaction engine (`internal/engine/mupdf.go` + `qpdf.go`):**
     * Bundle portable `mutool.exe` (`MuPDF 1.28.5`, AGPL-3.0 — same Artifex licence as Ghostscript) into `PDFWorkbench/bin/`.
     * Apply user-marked blackout boxes (`[x0, y0, x1, y1]` mapped accurately across page rotation/crop boxes) via `mutool run` (`PDFPage.applyRedactions` with `REDACT_TEXT_REMOVE` + `REDACT_IMAGE_PIXELS`), physically deleting covered characters and image pixels rather than drawing a cosmetic overlay, then rewrite cleanly (`mutool clean -gggg`) to purge old object/xref remnants.
     * Run an automated **post-redaction verification check** on the scratch file confirming zero text survives inside every redacted rectangle before allowing save (plus optional **Flatten blacked-out pages to 300 DPI image** checkbox for maximum paranoia).
  2. **Automatic strong permission-locked save (`internal/engine/qpdf.go`):**
     * Generate a one-time 32-byte (`256-bit` entropy) cryptographic random owner password in Go (`crypto/rand`) — zero user involvement, never logged or saved — and apply `qpdf --encrypt` (`256-bit AES`, empty user open password `""`, `--modify=none --extract=n --annotate=n --form=n --assemble=n`, `--print=full` by default with optional toggle to block printing) via a `0600` scratch password file deleted immediately.
  3. **Blackout UI (`internal/server/web/`):**
     * Interactive offline `PDF.js` page viewer with both **highlight-text-to-blackout** and **drag-box blackout** tools (for single numbers/words or large paragraphs), multi-page mark review/removal, and **Apply Blackout & Save…** (`<name>_redacted.pdf` default).
  4. **Remove Basic PDF Restrictions:**
     * Identify PDFs encrypted with an empty user password (`qpdf --requires-password` exit `3`) and strip owner restrictions cleanly into a new copy via `qpdf --decrypt` (`<name>_unrestricted.pdf` default) for single or batch files.
* **Pleakley gate:**
  * **Leak-proof verification:** Redact known secret tokens on normal text pages, inline words, `90°/180°/270°` rotated pages, and OCR-layered scans; decrypt the saved output (`qpdf --decrypt` + `--qdf` raw stream expansion) and assert **zero** occurrences of redacted text survive anywhere in extracted text or raw PDF streams while surrounding text remains intact.
  * Verify saved redacted PDFs open without a password prompt, carry `256-bit AES` permission locks, leave zero password temp files behind, and keep original input `SHA-256` hashes untouched.
* **Owner gate (`v0.4.0`):** Test blackout selection ergonomics, print/viewer behaviour of permission-locked outputs, and restriction removal on real Windows PCs.

---

## Phase 5 — Polish & `v1.0.0` Stabilisation
**Objective:** Fold in real-world office feedback from `v0.1`–`v0.4` without expanding scope (§6).

* **Tasks:**
  1. Refine UI labels, button placement, error messages, and default filenames based on your Windows testing feedback.
  2. Tune Ghostscript compression steps or Distiller repair parameters if any real office documents surfaced edge cases.
  3. Tag `v1.0.0` GitHub Release with automated `PDFWorkbench-win64.zip` attachment and a one-page plain-English Quick Start guide inside the zip for office colleagues.
