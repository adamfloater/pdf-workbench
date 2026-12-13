// qpdf inspection and page assembly, following contracts §1.2 and the
// verified CLI recipes in contracts §2.
//
// Passwords travel only in a 0600 password file inside a scratch folder,
// deleted as soon as the command exits — never on the command line.
package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"pdfworkbench/internal/safefile"
)

// Sentinel errors callers match with errors.Is.
var (
	// ErrIncorrectPassword means a supplied user password did not open the PDF.
	ErrIncorrectPassword = errors.New("incorrect password")
	// ErrInvalidPDF means qpdf could not read the file as a PDF at all.
	ErrInvalidPDF = errors.New("invalid PDF")
)

// EncryptionState describes how a PDF is encrypted, per contract §1.2.
type EncryptionState string

const (
	// EncryptionNone: qpdf --requires-password exit 2 (not encrypted).
	EncryptionNone EncryptionState = "none"
	// EncryptionOwnerRestricted: exit 3 with an empty user password.
	EncryptionOwnerRestricted EncryptionState = "owner_restricted"
	// EncryptionUserPassword: exit 0 (a user password is required), or
	// exit 3 unlocked with a supplied non-empty password.
	EncryptionUserPassword EncryptionState = "user_password"
)

// InspectResult is the outcome of InspectPDF. When a user password is
// required and none (or no correct one) was supplied, PageCount is 0 and
// EncryptionState is EncryptionUserPassword with a nil error — the caller
// prompts for the password and inspects again.
type InspectResult struct {
	PageCount       int             `json:"pageCount"`
	EncryptionState EncryptionState `json:"encryptionState"`
}

// PageSlice selects pages from one input, in exact output order.
type PageSlice struct {
	InputPath string `json:"inputPath"`
	Password  string `json:"-"`     // optional user open password; never serialised to logs
	Pages     []int  `json:"pages"` // 1-based, e.g. [1, 3, 2]
}

// MergeResult describes a published merge.
type MergeResult struct {
	OutputPath string   `json:"outputPath"`
	PageCount  int      `json:"pageCount"`
	SizeBytes  int64    `json:"sizeBytes"`
	Warnings   []string `json:"warnings,omitempty"`
}

// InspectPDF reports page count and encryption state without modifying the
// file. See the type docs for the password-required shape.
func (r *Runner) InspectPDF(ctx context.Context, path string, password string) (*InspectResult, error) {
	if path == "" {
		return nil, invalidPDF(path, "no file path given")
	}
	_, stderr, code, err := r.runQpdf(ctx, password, "--requires-password", "--", path)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if code < 0 {
		return nil, err
	}
	var state EncryptionState
	switch code {
	case 2: // not encrypted
		state = EncryptionNone
	case 3: // supplied (or empty) password is valid
		if password == "" {
			state = EncryptionOwnerRestricted
		} else {
			state = EncryptionUserPassword
		}
	case 0: // a user password is required
		if password == "" {
			return &InspectResult{PageCount: 0, EncryptionState: EncryptionUserPassword}, nil
		}
		return nil, fmt.Errorf("%w for '%s'", ErrIncorrectPassword, filepath.Base(path))
	default:
		return nil, invalidPDF(path, firstDetail(stderr))
	}

	stdout, stderr, code, err := r.runQpdf(ctx, password, "--show-npages", "--", path)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if code < 0 {
		return nil, err
	}
	if code != 0 && code != 3 {
		return nil, invalidPDF(path, firstDetail(stderr))
	}
	n, parseErr := strconv.Atoi(strings.TrimSpace(stdout))
	if parseErr != nil || n < 1 {
		return nil, invalidPDF(path, "qpdf reported no page count")
	}
	return &InspectResult{PageCount: n, EncryptionState: state}, nil
}

// CheckPDF runs qpdf --check and returns its warnings in plain English.
// Exit 3 (succeeded with warnings) is not an error; exit 2 is ErrInvalidPDF.
func (r *Runner) CheckPDF(ctx context.Context, path string) ([]string, error) {
	_, stderr, code, err := r.runQpdf(ctx, "", "--check", "--", path)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if code < 0 {
		return nil, err
	}
	warnings := warningLines(stderr)
	switch code {
	case 0, 3:
		return warnings, nil
	default:
		return nil, invalidPDF(path, firstDetail(stderr))
	}
}

// MergePages assembles the selected pages, in order, into destPath. Inputs
// are never modified: password-protected slices are decrypted into scratch
// first, the assembly goes to a scratch file, passes qpdf --check plus a
// page-count assertion there, and only then is published via safefile.
func (r *Runner) MergePages(ctx context.Context, slices []PageSlice, destPath string) (*MergeResult, error) {
	if len(slices) == 0 {
		return nil, errors.New("no pages selected to merge")
	}
	var inputs []string
	totalPages := 0
	for i, s := range slices {
		if s.InputPath == "" {
			return nil, fmt.Errorf("page selection %d has no input file", i+1)
		}
		if len(s.Pages) == 0 {
			return nil, fmt.Errorf("no pages selected from '%s'", filepath.Base(s.InputPath))
		}
		for _, p := range s.Pages {
			if p < 1 {
				return nil, fmt.Errorf("page numbers must start at 1 (got %d for '%s')", p, filepath.Base(s.InputPath))
			}
		}
		inputs = append(inputs, s.InputPath)
		totalPages += len(s.Pages)
	}
	if err := safefile.ValidateOutputPath(destPath, inputs); err != nil {
		return nil, err
	}

	scratchDir, err := os.MkdirTemp("", "pdfwb-merge-*")
	if err != nil {
		return nil, fmt.Errorf("create scratch folder: %w", err)
	}
	defer os.RemoveAll(scratchDir)

	var warnings []string
	args := []string{"--empty", "--pages"}
	for idx, s := range slices {
		src := s.InputPath
		if s.Password != "" {
			unlocked := filepath.Join(scratchDir, fmt.Sprintf("unlocked-%d.pdf", idx))
			_, stderr, code, derr := r.runQpdf(ctx, s.Password, "--decrypt", "--", s.InputPath, unlocked)
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			if code < 0 {
				return nil, derr
			}
			switch code {
			case 0:
			case 3:
				warnings = append(warnings, warningLines(stderr)...)
			case 2:
				return nil, fmt.Errorf("%w for '%s'", ErrIncorrectPassword, filepath.Base(s.InputPath))
			default:
				return nil, fmt.Errorf("could not unlock '%s': %s", filepath.Base(s.InputPath), firstDetail(stderr))
			}
			src = unlocked
		}
		parts := make([]string, len(s.Pages))
		for i, p := range s.Pages {
			parts[i] = strconv.Itoa(p)
		}
		args = append(args, src, strings.Join(parts, ","))
	}
	merged := filepath.Join(scratchDir, "merged.pdf")
	args = append(args, "--", merged)

	_, stderr, code, err := r.runQpdf(ctx, "", args...)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if code < 0 {
		return nil, err
	}
	switch code {
	case 0:
	case 3:
		warnings = append(warnings, warningLines(stderr)...)
	default:
		return nil, fmt.Errorf("could not merge the selected pages: %s", firstDetail(stderr))
	}

	// Step D: structural check and exact page count before anything publishes.
	checkWarnings, err := r.CheckPDF(ctx, merged)
	if err != nil {
		return nil, fmt.Errorf("merged file failed its structural check: %w", err)
	}
	warnings = append(warnings, checkWarnings...)
	stdout, stderr, code, err := r.runQpdf(ctx, "", "--show-npages", "--", merged)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if code < 0 {
		return nil, err
	}
	if code != 0 && code != 3 {
		return nil, fmt.Errorf("merged file failed its structural check: %s", firstDetail(stderr))
	}
	if n, perr := strconv.Atoi(strings.TrimSpace(stdout)); perr != nil || n != totalPages {
		return nil, fmt.Errorf("merged file has %d pages, expected %d", n, totalPages)
	}

	if err := safefile.Publish(merged, destPath, inputs); err != nil {
		return nil, err
	}
	info, err := os.Stat(destPath)
	if err != nil {
		return nil, fmt.Errorf("merged file published but could not be measured: %w", err)
	}
	return &MergeResult{
		OutputPath: destPath,
		PageCount:  totalPages,
		SizeBytes:  info.Size(),
		Warnings:   warnings,
	}, nil
}

// runQpdf runs qpdf with an optional password file. It returns the exit code
// (or -1 when the process could not run or the context ended, with err set).
// The password file lives in its own scratch folder, mode 0600, removed
// before this function returns.
func (r *Runner) runQpdf(ctx context.Context, password string, args ...string) (stdout, stderr string, code int, err error) {
	if password == "" {
		stdout, stderr, err = r.runCmd(ctx, r.QpdfBin, args...)
		return stdout, stderr, exitCodeOf(err), err
	}
	dir, err := os.MkdirTemp("", "pdfwb-pw-*")
	if err != nil {
		return "", "", -1, fmt.Errorf("create password scratch folder: %w", err)
	}
	defer os.RemoveAll(dir)

	pwFile, err := os.CreateTemp(dir, "password-*.txt")
	if err != nil {
		return "", "", -1, fmt.Errorf("create password file: %w", err)
	}
	if _, err := pwFile.WriteString(password + "\n"); err != nil {
		pwFile.Close()
		return "", "", -1, fmt.Errorf("write password file: %w", err)
	}
	if err := pwFile.Close(); err != nil {
		return "", "", -1, fmt.Errorf("close password file: %w", err)
	}

	pwArgs := append([]string{"--password-file=" + pwFile.Name()}, args...)
	stdout, stderr, err = r.runCmd(ctx, r.QpdfBin, pwArgs...)
	return stdout, stderr, exitCodeOf(err), err
}

func exitCodeOf(err error) int {
	if err == nil {
		return 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

// invalidPDF builds the plain-English ErrInvalidPDF with qpdf's own words
// (trimmed) when available.
func invalidPDF(path, detail string) error {
	name := filepath.Base(path)
	if name == "" || name == "." {
		name = "The file"
	}
	if detail != "" {
		return fmt.Errorf("%w: '%s' does not appear to be a valid PDF (%s)", ErrInvalidPDF, name, detail)
	}
	return fmt.Errorf("%w: '%s' does not appear to be a valid PDF", ErrInvalidPDF, name)
}

// warningLines extracts qpdf WARNING lines, one warning per line.
func warningLines(text string) []string {
	var warnings []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "WARNING:") {
			warnings = append(warnings, strings.TrimSpace(strings.TrimPrefix(line, "WARNING:")))
		}
	}
	return warnings
}

// firstDetail returns the first non-empty line of qpdf output, trimmed and
// length-capped, for embedding in an error message.
func firstDetail(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			if len(line) > 160 {
				line = line[:160]
			}
			return line
		}
	}
	return ""
}
