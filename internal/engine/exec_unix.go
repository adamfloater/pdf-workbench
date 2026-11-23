//go:build !windows

package engine

import (
	"fmt"
	"os/exec"
)

// locatePaths finds the engines on PATH in the developer/CI environment.
func locatePaths() (qpdf string, gs string, err error) {
	qpdf, err = exec.LookPath("qpdf")
	if err != nil {
		return "", "", fmt.Errorf("qpdf is not on PATH: %w", err)
	}
	gs, err = exec.LookPath("gs")
	if err != nil {
		return "", "", fmt.Errorf("Ghostscript is not on PATH: %w", err)
	}
	return qpdf, gs, nil
}

// configureCmd is a no-op away from Windows.
func configureCmd(cmd *exec.Cmd) {}
