//go:build windows

package dialog

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// comdlg32 flags, per the Win32 common dialog documentation.
const (
	ofnAllowMultiSelect = 0x0002
	ofnExplorer         = 0x00080000
	ofnFileMustExist    = 0x00001000
	ofnPathMustExist    = 0x00000800
	ofnNoChangeDir      = 0x00000008
	ofnOverwritePrompt  = 0x00000002
)

// bufferBytes is the 64 KB UTF-16 buffer the brief requires. The common dialog
// needs room for the deepest legal path plus a multi-selection list.
const bufferBytes = 64 << 10

// OpenPDFs shows the Windows multi-select file dialog for PDFs.
//
// The dialog is given OFN_ALLOWMULTISELECT | OFN_EXPLORER | OFN_FILEMUSTEXIST |
// OFN_PATHMUSTEXIST | OFN_NOCHANGEDIR into a 64 KB UTF-16 buffer. Depending on
// the choice the buffer holds either one file path or a folder name followed by
// a null-separated list of files; parseMultiSelectUTF16 understands both shapes.
func (nativePicker) OpenPDFs(title string) ([]string, error) {
	buffer := make([]uint16, bufferBytes/2)
	copy(buffer, ensureUTF16(strings.TrimSpace(title)))

	flags := ofnAllowMultiSelect | ofnExplorer | ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir
	fileName := &buffer[0]

	ofn := openFileNameStruct{
		lStructSize: uint32(unsafe.Sizeof(openFileNameStruct{})),
		lpstrFilter: pdfFilterW(),
		lpstrFile:   fileName,
		nMaxFile:    uint32(len(buffer)),
		lpstrTitle:  utf16Ptr(title),
		Flags:       uint32(flags),
		lpstrDefExt: utf16Ptr("pdf"),
	}
	if err := getOpenFileNameW(&ofn); err != nil {
		if errors.Is(err, errCancel) {
			return nil, ErrCanceled
		}
		return nil, fmt.Errorf("The file dialog could not be shown. (%s)", err)
	}

	chosen := parseMultiSelectUTF16(buffer)
	if len(chosen) == 0 {
		return nil, ErrCanceled
	}
	return chosen, nil
}

// SavePDF shows the Windows save dialog with an overwrite prompt and a .pdf
// default extension, returning the chosen path.
func (nativePicker) SavePDF(title string, defaultDir string, defaultName string) (string, error) {
	name := strings.TrimSpace(defaultName)
	if name == "" {
		name = "Merged Document.pdf"
	}
	if !hasPDFExtension(name) {
		name = ensurePDFExtension(name)
	}
	dir := defaultSaveDir(defaultDir)

	buffer := make([]uint16, bufferBytes/2)
	copy(buffer, ensureUTF16(name))

	flags := ofnOverwritePrompt | ofnExplorer | ofnPathMustExist | ofnNoChangeDir
	ofn := openFileNameStruct{
		lStructSize:     uint32(unsafe.Sizeof(openFileNameStruct{})),
		lpstrFilter:     pdfFilterW(),
		lpstrFile:       &buffer[0],
		nMaxFile:        uint32(len(buffer)),
		lpstrInitialDir: utf16Ptr(dir),
		lpstrTitle:      utf16Ptr(title),
		Flags:           uint32(flags),
		lpstrDefExt:     utf16Ptr("pdf"),
	}
	if err := getSaveFileNameW(&ofn); err != nil {
		if errors.Is(err, errCancel) {
			return "", ErrCanceled
		}
		return "", fmt.Errorf("The save dialog could not be shown. (%s)", err)
	}

	chosen := strings.TrimSpace(utf16ToString(buffer))
	if chosen == "" {
		return "", ErrCanceled
	}
	if !hasPDFExtension(chosen) {
		chosen = ensurePDFExtension(chosen)
	}
	return chosen, nil
}

// RevealInFolder opens Explorer with filePath selected using the
// /select,<path> command line form, with a closed stdin and a bounded lifetime.
func (nativePicker) RevealInFolder(filePath string) error {
	if strings.TrimSpace(filePath) == "" {
		return errors.New("There is no file to show in Explorer.")
	}
	clean := filepath.Clean(filePath)
	if _, err := os.Stat(clean); err != nil {
		return fmt.Errorf("Could not show '%s' in Explorer because the file is missing. (%v)", filepath.Base(clean), err)
	}

	ctx, cancel := contextFor(context.Background())
	defer cancel()

	// The path is passed as one argv item, so spaces and Unicode need no quoting
	// and the shell never re-interprets the path.
	cmd := exec.CommandContext(ctx, "explorer.exe", "/select,"+clean)
	cmd.Stdin = nil
	configureCmd(cmd)
	if err := cmd.Run(); err != nil {
		// explorer.exe exits non-zero when another Explorer window owns the
		// shell; that still reveals the file, so treat it as success.
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return nil
		}
		return fmt.Errorf("Could not open Explorer for '%s'. (%v)", filepath.Base(clean), err)
	}
	return nil
}

// configureCmd stops a console window flashing open when a helper process starts
// on Windows. explorer.exe is the helper the brief names; applying it to every
// child here means no helper can flash a console.
func configureCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}

// openFileNameStruct mirrors OPENFILENAMEW. Field order and types follow the
// Win32 definition exactly; lStructSize is always the size in bytes.
type openFileNameStruct struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hprtWnd           uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	Flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	lpReserved        *uint16
	lReservedSize     uint32
	dwFlags           uint32
}

// pdfFilterW returns the PDF filter as UTF-16: "PDF Files\0*.pdf\0All Files\0*.*\0\0".
func pdfFilterW() *uint16 {
	filter := "PDF Files\x00*.pdf\x00All Files\x00*.*\x00\x00"
	units := ensureUTF16(filter)
	return &units[0]
}

// getOpenFileNameW calls comdlg32 GetOpenFileNameW and translates the result:
// TRUE on success, errCancel when the user dismissed the dialog, and a wrapped
// CommDlgExtendedError otherwise.
func getOpenFileNameW(ofn *openFileNameStruct) error {
	r1, _, callErr := procGetOpenFileNameW.Call(
		uintptr(unsafe.Pointer(ofn)),
	)
	if r1 != 0 {
		return nil
	}
	// A zero result is a dismissal when comdlg32 reports no extended error; any
	// other extended code means the dialog could not be shown at all.
	if code := CommDlgExtendedError(); code != 0 && code != 0xFFFFFFFF {
		return fmt.Errorf("%w: %s", errUnknownDialog, windows.Errno(code).Error())
	}
	if callErr != nil {
		return fmt.Errorf("%w: %w", errCancel, callErr)
	}
	return errCancel
}

// getSaveFileNameW calls comdlg32 GetSaveFileNameW with the same result handling.
func getSaveFileNameW(ofn *openFileNameStruct) error {
	r1, _, callErr := procGetSaveFileNameW.Call(
		uintptr(unsafe.Pointer(ofn)),
	)
	if r1 != 0 {
		return nil
	}
	if code := CommDlgExtendedError(); code != 0 && code != 0xFFFFFFFF {
		return fmt.Errorf("%w: %s", errUnknownDialog, windows.Errno(code).Error())
	}
	if callErr != nil {
		return fmt.Errorf("%w: %w", errCancel, callErr)
	}
	return errCancel
}

// CommDlgExtendedError returns the last extended error code from comdlg32, or
// zero when there is none. A result of 0xFFFFFFFF means "no error".
func CommDlgExtendedError() uint32 {
	ret, _, _ := procCommDlgExtendedError.Call()
	return uint32(ret)
}

var (
	procGetOpenFileNameW     = syscall.NewLazyDLL("comdlg32.dll").NewProc("GetOpenFileNameW")
	procGetSaveFileNameW     = syscall.NewLazyDLL("comdlg32.dll").NewProc("GetSaveFileNameW")
	procCommDlgExtendedError = syscall.NewLazyDLL("comdlg32.dll").NewProc("CommDlgExtendedError")
)

// errCancel is the sentinel for a dismissed dialog.
var errCancel = errors.New("dialog canceled by user")

// errUnknownDialog reports a common-dialog call that failed for a reason other
// than cancellation.
var errUnknownDialog = errors.New("common dialog failed")

// utf16ToString converts up to the first terminating zero code unit.
func utf16ToString(units []uint16) string {
	for i, unit := range units {
		if unit == 0 {
			return string(utf16.Decode(units[:i]))
		}
	}
	return string(utf16.Decode(units))
}

// utf16Ptr returns a pointer to a copy of s, kept alive by the caller for the
// duration of the dialog call.
func utf16Ptr(s string) *uint16 {
	if s == "" {
		return nil
	}
	units := ensureUTF16(s)
	return &units[0]
}
