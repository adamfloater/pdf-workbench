//go:build windows

package main

import (
	"os/exec"
	"syscall"
	"unsafe"
)

// openBrowser opens url via the shell file-protocol handler, hidden - the
// portable build is a windowsgui binary with no console of its own.
func openBrowser(url string) error {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}

var user32 = syscall.NewLazyDLL("user32.dll")

// showEnginesNotFound reports a Locate failure with a native message box -
// a windowsgui binary has no console to print errors to.
func showEnginesNotFound(err error) {
	const (
		mbOK       = 0x00000000
		mbIconStop = 0x00000010
	)
	text, _ := syscall.UTF16PtrFromString(
		"PDF Workbench could not find its 'bin' folder. Please extract the entire ZIP folder before opening PDFWorkbench.exe.")
	caption, _ := syscall.UTF16PtrFromString("PDF Workbench")
	proc := user32.NewProc("MessageBoxW")
	proc.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(caption)), mbOK|mbIconStop)
}
