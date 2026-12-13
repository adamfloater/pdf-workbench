//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
)

// openBrowser opens url with the macOS/Linux default handler, detached.
func openBrowser(url string) error {
	cmd := exec.Command("open", url)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Start()
}

// showEnginesNotFound reports a Locate failure where a console exists.
func showEnginesNotFound(err error) {
	fmt.Fprintf(os.Stderr, "PDF Workbench could not find its PDF engines (qpdf and Ghostscript): %v\n", err)
	fmt.Fprintln(os.Stderr, "Please make sure the 'bin' folder next to PDFWorkbench.exe is present, or extract the entire ZIP folder before opening PDFWorkbench.exe.")
}
