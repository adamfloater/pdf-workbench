// Package dialog opens the operating system's own file pickers so users choose
// documents and a save location with the familiar native interface instead of a
// web file input.
//
// Every method reports cancellation as ErrCanceled, never as an error banner,
// and never blocks indefinitely: native dialogs are driven by the operating
// system, and any child process they spawn (macOS osascript, Windows explorer)
// is given a timeout and closed stdin.
package dialog

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
)

// ErrCanceled is returned when the user dismisses a dialog without choosing.
// The caller treats it as a normal outcome, not a failure.
var ErrCanceled = errors.New("dialog canceled by user")

// Picker is the native file interface of the application.
//
// The contract in specs/001-merge-and-organise/contracts/api-and-engines.md §1.3
// is the authority: these three signatures and no others.
type Picker interface {
	// OpenPDFs shows a multi-select PDF open dialog and returns the chosen
	// files in the order the user selected them. It returns ErrCanceled when
	// the user dismisses the dialog.
	OpenPDFs(title string) ([]string, error)

	// SavePDF shows a save-as dialog and returns the chosen destination path.
	// defaultDir is the folder to open in and defaultName the suggested file
	// name, for example "Merged Document.pdf". It returns ErrCanceled when
	// the user cancels.
	SavePDF(title string, defaultDir string, defaultName string) (string, error)

	// RevealInFolder opens the platform file manager with filePath selected,
	// so the user can see the saved result. A missing file or an unsupported
	// platform is an error.
	RevealInFolder(filePath string) error
}

// NewNativePicker returns the platform's real file dialogs.
func NewNativePicker() Picker {
	return nativePicker{}
}

// nativePicker is the implementation selected at compile time by the
// platform files in this package.
type nativePicker struct{}

// childTimeout bounds every helper child process (osascript, explorer) so a
// misbehaving binary cannot hang the application. The constant is generous
// because the real work is a short-lived process.
var childTimeout = 15 * time.Second

// contextFor returns ctx with a timeout when the caller supplied none.
func contextFor(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, childTimeout)
}

// defaultSaveDir resolves where a save dialog should open: the given folder
// when it exists and is a directory, the user's home folder otherwise, so a
// bare defaultDir never lands the file somewhere unexpected.
func defaultSaveDir(defaultDir string) string {
	if strings.TrimSpace(defaultDir) != "" {
		if info, err := os.Stat(defaultDir); err == nil && info.IsDir() {
			return defaultDir
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return home
}

// ensureUTF16 encodes s as UTF-16 code units, combining surrogate pairs so any
// Unicode text survives a round-trip through the buffer.
func ensureUTF16(s string) []uint16 {
	return utf16.Encode([]rune(s))
}

// validPDFExtension reports whether name carries a .pdf extension, so a save
// dialog that drops the suffix still writes a PDF the rest of the app can open.
func hasPDFExtension(name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".pdf")
}

// ensurePDFExtension appends .pdf when the chosen name lacks it, matching the
// common behaviour of the Windows common dialogs when OFN_EXTENNTION is set.
func ensurePDFExtension(name string) string {
	if strings.TrimSpace(name) == "" {
		return name
	}
	if hasPDFExtension(name) {
		return name
	}
	return name + ".pdf"
}

// parseMultiSelectUTF16 turns the buffer GetOpenFileNameW fills into the list
// of chosen files.
//
// The common dialog writes either:
//
//  1. one path, then a terminating null, or
//  2. when OFN_ALLOWMULTISELECT answers with a folder, the folder path, a null,
//     another null, then each chosen file on its own null-terminated segment.
//
// The second shape is why a folder looks like several files: after the folder
// there is an empty segment, which marks the reply as a folder, and only then
// do the following segments count as chosen files. A single path has no empty
// segment after it and is returned as the one file.
//
// The helper is pure, has no Win32 dependency, and is unit-tested on every OS,
// including for spaces and Unicode.
func parseMultiSelectUTF16(buffer []uint16) []string {
	if len(buffer) == 0 {
		return nil
	}

	// Decode the whole buffer and split on every null separator, so a folder
	// reply (folder, null, null, then each file) is not truncated at its first
	// separator. A missing terminator at the end still yields the path already
	// written.
	text := string(utf16.Decode(buffer))
	segments := strings.Split(text, "\x00")
	// Drop a single trailing empty segment: that is the buffer's terminator.
	// More than one empty after the folder is the folder marker plus padding,
	// and stripping them all would hide an empty selection.
	if n := len(segments); n > 0 && segments[n-1] == "" {
		segments = segments[:n-1]
	}
	if len(segments) == 0 {
		return nil
	}

	files := make([]string, 0, len(segments))
	for i, segment := range segments {
		switch {
		case segment == "":
			// The null between the folder marker and the file list is padding.
			continue
		case i == 0 && len(segments) > 1 && segments[1] == "":
			// Folder reply: the first segment names the folder, not a file.
			// Everything after the marker is the selected list (possibly empty).
			continue
		default:
			files = append(files, segment)
		}
	}
	if len(files) == 0 {
		return nil
	}
	return files
}

// contextFor returns ctx with a timeout when the caller supplied none.
