//go:build windows

package engine

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// locatePaths prefers the engines bundled beside the executable; PATH is a
// deliberate test-only opt-in, never a silent fallback on an office PC.
func locatePaths() (qpdf string, gs string, err error) {
	exe, err := os.Executable()
	if err != nil {
		return "", "", fmt.Errorf("locate executable: %w", err)
	}
	binDir := filepath.Join(filepath.Dir(exe), "bin")
	qpdf = filepath.Join(binDir, "qpdf.exe")
	gs = filepath.Join(binDir, "gswin64c.exe")
	if isFile(qpdf) && isFile(gs) {
		return qpdf, gs, nil
	}
	if os.Getenv("PDFWB_ALLOW_PATH_FALLBACK") != "1" {
		return "", "", errors.New("bundled engines are missing from bin/ next to PDFWorkbench.exe")
	}
	qpdf, err = exec.LookPath("qpdf")
	if err != nil {
		return "", "", fmt.Errorf("qpdf is not on PATH: %w", err)
	}
	gs, err = exec.LookPath("gswin64c")
	if err != nil {
		return "", "", fmt.Errorf("Ghostscript is not on PATH: %w", err)
	}
	return qpdf, gs, nil
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// configureCmd stops a console window flashing open on every engine call.
func configureCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
