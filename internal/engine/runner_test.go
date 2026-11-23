package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"
	"time"
)

// TestSelfCheck is the contract's acceptance seam: real local qpdf and gs
// binaries must both report a parseable version through the public API.
func TestSelfCheck(t *testing.T) {
	r, err := Locate()
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	status, err := r.SelfCheck(context.Background())
	if err != nil {
		t.Fatalf("SelfCheck: %v", err)
	}
	if status.QpdfPath == "" || status.GsPath == "" {
		t.Errorf("SelfCheck left a binary path empty: %+v", status)
	}
	version := regexp.MustCompile(`\d+\.\d+`)
	if !version.MatchString(status.QpdfVersion) {
		t.Errorf("qpdf version %q is not a version string", status.QpdfVersion)
	}
	if !version.MatchString(status.GsVersion) {
		t.Errorf("Ghostscript version %q is not a version string", status.GsVersion)
	}
	t.Logf("qpdf %s (%s); gs %s (%s)", status.QpdfVersion, status.QpdfPath, status.GsVersion, status.GsPath)
}

// TestSelfCheckDefaultTimeout proves a stalled engine cannot hang the app:
// the public SelfCheck call must return on Runner.DefaultTimeout.
func TestSelfCheckDefaultTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake engine uses /bin/sh; Windows uses bundled binaries in integration")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "qpdf")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nsleep 5\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := &Runner{QpdfBin: fake, GsBin: "gs", DefaultTimeout: 100 * time.Millisecond}
	start := time.Now()
	_, err := r.SelfCheck(context.Background())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("SelfCheck error = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("SelfCheck took %s after a 100ms timeout; child process was not stopped", elapsed)
	}
}

// TestSelfCheckWaitDelay proves a grandchild inheriting the output pipes
// cannot keep SelfCheck blocked long after the engine itself has exited.
func TestSelfCheckWaitDelay(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake engine uses /bin/sh; Windows uses bundled binaries in integration")
	}
	dir := t.TempDir()
	fake := filepath.Join(dir, "qpdf")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nsleep 5 &\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	r := &Runner{QpdfBin: fake, GsBin: "gs", DefaultTimeout: 10 * time.Second}
	start := time.Now()
	_, err := r.SelfCheck(context.Background())
	if err == nil {
		t.Fatal("SelfCheck ignored a grandchild still holding its output pipe")
	}
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Errorf("SelfCheck took %s waiting on an exited engine's pipe", elapsed)
	}
}
