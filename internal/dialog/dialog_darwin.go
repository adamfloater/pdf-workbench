//go:build darwin

package dialog

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// OpenPDFs shows the macOS choose-file panel restricted to PDFs, allowing
// several selections. It returns ErrCanceled when the user dismisses the panel.
func (nativePicker) OpenPDFs(title string) ([]string, error) {
	ctx, cancel := contextFor(context.Background())
	defer cancel()

	// osascript returns the chosen files separated by a newline; each file is
	// an alias POSIX path, which is what Go needs. The script is kept in one
	// piece so every platform branch stays readable.
	script := fmt.Sprintf(`set chosen to choose file with multiple selections allowed of type {"com.adobe.pdf"} with prompt %s
if chosen is {} then return ""
set output to ""
repeat with f in chosen
	if output is not "" then set output to output & "\n"
	set output to output & (POSIX path of f)
end repeat
return output`, osascriptStringLiteral(title))

	cmd := exec.CommandContext(ctx, "osascript", "-e", script)
	cmd.Stdin = nil
	var stderr strings.Builder
	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		// osascript exits non-zero when the user cancels; that is a dismissal,
		// not a broken system, so it maps to ErrCanceled.
		return nil, ErrCanceled
	}

	files := nonEmptyLines(string(out))
	if len(files) == 0 {
		return nil, ErrCanceled
	}
	return files, nil
}

// SavePDF shows the macOS choose-file-name panel for a PDF. It returns
// ErrCanceled when the user cancels.
func (nativePicker) SavePDF(title string, defaultDir string, defaultName string) (string, error) {
	ctx, cancel := contextFor(context.Background())
	defer cancel()

	name := strings.TrimSpace(defaultName)
	if name == "" {
		name = "Merged Document.pdf"
	}
	if !hasPDFExtension(name) {
		name = ensurePDFExtension(name)
	}
	dir := defaultSaveDir(defaultDir)

	script := fmt.Sprintf(`set chosen to choose file name with prompt %s default name %s
if chosen is "" then return ""
return (POSIX path of chosen)`, osascriptStringLiteral(title), osascriptStringLiteral(name))

	cmd := exec.CommandContext(ctx, "osascript", "-e", script)
	cmd.Stdin = nil
	cmd.Dir = dir
	var stderr strings.Builder
	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		return "", ErrCanceled
	}

	chosen := strings.TrimSpace(string(out))
	if chosen == "" {
		return "", ErrCanceled
	}
	// The panel returns a file name, not a full path; resolve it against the
	// folder the user was looking at so the save lands where they expect.
	if !filepath.IsAbs(chosen) {
		chosen = filepath.Join(dir, chosen)
	}
	if !hasPDFExtension(chosen) {
		chosen = ensurePDFExtension(chosen)
	}
	return chosen, nil
}

// RevealInFolder opens Finder with filePath selected using open -R. A missing
// file is reported rather than ignored, because the user asked to see it.
func (nativePicker) RevealInFolder(filePath string) error {
	if strings.TrimSpace(filePath) == "" {
		return errors.New("There is no file to show in Finder.")
	}
	if _, err := os.Stat(filePath); err != nil {
		return fmt.Errorf("Could not show '%s' in Finder because the file is missing. (%v)", filepath.Base(filePath), err)
	}

	ctx, cancel := contextFor(context.Background())
	defer cancel()

	cmd := exec.CommandContext(ctx, "open", "-R", filePath)
	cmd.Stdin = nil
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Could not open Finder for '%s'. (%v)", filepath.Base(filePath), err)
	}
	return nil
}

// osascriptStringLiteral escapes a string for safe embedding inside an Apple
// Cocoa string literal, which otherwise breaks on quotes and backslashes and
// could let a crafted title inject commands into osascript.
func osascriptStringLiteral(value string) string {
	var builder strings.Builder
	builder.WriteByte('"')
	for _, r := range value {
		switch r {
		case '\\':
			builder.WriteString(`\\`)
		case '"':
			builder.WriteString(`\"`)
		case '\n':
			builder.WriteString(`\n`)
		case '\r':
			builder.WriteString(`\r`)
		case '\t':
			builder.WriteString(`\t`)
		default:
			builder.WriteRune(r)
		}
	}
	builder.WriteByte('"')
	return builder.String()
}

// nonEmptyLines splits on newlines and drops whitespace-only entries, so a
// trailing newline from osascript does not become an empty file name.
func nonEmptyLines(text string) []string {
	lines := strings.Split(text, "\n")
	files := make([]string, 0, len(lines))
	for _, line := range lines {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			files = append(files, trimmed)
		}
	}
	return files
}

// configureCmd is a no-op on macOS: there is no console window to suppress.
func configureCmd(cmd *exec.Cmd) {
}
