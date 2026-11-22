# Feature Specification: Permanent PDF Redaction (Blackout + Auto Permission-Lock) & Basic Restriction Removal (Phase 4)

**Feature Branch**: `004-redact-and-permissions`
**Created**: 2026-11-21
**Status**: Planned for Phase 4 (`v0.4.0`)
**Input**: Product Owner Phase 4 requirements (2026-11-21):
1. Select chunks or small bits of text PDFs to permanently black out, removing the underlying text so it is permanently unsearchable, and save as a permission-locked PDF using an automatically generated strong password with zero password management required from the user.
2. Remove basic owner permissions (`no-print`, `no-copy`, `no-edit`) from PDFs that open without a user access password.

---

## User Scenarios & Testing *(mandatory)*

### User Story 1 — Blackout Sections of a PDF & Permanently Destroy Underlying Text (Priority: P1) 🎯 Core Phase 4 Feature

An office user opens a text PDF, selects specific words/lines or drags rectangular masks over small snippets or whole paragraphs across one or more pages, reviews the marked regions visually, clicks **Apply Blackout & Save…**, and receives a new PDF where the blacked-out areas are solid black boxes, the underlying characters/pixels are physically deleted from the file (completely unsearchable and unrecoverable via copy-paste or text extraction), while untouched text on the rest of the page stays crisp and readable.

**Why this priority**: Drawing a cosmetic black rectangle over PDF text without deleting the text underneath is a classic data-leak failure; permanent content destruction is the entire value of redaction.

**Independent Test**: Load a synthetic PDF containing secret marker tokens (`SECRET_NI_NUMBER_99182`, `CLIENT_BANK_SORT_CODE`) alongside normal paragraph text, draw blackout boxes over the two secret tokens, apply redaction, then run both `qpdf --decrypt` and full-file text/stream extraction (`mutool draw -F txt` / raw stream grep) on the saved PDF — verify zero occurrences of the secret tokens remain anywhere in the file while surrounding non-redacted sentences remain intact.

**Acceptance Scenarios**:

1. **Given** a multi-page text PDF is open in the **Blackout / Redact** view, **When** the user either highlights text spans or drags a freehand box over a region (large block or single word/number), **Then** a distinct preview mask highlights the targeted region and can be adjusted or removed before saving.
2. **Given** one or more blackout masks are placed, **When** the user clicks **Apply Blackout & Save…** and chooses an output filename, **Then** the engine permanently strips all text glyphs, vector paths, and image pixels intersecting those rectangles, replaces them with solid black fills, scrubs metadata/xref history, and leaves the original input PDF byte-for-byte untouched.
3. **Given** a saved blacked-out PDF is opened in any PDF viewer or text extractor, **When** someone searches (`Ctrl+F`), selects-all + copies, or inspects PDF object streams, **Then** none of the redacted text exists anywhere in the file.

---

### User Story 2 — Automatic Strong Permission Lock on Redacted Output (Zero User Password Hassle) (Priority: P1)

When saving a blacked-out PDF, the application automatically locks document permissions (blocking editing, text/graphic copying, annotation, form modification, and page extraction while still allowing normal viewing and printing) using a cryptographically random strong owner password generated internally — the user never types, sees, stores, or shares a password, and recipients can open and read the PDF without being prompted for an open password.

**Why this priority**: Adds tamper/copy restrictions automatically without burdening office staff or recipients with password handoffs.

**Independent Test**: Save a redacted PDF with default settings; verify `qpdf --requires-password` returns exit `3` (encrypted, opens with empty user password), `qpdf --json` shows `256-bit AES` encryption with `modify=none`, `extract=n`, `annotate=n`, `assemble=n`, and `print=full`, and confirm no password was requested from the user or written to logs.

**Acceptance Scenarios**:

1. **Given** the user saves a blacked-out PDF, **When** the output is written, **Then** the backend generates a fresh 32-byte (`256-bit` entropy) random owner password via Go `crypto/rand`, applies `qpdf --encrypt` (`256-bit AES`, empty user password `""`), and immediately discards the generated owner password from memory and scratch.
2. **Given** a recipient opens the saved blacked-out PDF in Edge or Adobe Reader, **When** the file loads, **Then** it opens straight away without asking for a password, displays as permission-restricted (editing/copying disabled), and allows normal office printing (unless the user unticked **Allow printing** before saving).
3. **Given** an attacker strips the permission lock from the saved file using third-party tools, **When** they inspect the unlocked streams, **Then** the redacted text is still 100% absent because physical text destruction happened *before* encryption.

---

### User Story 3 — Remove Basic Permissions from Incoming PDFs (Priority: P2)

An office user receives a PDF that opens without a password in their viewer yet blocks merging, printing, or page organisation due to simple owner-permission flags; they run **Remove Permissions**, choose where to save, and get a clean unrestricted copy while keeping the original file unchanged.

**Why this priority**: Needed for everyday office bundle preparation when third-party PDFs carry nuisance `no-print` / `no-assemble` flags without an open password.

**Independent Test**: Encrypt a synthetic PDF with `qpdf --encrypt "" "ownerSecret" 256 --print=none --modify=none --extract=n`, run **Remove Permissions**, and verify `qpdf --requires-password` exits `2` (unencrypted) on the saved copy while the original retains its exact `SHA-256` hash.

**Acceptance Scenarios**:

1. **Given** one or more PDFs carry owner permission restrictions with an empty user open password, **When** the user runs **Remove Permissions** and chooses an output path/folder, **Then** each file is saved as `<name>_unrestricted.pdf` with encryption removed (`qpdf --decrypt`).
2. **Given** a selected PDF also requires a user open password to read, **When** the user adds it, **Then** the app prompts for that open password in the UI (never hanging) rather than attempting password cracking.

---

### Edge Cases

* **Rotated, cropped, or mixed-size pages (`/Rotate 90/180/270`, non-zero `/CropBox` origin):** Browser canvas coordinates `(x, y, width, height)` MUST be transformed through the page's exact PDF viewport matrix (`PDF.js` `viewport.convertToPdfPoint`) so a box drawn on a rotated landscape scan lands on the exact same words in PDF coordinates — tested explicitly on `0°`, `90°`, `180°`, and `270°` fixtures.
* **Partially overlapped characters / ligatures:** Any glyph whose bounding box intersects the blackout rectangle MUST be removed completely (never leave half-clipped or invisible selectable characters behind).
* **Hidden text layers in scanned PDFs (OCR sandwich PDFs):** Redaction MUST destroy *both* the covered image pixels AND the invisible OCR text glyphs sitting underneath the drawn box (`REDACT_IMAGE_PIXELS` + `REDACT_TEXT_REMOVE`).
* **Metadata, bookmarks, annotations & incremental-save history (`xref`):** Redacting page text is incomplete if an earlier incremental PDF revision or annotation comment still holds the old stream. Output MUST be rewritten cleanly as a fresh single-revision PDF (`mutool clean -gggg` + `qpdf` rewrite) with overlapping annotations deleted and document metadata sanitised if requested.
* **Optional "Flatten redacted pages to image" mode:** For unusually complex PDFs (e.g. exotic custom Type3 fonts), provide a one-click checkbox **Flatten blacked-out pages to image** that rasterises affected pages at 300 DPI after burning black boxes, guaranteeing zero text streams on redacted pages while keeping non-redacted pages as vector text.

---

## Requirements *(mandatory)*

### Functional Requirements

* **FR-401**: Users MUST be able to visually inspect any page of a PDF offline (`PDF.js`) and place one or more blackout rectangles either by **selecting text** (auto-fitting boxes around selected text spans) or by **click-and-dragging freehand boxes** of any size.
* **FR-402**: Users MUST be able to review, move/delete individual blackout marks across multiple pages before applying permanent redaction.
* **FR-403**: Applying redaction MUST **physically remove** all underlying text glyphs, vector line art, overlapping annotations, and covered image pixels within every marked rectangle (`mutool run` `PDFPage.applyRedactions(true, REDACT_IMAGE_PIXELS, REDACT_LINE_ART_REMOVE_IF_COVERED, REDACT_TEXT_REMOVE)`), never merely drawing an opaque rectangle over live text.
* **FR-404**: System MUST rewrite the redacted PDF cleanly to purge unreferenced objects, incremental-update history, and compressed stream remnants before locking permissions.
* **FR-405**: System MUST run an automated **post-redaction verification check** in scratch space (extracting text inside each target PDF rectangle on the redacted output to confirm extracted text is empty) before publishing; if any text survives inside a redacted box, publication MUST abort with an error rather than saving a leaky file.
* **FR-406**: By default, redacted outputs MUST be saved with **256-bit AES permission locking** (`qpdf --encrypt` with empty user password `""` and a fresh 32-byte `crypto/rand` owner password passed via `0600` scratch file and discarded immediately), locking modification, text/graphic extraction, commenting, form filling, and assembly while leaving printing enabled (`--print=full`, with an optional UI toggle to also block printing `--print=none`).
* **FR-407**: Never display, log, store, or ask the user to manage the auto-generated owner password.
* **FR-408**: Users MUST be able to strip owner permission flags (`qpdf --decrypt`) from single or batch PDFs that open without a user access password, saving to new files (`<name>_unrestricted.pdf` default).
* **FR-409**: Original input PDFs MUST remain strictly read-only and unmodified (`SHA-256` invariant).

### Key Entities

* **RedactionMark**: A single blackout region (`pageNumber` 1-based, PDF user-space `rect: [x0, y0, x1, y1]` in points + normalised preview coordinates for UI rendering).
* **PermissionLockPolicy**: Output encryption settings applied automatically after redaction (`enabled: true` default, `allowPrinting: true` default, ephemeral 256-bit random owner password generated per job).

## Success Criteria *(mandatory)*

### Measurable Outcomes

* **SC-401**: 100% of test fixtures (digital text, small inline numbers, rotated `90°/180°/270°` pages, and OCR-layered scans) contain **zero** occurrences of redacted strings in `mutool`/`Pdf` text extraction AND raw decompressed PDF byte streams (`qpdf --qdf`) after redaction.
* **SC-402**: Non-redacted text on the same page outside the blackout rectangles remains selectable and searchable in standard text mode.
* **SC-403**: Saved redacted PDFs open with zero password prompt in standard PDF viewers while reporting `256-bit AES` permission restrictions (`Copying: Not Allowed`, `Page Extraction: Not Allowed`, `Changing the Document: Not Allowed`).
* **SC-404**: Input `SHA-256` hashes remain 100% unchanged across all redaction and permission-removal operations.

## Technical & Licensing Notes (Verified 2026-11-21)

* **Engine**: Official portable Windows **MuPDF `1.28.5`** (`mupdf-1.28.5-windows.zip` → standalone `bin/mutool.exe`, SHA-256 verified on `mupdf.com/releases`) + already-bundled **`qpdf 12.4.2`** (`--encrypt` / `--decrypt` / `--check`).
* **Licence alignment**: MuPDF is published by Artifex under **AGPL-3.0-or-later** — the **exact same licence** already governing Ghostscript and our public `adamfloater/pdf-workbench` repository (`LICENSES/` updated in Phase 4).
