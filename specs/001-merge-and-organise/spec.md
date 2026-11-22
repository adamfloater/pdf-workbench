# Feature Specification: Portable Harness & Core PDF Merge/Organise (Phases 0–1)

**Feature Branch**: `001-merge-and-organise`
**Created**: 2026-11-21
**Status**: Ready for Implementation
**Input**: `PDF Workbench — Product Specification v1.2.txt` (§1, §2.1, §3, §4, §5) + Product Owner decisions (2026-11-21)

## User Scenarios & Testing *(mandatory)*

### User Story 1 — Portable Zero-Install Launch & Engine Self-Check (Priority: P1)

An office user unzips `PDFWorkbench-win64.zip` into a standard user folder (e.g. Desktop or Documents) on a locked-down Windows 64-bit PC with no admin rights and no pre-installed runtimes, double-clicks `PDFWorkbench.exe`, and gets a working local interface in their browser with no flashing black terminal windows.

**Why this priority**: Proves the delivery vehicle works on Windows `x86_64` before building UI features on top of an unproven bundle.

**Independent Test**: Run `PDFWorkbench.exe --self-check` on a clean Windows `x86_64` runner (`windows-latest`) and verify exit code `0` with both `qpdf` and Ghostscript versions detected from `./bin/`.

**Acceptance Scenarios**:

1. **Given** `PDFWorkbench-win64.zip` is extracted to a standard user directory, **When** `PDFWorkbench.exe --self-check` runs, **Then** it locates `bin/qpdf.exe` and `bin/gswin64c.exe`, verifies both respond without spawning visible console windows, and exits `0`.
2. **Given** `PDFWorkbench.exe` is launched normally, **When** the local loopback server starts on `127.0.0.1`, **Then** the default browser opens the workbench UI and `LICENSES/` is present alongside the executable.

---

### User Story 2 — Combine, Reorder & Save Multiple PDFs Safely (Priority: P1) 🎯 MVP

An office user selects multiple PDF documents via the native Windows file dialogue, sees them in order, moves documents up or down (or removes a mistake), chooses where to save the combined file via the native `Save As` dialogue, merges them into a single PDF, and clicks **Show in Folder** to locate the result — with every original PDF left completely untouched.

**Why this priority**: Core everyday workflow stated in Spec §4 ("Start with a working version of the core PDF merge functionality").

**Independent Test**: Add 3 multi-page synthetic PDFs, reorder them (`C, A, B`), remove `A`, merge to a new output path, and assert the output parses cleanly with expected page order while input `SHA-256` hashes remain unchanged.

**Acceptance Scenarios**:

1. **Given** two or more valid PDFs are added, **When** the user reorders the list and clicks **Merge & Save**, **Then** the saved PDF contains the exact pages in the displayed order and passes `qpdf --check`.
2. **Given** the user attempts to choose an output path matching one of the input PDFs, **When** they try to save, **Then** the application refuses in plain English and leaves the input file untouched.
3. **Given** a merge succeeds, **When** the completion message appears, **Then** it displays total page count, file size, and a **Show in Folder** button that highlights the saved file in Windows Explorer.

---

### User Story 3 — Preview Pages, Delete Individual Pages & Insert Pages from Another PDF (Priority: P2)

Within the same merge screen, the user expands any selected PDF (or the assembled sequence) to see offline page thumbnails, deletes unwanted individual pages (e.g. a blank trailing scan page), or inserts specific pages from another PDF at a chosen position before saving.

**Why this priority**: Delivers the "organise and edit without opening several tools" requirement in Spec §2.1.

**Independent Test**: Load a 3-page PDF (`A1, A2, A3`), delete page `2`, insert page `1` of a second PDF (`B1`) between `A1` and `A3`, save, and verify the 3-page output matches `[A1, B1, A3]`.

**Acceptance Scenarios**:

1. **Given** a multi-page PDF is in the list, **When** the user expands its pages, **Then** page thumbnails render locally via bundled `PDF.js` with zero internet requests.
2. **Given** a user marks page 2 of a 3-page document as deleted, **When** they merge and save, **Then** the saved output contains only pages 1 and 3, and the original 3-page file on disk is unchanged.
3. **Given** a user clicks **Insert Pages from PDF…** at a chosen position, **When** they pick another PDF and select all pages or a page selection (e.g. `1-2, 4`), **Then** those pages appear in the ordered plan at that position and merge into the output.

---

### User Story 4 — Prompt Cleanly for User-Access Passwords Without Hanging (Priority: P2)

When an office user adds a PDF protected by a user open password, the application never freezes waiting on a hidden background prompt; instead it immediately asks the user in the UI to enter that file's password (or skip the file), while PDFs that merely carry basic owner restrictions (empty open password) load straight away without nagging.

**Why this priority**: Prevents catastrophic UI hangs on encrypted office attachments. *(Note: Dedicated stripping of basic owner permissions is scheduled in `ROADMAP.md` Phase 4.)*

**Independent Test**: Inspect a `qpdf`-encrypted PDF requiring a user password with no password supplied; verify the call returns `requiresPassword: true` within 2 seconds without blocking, then re-inspect with the correct password and verify page count loads.

**Acceptance Scenarios**:

1. **Given** a PDF requires a user access password, **When** the user selects it, **Then** the backend detects `qpdf --requires-password` exit `0` within 2 seconds and the UI shows a password entry prompt with **Unlock** and **Skip File** buttons.
2. **Given** the user enters the wrong password, **When** they click **Unlock**, **Then** a plain-English "Incorrect password — please try again or skip this file" message appears and they can retry or skip.
3. **Given** a PDF has owner permission flags (`no-print` / `no-copy`) with an empty user password (`qpdf --requires-password` exit `3`), **When** the user adds it, **Then** it opens for inspection without prompting for a password; if `qpdf` refuses assembly due to encryption restrictions unless decrypted or warns, the error/status is surfaced in plain English.

---

### Edge Cases

* **Spaces, Unicode & special characters in paths:** Paths like `C:\Users\J. O'Connor\Documents\Matter #42 (Draft) — Café.pdf` work identically to plain ASCII paths.
* **Corrupt or non-PDF files:** A truncated `.pdf` or a `.docx` renamed to `.pdf` fails fast on inspection with *"Could not read '<filename>' — this file does not appear to be a valid PDF"*, without crashing the session or dropping already-added valid files.
* **All pages deleted:** If the user deletes every page so 0 pages remain in the plan, **Merge & Save** is disabled with a clear hint (*"Keep at least one page to save a PDF"*).
* **Existing output filename:** If the chosen save path already exists on disk and was confirmed in the OS `Save As` dialogue, it still MUST NOT match any input file; programmatic default suggestions always append `(1)`, `(2)`, etc. rather than overwriting.
* **Windows file locking:** Input files are never held open between API calls, so the user can move or open their originals in Adobe Reader while PDF Workbench is running.

## Requirements *(mandatory)*

### Functional Requirements

* **FR-001**: System MUST run on 64-bit Windows (`x86_64`) from an extracted folder without installation, registry edits, administrator privileges, or pre-installed runtimes.
* **FR-002**: System MUST hide all child-process console windows on Windows (`CREATE_NO_WINDOW`) and compile `PDFWorkbench.exe` as a GUI subsystem binary (`-H=windowsgui`).
* **FR-003**: System MUST bind its local UI server strictly to `127.0.0.1` and require a per-session random `X-Workbench-Token` header on all `/api/*` endpoints.
* **FR-004**: Users MUST be able to select one or more PDFs using the OS-native file picker, remove any item, and reorder items before merging.
* **FR-005**: Users MUST be able to preview page thumbnails completely offline, delete individual pages, and insert pages from another PDF at any position in the ordered plan.
* **FR-006**: Users MUST be able to choose the output file location using the OS-native `Save As` dialogue.
* **FR-007**: System MUST reject any output path that resolves to any input file path (after symlink resolution and case-insensitive path normalisation on Windows).
* **FR-008**: System MUST execute merges into an isolated scratch temporary file, verify the result via `qpdf --check` and expected page count, and remove scratch files on completion or error.
* **FR-009**: System MUST NEVER modify, overwrite, or delete any input PDF under any outcome (success, failure, or cancellation).
* **FR-010**: System MUST detect user-password-protected PDFs without hanging (`stdin` closed, bounded timeout) and prompt the user in the UI to enter the password (passed via a temporary `0600` password file deleted immediately after use) or skip the file.
* **FR-011**: System MUST report clear, jargon-free success and error messages in UK English and provide a **Show in Folder** action on saved outputs.
* **FR-012**: Repository and CI pipelines MUST generate and use **synthetic PDFs only**.

### Key Entities

* **SourceDocument**: A read-only reference to an input PDF on disk (`id`, canonical `path`, `filename`, `sizeBytes`, `pageCount`, `encryptionStatus`, optional in-memory `password` held only for the active session).
* **PageSlice**: A contiguous or enumerated selection of 1-based pages from a `SourceDocument` (`docId`, `pages` list e.g. `[1, 3, 4]`) forming one block in the user's ordered assembly plan.
* **MergeJobResult**: Verified outcome of an assembly operation (`outputPath`, `pageCount`, `sizeBytes`, `warnings` if `qpdf` exited `3`).

## Success Criteria *(mandatory)*

### Measurable Outcomes

* **SC-001**: `go test ./...` passes 100% on both `macos-latest` and `windows-latest` (`x86_64`), including `SHA-256` immutability assertions across all input fixtures.
* **SC-002**: Merging 5 documents (totalling 50 pages) completes in under 3 seconds on standard hardware with zero visible console flashes on Windows.
* **SC-003**: Inspecting a user-password-locked PDF returns a password-required response in under 2 seconds (never blocking indefinitely).
* **SC-004**: Zero outbound network requests occur when loading the UI and previewing PDF thumbnails (verified with offline/loopback-only CSP).

## Assumptions

* Every target Windows 10/11 office PC has Microsoft Edge or Chrome installed as a default browser capable of rendering ES modules and HTML5 `<canvas>` for `PDF.js`.
* Inline size-reduction inside the Merge tab (§2.1 bullet 3) will be wired in **Phase 2 (`002-reduce-file-size`)** once the Ghostscript compression ladder is built, per `ROADMAP.md`.
* Dedicated removal of basic owner permissions (`no-print`/`no-copy`) will be delivered in **Phase 4 (`004-remove-restrictions`)**, per `ROADMAP.md`.
