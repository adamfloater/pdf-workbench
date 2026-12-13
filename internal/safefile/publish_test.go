package safefile

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// contractOverwriteMessage is copied from
// specs/001-merge-and-organise/contracts/api-and-engines.md §3, endpoint 5. It is
// spelled out here rather than shared with the implementation so the test fails
// if the wording ever drifts from the contract.
const contractOverwriteMessage = "Cannot overwrite an original input PDF. Please choose a new file name."

// withCaseFolding lets tests exercise Windows case-insensitive volume behaviour
// on any operating system.
func withCaseFolding(t *testing.T, on bool) {
	t.Helper()
	previous := foldCase
	foldCase = on
	t.Cleanup(func() { foldCase = previous })
}

func writeFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
	return path
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return string(data)
}

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("listing %s: %v", dir, err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Errorf("left behind temporary file %q in %s", entry.Name(), dir)
		}
	}
}

func TestSameFile(t *testing.T) {
	dir := t.TempDir()
	input := writeFile(t, filepath.Join(dir, "input.pdf"), "%PDF-1.7 input")
	other := writeFile(t, filepath.Join(dir, "other.pdf"), "%PDF-1.7 other")
	uncleaned := dir + string(os.PathSeparator) + "." + string(os.PathSeparator) + "input.pdf"

	tests := []struct {
		name string
		a    string
		b    string
		want bool
	}{
		{"identical path", input, input, true},
		{"uncleaned but identical path", input, uncleaned, true},
		{"different files in the same folder", input, other, false},
		{"missing path is not the existing input", filepath.Join(dir, "nope.pdf"), input, false},
		{"two missing paths with different names", filepath.Join(dir, "a.pdf"), filepath.Join(dir, "b.pdf"), false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := SameFile(test.a, test.b)
			if err != nil {
				t.Fatalf("SameFile(%q, %q): %v", test.a, test.b, err)
			}
			if got != test.want {
				t.Fatalf("SameFile(%q, %q) = %v, want %v", test.a, test.b, got, test.want)
			}
		})
	}
}

func TestSameFileResolvesSymlinks(t *testing.T) {
	dir := t.TempDir()
	input := writeFile(t, filepath.Join(dir, "input.pdf"), "%PDF-1.7 input")
	link := filepath.Join(dir, "link.pdf")
	if err := os.Symlink(input, link); err != nil {
		t.Skipf("symlinks unavailable on this machine: %v", err)
	}

	same, err := SameFile(link, input)
	if err != nil {
		t.Fatalf("SameFile(%q, %q): %v", link, input, err)
	}
	if !same {
		t.Fatalf("SameFile(%q, %q) = false, want true", link, input)
	}
}

func TestSameFileCaseVariants(t *testing.T) {
	dir := t.TempDir()
	lower := filepath.Join(dir, "report.pdf")
	upper := filepath.Join(dir, "REPORT.PDF")

	t.Run("case-insensitive volume", func(t *testing.T) {
		withCaseFolding(t, true)
		same, err := SameFile(lower, upper)
		if err != nil {
			t.Fatalf("SameFile: %v", err)
		}
		if !same {
			t.Fatalf("expected %q and %q to compare equal when case folding is on", lower, upper)
		}
	})

	t.Run("case-sensitive volume", func(t *testing.T) {
		withCaseFolding(t, false)
		same, err := SameFile(lower, upper)
		if err != nil {
			t.Fatalf("SameFile: %v", err)
		}
		if same {
			t.Fatalf("expected %q and %q to compare different when case folding is off", lower, upper)
		}
	})
}

func TestValidateOutputPathRejectsIdenticalPath(t *testing.T) {
	dir := t.TempDir()
	input := writeFile(t, filepath.Join(dir, "Contract.pdf"), "%PDF-1.7")

	err := ValidateOutputPath(input, []string{input})
	if err == nil {
		t.Fatal("expected identical output path to be rejected")
	}
	if err.Error() != contractOverwriteMessage {
		t.Fatalf("error = %q, want %q", err, contractOverwriteMessage)
	}
}

func TestValidateOutputPathRejectsSymlinkToInput(t *testing.T) {
	dir := t.TempDir()
	input := writeFile(t, filepath.Join(dir, "Contract.pdf"), "%PDF-1.7")
	link := filepath.Join(dir, "Renamed.pdf")
	if err := os.Symlink(input, link); err != nil {
		t.Skipf("symlinks unavailable on this machine: %v", err)
	}

	if err := ValidateOutputPath(link, []string{input}); err == nil {
		t.Fatalf("expected symlink %q writing to input %q to be rejected", link, input)
	} else if err.Error() != contractOverwriteMessage {
		t.Fatalf("error = %q, want %q", err, contractOverwriteMessage)
	}
}

func TestValidateOutputPathRejectsCaseVariantOnCaseInsensitiveVolume(t *testing.T) {
	withCaseFolding(t, true)

	dir := t.TempDir()
	input := writeFile(t, filepath.Join(dir, "Contract.pdf"), "%PDF-1.7")
	variant := filepath.Join(dir, "CONTRACT.PDF")

	err := ValidateOutputPath(variant, []string{input})
	if err == nil {
		t.Fatalf("expected case-variant destination %q to be rejected", variant)
	}
	if err.Error() != contractOverwriteMessage {
		t.Fatalf("error = %q, want %q", err, contractOverwriteMessage)
	}
}

func TestValidateOutputPathRejectsExistingDirectory(t *testing.T) {
	dir := t.TempDir()
	outputDir := filepath.Join(dir, "Exports")
	if err := os.Mkdir(outputDir, 0o755); err != nil {
		t.Fatalf("creating %s: %v", outputDir, err)
	}

	err := ValidateOutputPath(outputDir, nil)
	if err == nil {
		t.Fatal("expected an existing directory to be rejected")
	}
	if !strings.Contains(err.Error(), "folder, not a file") {
		t.Fatalf("error = %q, want a plain-English folder message", err)
	}
}

func TestValidateOutputPathRejectsEmptyPath(t *testing.T) {
	for _, path := range []string{"", "   "} {
		if err := ValidateOutputPath(path, nil); err == nil {
			t.Fatalf("expected empty output path %q to be rejected", path)
		}
	}
}

func TestValidateOutputPathMatchesAnyInput(t *testing.T) {
	dir := t.TempDir()
	first := writeFile(t, filepath.Join(dir, "first.pdf"), "%PDF-1.7 first")
	second := writeFile(t, filepath.Join(dir, "second.pdf"), "%PDF-1.7 second")

	if err := ValidateOutputPath(second, []string{first, second}); err == nil {
		t.Fatal("expected the second input to be rejected as a destination")
	}
	if err := ValidateOutputPath(second, []string{"", first}); err != nil {
		t.Fatalf("expected an unrelated destination to be allowed, got %v", err)
	}
}

func TestValidateOutputPathAllowsNewFile(t *testing.T) {
	dir := t.TempDir()
	input := writeFile(t, filepath.Join(dir, "Contract.pdf"), "%PDF-1.7")
	output := filepath.Join(dir, "Contract (merged).pdf")

	if err := ValidateOutputPath(output, []string{input}); err != nil {
		t.Fatalf("expected a new file name to be allowed, got %v", err)
	}
}

func TestNextAvailablePath(t *testing.T) {
	dir := t.TempDir()

	t.Run("free candidate is unchanged", func(t *testing.T) {
		candidate := filepath.Join(dir, "report.pdf")
		if got := NextAvailablePath(candidate); got != candidate {
			t.Fatalf("NextAvailablePath(%q) = %q, want it unchanged", candidate, got)
		}
	})

	t.Run("existing candidate gains a numbered suffix", func(t *testing.T) {
		sub := filepath.Join(dir, "numbered")
		if err := os.Mkdir(sub, 0o755); err != nil {
			t.Fatalf("creating %s: %v", sub, err)
		}
		candidate := writeFile(t, filepath.Join(sub, "report.pdf"), "%PDF-1.7")

		want := filepath.Join(sub, "report (1).pdf")
		if got := NextAvailablePath(candidate); got != want {
			t.Fatalf("NextAvailablePath(%q) = %q, want %q", candidate, got, want)
		}
	})

	t.Run("second collision increments the number", func(t *testing.T) {
		sub := filepath.Join(dir, "numbered-twice")
		if err := os.Mkdir(sub, 0o755); err != nil {
			t.Fatalf("creating %s: %v", sub, err)
		}
		candidate := writeFile(t, filepath.Join(sub, "report.pdf"), "%PDF-1.7")
		writeFile(t, filepath.Join(sub, "report (1).pdf"), "%PDF-1.7")

		want := filepath.Join(sub, "report (2).pdf")
		if got := NextAvailablePath(candidate); got != want {
			t.Fatalf("NextAvailablePath(%q) = %q, want %q", candidate, got, want)
		}
	})
}

func TestPublishWritesDestination(t *testing.T) {
	scratchDir := t.TempDir()
	destDir := t.TempDir()
	scratch := writeFile(t, filepath.Join(scratchDir, "merged.pdf"), "%PDF-1.7 merged")
	dest := filepath.Join(destDir, "Merged Document.pdf")

	if err := Publish(scratch, dest, nil); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if got := mustRead(t, dest); got != "%PDF-1.7 merged" {
		t.Fatalf("destination content = %q", got)
	}

	// Windows reports 0666/0444 rather than POSIX bits, so the exact mode is
	// only asserted where it is meaningful.
	if runtime.GOOS != "windows" {
		info, err := os.Stat(dest)
		if err != nil {
			t.Fatalf("stat destination: %v", err)
		}
		if perm := info.Mode().Perm(); perm != 0o644 {
			t.Fatalf("destination permissions = %o, want 644", perm)
		}
	}
	assertNoTempFiles(t, destDir)
}

func TestPublishMissingScratchLeavesDestinationUntouched(t *testing.T) {
	scratchDir := t.TempDir()
	destDir := t.TempDir()
	missing := filepath.Join(scratchDir, "gone.pdf")
	dest := writeFile(t, filepath.Join(destDir, "Merged Document.pdf"), "%PDF-1.7 existing")

	if err := Publish(missing, dest, nil); err == nil {
		t.Fatal("expected Publish to fail when the scratch file is missing")
	}
	if got := mustRead(t, dest); got != "%PDF-1.7 existing" {
		t.Fatalf("destination was modified: %q", got)
	}
	assertNoTempFiles(t, destDir)
}

func TestPublishRejectsInputDestination(t *testing.T) {
	dir := t.TempDir()
	input := writeFile(t, filepath.Join(dir, "Contract.pdf"), "%PDF-1.7 original")
	scratch := writeFile(t, filepath.Join(dir, "scratch-merged.pdf"), "%PDF-1.7 merged")

	err := Publish(scratch, input, []string{input})
	if err == nil {
		t.Fatal("expected Publish to reject writing over an input PDF")
	}
	if err.Error() != contractOverwriteMessage {
		t.Fatalf("error = %q, want %q", err, contractOverwriteMessage)
	}
	if got := mustRead(t, input); got != "%PDF-1.7 original" {
		t.Fatalf("input was modified: %q", got)
	}
	assertNoTempFiles(t, dir)
}

func TestPublishRejectsDirectoryDestination(t *testing.T) {
	dir := t.TempDir()
	scratch := writeFile(t, filepath.Join(dir, "merged.pdf"), "%PDF-1.7 merged")
	outputDir := filepath.Join(dir, "Exports")
	if err := os.Mkdir(outputDir, 0o755); err != nil {
		t.Fatalf("creating %s: %v", outputDir, err)
	}

	if err := Publish(scratch, outputDir, nil); err == nil {
		t.Fatal("expected Publish to reject a directory destination")
	}
	if entries, err := os.ReadDir(outputDir); err != nil || len(entries) != 0 {
		t.Fatalf("directory destination was modified: %v, %v", entries, err)
	}
}

func TestPublishReplacesExistingDestination(t *testing.T) {
	scratchDir := t.TempDir()
	destDir := t.TempDir()
	scratch := writeFile(t, filepath.Join(scratchDir, "merged.pdf"), "%PDF-1.7 fresh")
	dest := writeFile(t, filepath.Join(destDir, "Merged Document.pdf"), "%PDF-1.7 stale")

	// The OS Save dialogue already asked the user to confirm overwriting.
	if err := Publish(scratch, dest, nil); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if got := mustRead(t, dest); got != "%PDF-1.7 fresh" {
		t.Fatalf("destination content = %q, want the newly published bytes", got)
	}
	assertNoTempFiles(t, destDir)
}

func TestPublishFallsBackWhenRenameFails(t *testing.T) {
	previous := renameFile
	renameFile = func(_, _ string) error { return errors.New("rename refused") }
	t.Cleanup(func() { renameFile = previous })

	scratchDir := t.TempDir()
	destDir := t.TempDir()
	scratch := writeFile(t, filepath.Join(scratchDir, "merged.pdf"), "%PDF-1.7 fresh")
	dest := writeFile(t, filepath.Join(destDir, "Merged Document.pdf"), "%PDF-1.7 stale")

	if err := Publish(scratch, dest, nil); err != nil {
		t.Fatalf("Publish via fallback copy: %v", err)
	}
	if got := mustRead(t, dest); got != "%PDF-1.7 fresh" {
		t.Fatalf("destination content = %q, want the newly published bytes", got)
	}
	if got := mustRead(t, scratch); got != "%PDF-1.7 fresh" {
		t.Fatalf("scratch copy was consumed: %q", got)
	}
	assertNoTempFiles(t, destDir)
}
