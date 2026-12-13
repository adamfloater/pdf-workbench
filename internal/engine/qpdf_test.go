package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"pdfworkbench/testdata/fixtures"
)

// These tests exercise the real qpdf binary against the synthetic fixtures,
// per the T007 cases in tasks.md. They skip cleanly when qpdf is absent.

func testRunner(t *testing.T) *Runner {
	t.Helper()
	r, err := Locate()
	if err != nil {
		t.Skipf("engines not available, skipping qpdf tests: %v", err)
	}
	return r
}

func sha256Of(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// markerOrder returns the fixture page markers in the order they appear in
// the QDF-expanded output, proving exact page order after a merge.
func markerOrder(t *testing.T, pdfPath string) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	qpdf, err := fixtures.QpdfPath()
	if err != nil {
		t.Fatalf("locate qpdf: %v", err)
	}
	cmd := exec.CommandContext(ctx, qpdf, "--qdf", "--", pdfPath, "-")
	cmd.Stdin = nil
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("qdf %s: %v", pdfPath, err)
	}
	found := regexp.MustCompile(`DOC_[A-Z]+_PAGE_\d+`).FindAllString(string(out), -1)
	var order []string
	for _, m := range found {
		if len(order) == 0 || order[len(order)-1] != m {
			order = append(order, m)
		}
	}
	return order
}

func assertOrder(t *testing.T, pdfPath string, want []string) {
	t.Helper()
	got := markerOrder(t, pdfPath)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("page order in %s:\n got  %v\n want %v", filepath.Base(pdfPath), got, want)
	}
}

func pwScratchDirs(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatalf("list temp dir: %v", err)
	}
	var dirs []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "pdfwb-pw-") {
			dirs = append(dirs, e.Name())
		}
	}
	return dirs
}

func mustMultiPage(t *testing.T, dir, prefix string, pages int) fixtures.Doc {
	t.Helper()
	doc, err := fixtures.MultiPage(dir, prefix, pages)
	if err != nil {
		t.Fatalf("fixture %s: %v", prefix, err)
	}
	return doc
}

func TestInspectPlain(t *testing.T) {
	r := testRunner(t)
	doc := mustMultiPage(t, t.TempDir(), "DOC_A", 3)
	res, err := r.InspectPDF(context.Background(), doc.Path, "")
	if err != nil {
		t.Fatalf("InspectPDF: %v", err)
	}
	if res.EncryptionState != EncryptionNone || res.PageCount != 3 {
		t.Errorf("got %+v, want {3 none}", res)
	}
}

func TestInspectOwnerRestricted(t *testing.T) {
	r := testRunner(t)
	doc, err := fixtures.OwnerRestricted(t.TempDir(), "DOC_A", 2)
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	res, err := r.InspectPDF(context.Background(), doc.Path, "")
	if err != nil {
		t.Fatalf("InspectPDF: %v", err)
	}
	if res.EncryptionState != EncryptionOwnerRestricted || res.PageCount != 2 {
		t.Errorf("got %+v, want {2 owner_restricted}", res)
	}
}

func TestInspectUserLockedNoPassword(t *testing.T) {
	r := testRunner(t)
	doc, err := fixtures.UserPasswordLocked(t.TempDir(), "DOC_A", 4)
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	start := time.Now()
	res, err := r.InspectPDF(context.Background(), doc.Path, "")
	if err != nil {
		t.Fatalf("InspectPDF: %v", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("locked inspect took %v, want under 2s", d)
	}
	if res.PageCount != 0 || res.EncryptionState != EncryptionUserPassword {
		t.Errorf("got %+v, want {0 user_password} with nil error", res)
	}
}

func TestInspectWrongPassword(t *testing.T) {
	r := testRunner(t)
	doc, err := fixtures.UserPasswordLocked(t.TempDir(), "DOC_A", 2)
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	_, err = r.InspectPDF(context.Background(), doc.Path, "not-the-password")
	if !errors.Is(err, ErrIncorrectPassword) {
		t.Errorf("got %v, want ErrIncorrectPassword", err)
	}
}

func TestInspectRightPasswordCleansUp(t *testing.T) {
	r := testRunner(t)
	doc, err := fixtures.UserPasswordLocked(t.TempDir(), "DOC_A", 4)
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	before := pwScratchDirs(t)
	res, err := r.InspectPDF(context.Background(), doc.Path, fixtures.UserPassword)
	if err != nil {
		t.Fatalf("InspectPDF: %v", err)
	}
	if res.EncryptionState != EncryptionUserPassword || res.PageCount != 4 {
		t.Errorf("got %+v, want {4 user_password}", res)
	}
	after := pwScratchDirs(t)
	if len(after) != len(before) {
		t.Errorf("password scratch dirs leaked: before %v, after %v", before, after)
	}
}

func TestInspectInvalidPDFs(t *testing.T) {
	r := testRunner(t)
	dir := t.TempDir()
	// Note: a truncated PDF is deliberately NOT an ErrInvalidPDF case here.
	// qpdf recovers damaged files (--show-npages exit 3), which contract §2
	// Step B accepts, so InspectPDF reports the recovered page count. The
	// non-PDF file is the reliable invalid case (qpdf exit 2 throughout).
	notPDF, err := fixtures.NotAPDF(dir)
	if err != nil {
		t.Fatalf("fixture not-a-pdf: %v", err)
	}
	if _, err := r.InspectPDF(context.Background(), notPDF, ""); !errors.Is(err, ErrInvalidPDF) {
		t.Errorf("not-a-pdf: got %v, want ErrInvalidPDF", err)
	}
}

func TestCheckPDF(t *testing.T) {
	r := testRunner(t)
	dir := t.TempDir()
	doc := mustMultiPage(t, dir, "DOC_A", 2)
	warnings, err := r.CheckPDF(context.Background(), doc.Path)
	if err != nil {
		t.Fatalf("CheckPDF valid: %v", err)
	}
	if len(warnings) != 0 {
		t.Errorf("valid PDF warnings = %v, want none", warnings)
	}
	notPDF, err := fixtures.NotAPDF(dir)
	if err != nil {
		t.Fatalf("fixture not-a-pdf: %v", err)
	}
	if _, err := r.CheckPDF(context.Background(), notPDF); !errors.Is(err, ErrInvalidPDF) {
		t.Errorf("not-a-pdf CheckPDF: got %v, want ErrInvalidPDF", err)
	}
}

func mergeAndCheck(t *testing.T, r *Runner, slices []PageSlice, dest string, wantTotal int) *MergeResult {
	t.Helper()
	res, err := r.MergePages(context.Background(), slices, dest)
	if err != nil {
		t.Fatalf("MergePages: %v", err)
	}
	if res.OutputPath != dest || res.PageCount != wantTotal {
		t.Errorf("result %+v, want output %s with %d pages", res, dest, wantTotal)
	}
	if res.SizeBytes <= 0 {
		t.Errorf("result size = %d, want > 0", res.SizeBytes)
	}
	return res
}

func TestMergeMultiDoc(t *testing.T) {
	r := testRunner(t)
	dir := t.TempDir()
	a := mustMultiPage(t, dir, "DOC_A", 3)
	b := mustMultiPage(t, dir, "DOC_B", 2)
	dest := filepath.Join(dir, "merged.pdf")
	mergeAndCheck(t, r, []PageSlice{
		{InputPath: a.Path, Pages: []int{1, 2}},
		{InputPath: b.Path, Pages: []int{1, 2}},
	}, dest, 4)
	assertOrder(t, dest, []string{"DOC_A_PAGE_1", "DOC_A_PAGE_2", "DOC_B_PAGE_1", "DOC_B_PAGE_2"})
}

func TestMergeOutOfOrder(t *testing.T) {
	r := testRunner(t)
	dir := t.TempDir()
	a := mustMultiPage(t, dir, "DOC_A", 3)
	dest := filepath.Join(dir, "merged.pdf")
	mergeAndCheck(t, r, []PageSlice{
		{InputPath: a.Path, Pages: []int{3, 1}},
	}, dest, 2)
	assertOrder(t, dest, []string{"DOC_A_PAGE_3", "DOC_A_PAGE_1"})
}

func TestMergeInsertMiddle(t *testing.T) {
	r := testRunner(t)
	dir := t.TempDir()
	a := mustMultiPage(t, dir, "DOC_A", 3)
	b := mustMultiPage(t, dir, "DOC_B", 2)
	dest := filepath.Join(dir, "merged.pdf")
	mergeAndCheck(t, r, []PageSlice{
		{InputPath: a.Path, Pages: []int{1}},
		{InputPath: b.Path, Pages: []int{1, 2}},
		{InputPath: a.Path, Pages: []int{2, 3}},
	}, dest, 5)
	assertOrder(t, dest, []string{
		"DOC_A_PAGE_1", "DOC_B_PAGE_1", "DOC_B_PAGE_2", "DOC_A_PAGE_2", "DOC_A_PAGE_3",
	})
}

func TestMergeUnlockedPasswordProtected(t *testing.T) {
	r := testRunner(t)
	dir := t.TempDir()
	locked, err := fixtures.UserPasswordLocked(dir, "DOC_B", 2)
	if err != nil {
		t.Fatalf("fixture locked: %v", err)
	}
	plain := mustMultiPage(t, dir, "DOC_A", 1)
	dest := filepath.Join(dir, "merged.pdf")
	mergeAndCheck(t, r, []PageSlice{
		{InputPath: locked.Path, Password: fixtures.UserPassword, Pages: []int{1, 2}},
		{InputPath: plain.Path, Pages: []int{1}},
	}, dest, 3)
	assertOrder(t, dest, []string{"DOC_B_PAGE_1", "DOC_B_PAGE_2", "DOC_A_PAGE_1"})
}

func TestMergeWrongPassword(t *testing.T) {
	r := testRunner(t)
	dir := t.TempDir()
	locked, err := fixtures.UserPasswordLocked(dir, "DOC_B", 1)
	if err != nil {
		t.Fatalf("fixture locked: %v", err)
	}
	_, err = r.MergePages(context.Background(), []PageSlice{
		{InputPath: locked.Path, Password: "wrong", Pages: []int{1}},
	}, filepath.Join(dir, "merged.pdf"))
	if !errors.Is(err, ErrIncorrectPassword) {
		t.Errorf("got %v, want ErrIncorrectPassword", err)
	}
}

func TestMergeRejectsDestEqualsInput(t *testing.T) {
	r := testRunner(t)
	dir := t.TempDir()
	a := mustMultiPage(t, dir, "DOC_A", 2)
	before := sha256Of(t, a.Path)
	_, err := r.MergePages(context.Background(), []PageSlice{
		{InputPath: a.Path, Pages: []int{1}},
	}, a.Path)
	if err == nil {
		t.Fatal("merge onto its own input succeeded, want rejection")
	}
	if after := sha256Of(t, a.Path); after != before {
		t.Errorf("input changed despite rejection:\nbefore %s\nafter  %s", before, after)
	}
}

func TestMergeLeavesInputsUntouched(t *testing.T) {
	r := testRunner(t)
	dir := t.TempDir()
	a := mustMultiPage(t, dir, "DOC_A", 3)
	locked, err := fixtures.UserPasswordLocked(dir, "DOC_B", 2)
	if err != nil {
		t.Fatalf("fixture locked: %v", err)
	}
	hashes := map[string]string{
		a.Path:      sha256Of(t, a.Path),
		locked.Path: sha256Of(t, locked.Path),
	}
	dest := filepath.Join(dir, "merged.pdf")
	mergeAndCheck(t, r, []PageSlice{
		{InputPath: a.Path, Pages: []int{2, 1}},
		{InputPath: locked.Path, Password: fixtures.UserPassword, Pages: []int{1}},
	}, dest, 3)
	for path, before := range hashes {
		if after := sha256Of(t, path); after != before {
			t.Errorf("input %s changed:\nbefore %s\nafter  %s", filepath.Base(path), before, after)
		}
	}
}
