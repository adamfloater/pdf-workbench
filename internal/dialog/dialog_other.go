//go:build !windows && !darwin

package dialog

import (
	"errors"
	"fmt"
	"os/exec"
	"runtime"
)

// unsupportedPlatform is the plain-English error every non-native build returns.
var unsupportedPlatform = fmt.Errorf("file dialogs are not supported on this platform (%s)", runtime.GOOS)

// OpenPDFs reports that the platform has no native file dialog. The app must
// say so plainly rather than silently fall back to something that looks like a
// file input.
func (nativePicker) OpenPDFs(title string) ([]string, error) {
	return nil, unsupportedPlatform
}

// SavePDF reports that the platform has no native save dialog.
func (nativePicker) SavePDF(title string, defaultDir string, defaultName string) (string, error) {
	return "", unsupportedPlatform
}

// RevealInFolder reports that the platform has no folder reveal.
func (nativePicker) RevealInFolder(filePath string) error {
	if filePath == "" {
		return errors.New("There is no file to show in a folder.")
	}
	return unsupportedPlatform
}

// configureCmd is a no-op away from Windows: there is no console window to
// suppress on the platforms this file covers.
func configureCmd(cmd *exec.Cmd) {
}
