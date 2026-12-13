package fixtures

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// requireQpdf skips the calling test with a clear message when qpdf is not
// installed, so the pure-Go fixture tests still run on a bare machine.
func requireQpdf(t *testing.T) string {
	t.Helper()
	bin, err := QpdfPath()
	if err != nil {
		t.Skipf("skipping qpdf-dependent test: %v", err)
	}
	return bin
}

// runQpdfTest runs qpdf and returns stdout plus the process exit code.
func runQpdfTest(t *testing.T, args ...string) (string, int) {
	t.Helper()
	bin := requireQpdf(t)
	cmd := exec.Command(bin, args...)
	cmd.Stdin = nil
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return stdout.String(), 0
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return stdout.String(), exitErr.ExitCode()
	}
	t.Fatalf("qpdf %v could not run: %v", args, err)
	return "", -1
}

// passwordFile writes a 0600 password file in dir, matching the contract's
// password-file format (password followed by a newline).
func passwordFile(t *testing.T, dir, password string) string {
	t.Helper()
	path := filepath.Join(dir, "password.txt")
	if err := os.WriteFile(path, []byte(password+"\n"), 0o600); err != nil {
		t.Fatalf("write password file: %v", err)
	}
	return path
}

func TestMarker(t *testing.T) {
	if got, want := Marker("DOC_A", 3), "DOC_A_PAGE_3"; got != want {
		t.Errorf("Marker(DOC_A, 3) = %q, want %q", got, want)
	}
}

func TestMultiPage(t *testing.T) {
	dir := t.TempDir()
	doc, err := MultiPage(dir, "DOC_A", 3)
	if err != nil {
		t.Fatalf("MultiPage: %v", err)
	}
	if want := filepath.Join(dir, "DOC_A.pdf"); doc.Path != want {
		t.Errorf("Path = %q, want %q", doc.Path, want)
	}
	if doc.Prefix != "DOC_A" || doc.Pages != 3 {
		t.Errorf("Doc = %+v, want prefix DOC_A and 3 pages", doc)
	}

	data, err := os.ReadFile(doc.Path)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if !bytes.HasPrefix(data, []byte("%PDF-1.4")) {
		t.Fatalf("fixture does not start with a PDF header: %q", data[:8])
	}
	for page := 1; page <= doc.Pages; page++ {
		marker := Marker(doc.Prefix, page)
		if got := bytes.Count(data, []byte(marker)); got != 1 {
			t.Errorf("marker %q appears %d times, want exactly 1", marker, got)
		}
	}
}

func TestWriteMultiPagePDFIsDeterministic(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.pdf")
	second := filepath.Join(dir, "second.pdf")
	if err := WriteMultiPagePDF(first, "DOC_A", 4); err != nil {
		t.Fatalf("write first: %v", err)
	}
	if err := WriteMultiPagePDF(second, "DOC_A", 4); err != nil {
		t.Fatalf("write second: %v", err)
	}
	a, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("two generations of the same fixture differ; fixtures must be deterministic")
	}
}

func TestWriteMultiPagePDFRejectsBadInput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.pdf")
	cases := map[string]struct {
		prefix string
		pages  int
	}{
		"no pages":       {"DOC_A", 0},
		"negative pages": {"DOC_A", -1},
		"empty prefix":   {"", 1},
		"non-ASCII":      {"DOC_É", 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if err := WriteMultiPagePDF(path, tc.prefix, tc.pages); err == nil {
				t.Fatalf("WriteMultiPagePDF(%q, %d) succeeded, want error", tc.prefix, tc.pages)
			}
			if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
				t.Errorf("rejected fixture was still written to disk")
			}
		})
	}
}

func TestQpdfCheckValidFixtures(t *testing.T) {
	for _, pages := range []int{1, 3, 12} {
		t.Run("pages_"+strconv.Itoa(pages), func(t *testing.T) {
			doc, err := MultiPage(t.TempDir(), "DOC_A", pages)
			if err != nil {
				t.Fatalf("MultiPage: %v", err)
			}

			if _, code := runQpdfTest(t, "--check", "--", doc.Path); code != 0 {
				t.Fatalf("qpdf --check exit %d, want 0", code)
			}
			stdout, code := runQpdfTest(t, "--show-npages", "--", doc.Path)
			if code != 0 {
				t.Fatalf("qpdf --show-npages exit %d, want 0", code)
			}
			if got := strings.TrimSpace(stdout); got != strconv.Itoa(pages) {
				t.Fatalf("page count = %q, want %d", got, pages)
			}
		})
	}
}

func TestMarkersAppearInPageOrderAfterQDF(t *testing.T) {
	dir := t.TempDir()
	doc, err := MultiPage(dir, "DOC_B", 4)
	if err != nil {
		t.Fatalf("MultiPage: %v", err)
	}
	qdf := filepath.Join(dir, "doc_b.qdf")
	if _, code := runQpdfTest(t, "--qdf", "--", doc.Path, qdf); code != 0 {
		t.Fatalf("qpdf --qdf exit %d, want 0", code)
	}
	data, err := os.ReadFile(qdf)
	if err != nil {
		t.Fatalf("read QDF output: %v", err)
	}
	last := -1
	for page := 1; page <= doc.Pages; page++ {
		marker := Marker(doc.Prefix, page)
		idx := bytes.Index(data, []byte(marker))
		if idx < 0 {
			t.Fatalf("marker %q missing from QDF output", marker)
		}
		if idx <= last {
			t.Fatalf("marker %q appears out of page order in QDF output", marker)
		}
		last = idx
	}
}

// TestMarkersAreTextExtractable proves the markers survive real text
// extraction, not just a byte scan of the content stream. Ghostscript is
// optional, so the test skips when it is not installed.
func TestMarkersAreTextExtractable(t *testing.T) {
	gs, err := exec.LookPath("gs")
	if err != nil {
		t.Skipf("skipping text-extraction test: gs not found: %v", err)
	}
	doc, err := MultiPage(t.TempDir(), "DOC_C", 3)
	if err != nil {
		t.Fatalf("MultiPage: %v", err)
	}

	cmd := exec.Command(gs,
		"-q", "-dNOPAUSE", "-dBATCH", "-dSAFER",
		"-sDEVICE=txtwrite", "-sOutputFile=-", doc.Path,
	)
	cmd.Stdin = nil
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		t.Fatalf("gs txtwrite failed: %v", err)
	}

	text := stdout.String()
	last := -1
	for page := 1; page <= doc.Pages; page++ {
		marker := Marker(doc.Prefix, page)
		idx := strings.Index(text, marker)
		if idx < 0 {
			t.Fatalf("marker %q was not extracted from the PDF; extracted text:\n%s", marker, text)
		}
		if idx <= last {
			t.Fatalf("extracted markers are out of page order at %q", marker)
		}
		last = idx
	}
}

func TestOwnerRestricted(t *testing.T) {
	requireQpdf(t)
	dir := t.TempDir()
	doc, err := OwnerRestricted(dir, "DOC_A", 2)
	if err != nil {
		t.Fatalf("OwnerRestricted: %v", err)
	}

	if _, code := runQpdfTest(t, "--requires-password", "--", doc.Path); code != 3 {
		t.Fatalf("--requires-password without password exit %d, want 3 (owner-restricted)", code)
	}

	stdout, code := runQpdfTest(t, "--show-npages", "--", doc.Path)
	if code != 0 && code != 3 {
		t.Fatalf("--show-npages exit %d, want 0 or 3", code)
	}
	if got := strings.TrimSpace(stdout); got != "2" {
		t.Fatalf("page count = %q, want 2", got)
	}

	pw := passwordFile(t, dir, OwnerPassword)
	stdout, code = runQpdfTest(t, "--password-file="+pw, "--requires-password", "--", doc.Path)
	if code != 3 {
		t.Fatalf("--requires-password with owner password exit %d, want 3", code)
	}
}

func TestUserPasswordLocked(t *testing.T) {
	requireQpdf(t)
	dir := t.TempDir()
	doc, err := UserPasswordLocked(dir, "DOC_A", 2)
	if err != nil {
		t.Fatalf("UserPasswordLocked: %v", err)
	}

	if _, code := runQpdfTest(t, "--requires-password", "--", doc.Path); code != 0 {
		t.Fatalf("--requires-password without password exit %d, want 0 (password required)", code)
	}

	wrong := passwordFile(t, dir, "not-the-password")
	if _, code := runQpdfTest(t, "--password-file="+wrong, "--requires-password", "--", doc.Path); code != 0 {
		t.Fatalf("--requires-password with wrong password exit %d, want 0", code)
	}

	right := passwordFile(t, dir, UserPassword)
	stdout, code := runQpdfTest(t, "--password-file="+right, "--show-npages", "--", doc.Path)
	if code != 0 && code != 3 {
		t.Fatalf("--show-npages with correct password exit %d, want 0 or 3", code)
	}
	if got := strings.TrimSpace(stdout); got != "2" {
		t.Fatalf("page count = %q, want 2", got)
	}
}

func TestTruncatedIsRejected(t *testing.T) {
	path, err := Truncated(t.TempDir())
	if err != nil {
		t.Fatalf("Truncated: %v", err)
	}
	requireQpdf(t)

	// This is the gate InspectPDF uses, so it must fail with exit 2.
	if _, code := runQpdfTest(t, "--requires-password", "--", path); code != 2 {
		t.Errorf("qpdf --requires-password on truncated PDF exit %d, want 2", code)
	}
	if _, code := runQpdfTest(t, "--check", "--", path); code == 0 {
		t.Errorf("qpdf --check reported a truncated PDF as clean")
	}
}

func TestNotAPDFIsRejected(t *testing.T) {
	path, err := NotAPDF(t.TempDir())
	if err != nil {
		t.Fatalf("NotAPDF: %v", err)
	}
	requireQpdf(t)

	if _, code := runQpdfTest(t, "--check", "--", path); code != 2 {
		t.Errorf("qpdf --check on non-PDF exit %d, want 2", code)
	}
	if _, code := runQpdfTest(t, "--show-npages", "--", path); code != 2 {
		t.Errorf("qpdf --show-npages on non-PDF exit %d, want 2", code)
	}
}
