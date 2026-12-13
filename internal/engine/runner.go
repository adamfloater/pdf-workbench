// Package engine locates and runs the bundled PDF engines without hanging on
// interactive input or retaining unbounded output.
package engine

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const (
	defaultTimeout = 120 * time.Second
	maxCaptured    = 32 << 10 // 32 KiB per stream is ample for diagnostics
)

// EngineStatus reports the resolved engine binaries and their versions.
type EngineStatus struct {
	QpdfPath    string `json:"qpdfPath"`
	QpdfVersion string `json:"qpdfVersion"`
	GsPath      string `json:"gsPath"`
	GsVersion   string `json:"gsVersion"`
}

// Runner holds the resolved engine binaries.
type Runner struct {
	QpdfBin        string
	GsBin          string
	DefaultTimeout time.Duration
}

// Locate resolves the engine binaries for the current platform.
func Locate() (*Runner, error) {
	qpdf, gs, err := locatePaths()
	if err != nil {
		return nil, err
	}
	return &Runner{QpdfBin: qpdf, GsBin: gs, DefaultTimeout: defaultTimeout}, nil
}

// SelfCheck runs --version on both engines and reports their versions.
func (r *Runner) SelfCheck(ctx context.Context) (*EngineStatus, error) {
	qpdfOut, _, err := r.runCmd(ctx, r.QpdfBin, "--version")
	if err != nil {
		return nil, fmt.Errorf("qpdf version check failed: %w", err)
	}
	gsOut, _, err := r.runCmd(ctx, r.GsBin, "--version")
	if err != nil {
		return nil, fmt.Errorf("Ghostscript version check failed: %w", err)
	}
	return &EngineStatus{
		QpdfPath:    r.QpdfBin,
		QpdfVersion: parseVersion(qpdfOut),
		GsPath:      r.GsBin,
		GsVersion:   parseVersion(gsOut),
	}, nil
}

// runCmd never waits on a terminal: stdin is nil (the null device), the
// context gets a timeout when the caller supplied none, and output is bounded.
func (r *Runner) runCmd(ctx context.Context, bin string, args ...string) (string, string, error) {
	timeout := r.DefaultTimeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = waitDelayFor(ctx) // stop waiting on pipes held by an engine's grandchild
	cmd.Stdin = nil
	configureCmd(cmd)
	var stdout, stderr boundedBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return stdout.String(), stderr.String(), ctxErr
	}
	return stdout.String(), stderr.String(), err
}

var versionPattern = regexp.MustCompile(`\d+(?:\.\d+)+`)

// waitDelayFor bounds how long Wait lingers for output pipes after the process
// exits or the context ends. The cap must fit inside the caller's deadline:
// a fixed 2s added to a 100ms timeout made SelfCheck return at 2.1s.
func waitDelayFor(ctx context.Context) time.Duration {
	const (
		maxDelay = 2 * time.Second
		minDelay = 100 * time.Millisecond
	)
	delay := maxDelay
	if deadline, ok := ctx.Deadline(); ok {
		if remaining := time.Until(deadline); remaining < delay {
			delay = remaining
		}
	}
	if delay < minDelay {
		delay = minDelay // WaitDelay of zero means "wait forever"
	}
	return delay
}

func parseVersion(out string) string {
	for _, line := range strings.Split(out, "\n") {
		if v := versionPattern.FindString(line); v != "" {
			return v
		}
	}
	return ""
}

// boundedBuffer keeps the tail of a command's output from growing without
// limit; excess bytes are consumed and dropped, never retained.
type boundedBuffer struct {
	bytes.Buffer
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if b.Len() >= maxCaptured {
		return n, nil
	}
	if remain := maxCaptured - b.Len(); n > remain {
		p = p[:remain]
	}
	_, err := b.Buffer.Write(p)
	return n, err
}
