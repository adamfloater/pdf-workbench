// Package integration holds Pleakley's adversarial end-to-end suite (T013):
// live loopback HTTP server, real qpdf, real fixtures.
package integration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"pdfworkbench/internal/dialog"
	"pdfworkbench/internal/engine"
	"pdfworkbench/internal/server"
	"pdfworkbench/testdata/fixtures"
)

type stubPicker struct {
	openPaths []string
	openErr   error
}

func (s *stubPicker) OpenPDFs(string) ([]string, error)      { return s.openPaths, s.openErr }
func (s *stubPicker) SavePDF(_, _, _ string) (string, error) { return "", dialog.ErrCanceled }
func (s *stubPicker) RevealInFolder(string) error            { return nil }

type testEnv struct {
	ts     *httptest.Server
	token  string
	runner *engine.Runner
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	runner, err := engine.Locate()
	if err != nil {
		t.Skipf("engines not available, skipping: %v", err)
	}
	if _, err := fixtures.QpdfPath(); err != nil {
		t.Skipf("qpdf not available for fixtures, skipping: %v", err)
	}
	s := server.New(runner, &stubPicker{}, "0.1.0")
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return &testEnv{ts: ts, token: s.Token(), runner: runner}
}

func (e *testEnv) do(t *testing.T, method, path string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, e.ts.URL+path, reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("X-Workbench-Token", e.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

type regDoc struct {
	ID               string `json:"id"`
	Filename         string `json:"filename"`
	PageCount        int    `json:"pageCount"`
	EncryptionState  string `json:"encryptionState"`
	RequiresPassword bool   `json:"requiresPassword"`
}

// register uploads paths through the headless /api/documents hook.
func (e *testEnv) register(t *testing.T, paths ...string) []regDoc {
	t.Helper()
	code, data := e.do(t, "POST", "/api/documents", map[string]any{"paths": paths})
	if code != http.StatusOK {
		t.Fatalf("register = %d (%s)", code, data)
	}
	var resp struct {
		Documents []regDoc `json:"documents"`
		Rejected  []any    `json:"rejected"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		t.Fatalf("decode register: %v", err)
	}
	if len(resp.Rejected) != 0 {
		t.Fatalf("unexpected rejections: %s", data)
	}
	return resp.Documents
}

func (e *testEnv) merge(t *testing.T, slices []map[string]any, out string) map[string]any {
	t.Helper()
	code, data := e.do(t, "POST", "/api/merge", map[string]any{"slices": slices, "outputPath": out})
	if code != http.StatusOK {
		t.Fatalf("merge = %d (%s)", code, data)
	}
	var res map[string]any
	if err := json.Unmarshal(data, &res); err != nil {
		t.Fatalf("decode merge: %v", err)
	}
	return res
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

func snapshot(t *testing.T, paths ...string) map[string]string {
	t.Helper()
	m := make(map[string]string, len(paths))
	for _, p := range paths {
		m[p] = sha256Of(t, p)
	}
	return m
}

func assertUnchanged(t *testing.T, before map[string]string) {
	t.Helper()
	for path, want := range before {
		if got := sha256Of(t, path); got != want {
			t.Errorf("input %s changed: before %s after %s", filepath.Base(path), want, got)
		}
	}
}

func mustMultiPage(t *testing.T, dir, prefix string, pages int) fixtures.Doc {
	t.Helper()
	doc, err := fixtures.MultiPage(dir, prefix, pages)
	if err != nil {
		t.Fatalf("fixture %s: %v", prefix, err)
	}
	return doc
}

var markerPattern = regexp.MustCompile(`DOC_[A-Z]+_PAGE_\d+`)

// markerOrder lists page markers in document order, from qpdf's QDF view.
func markerOrder(t *testing.T, pdfPath string) []string {
	t.Helper()
	qpdf, err := fixtures.QpdfPath()
	if err != nil {
		t.Fatalf("locate qpdf: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, qpdf, "--qdf", "--", pdfPath, "-")
	cmd.Stdin = nil
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("qdf %s: %v", pdfPath, err)
	}
	found := markerPattern.FindAllString(string(out), -1)
	var order []string
	for _, m := range found {
		if len(order) == 0 || order[len(order)-1] != m {
			order = append(order, m)
		}
	}
	return order
}

// 1) Original immutability.

func TestImmutabilityPageSubsetMerge(t *testing.T) {
	env := newTestEnv(t)
	dir := t.TempDir()
	a := mustMultiPage(t, dir, "DOC_A", 3)
	b := mustMultiPage(t, dir, "DOC_B", 2)
	before := snapshot(t, a.Path, b.Path)

	docs := env.register(t, a.Path, b.Path)
	out := filepath.Join(dir, "subset.pdf")
	res := env.merge(t, []map[string]any{
		{"docId": docs[0].ID, "pages": []int{1, 3}},
		{"docId": docs[1].ID, "pages": []int{2}},
	}, out)

	if res["pageCount"].(float64) != 3 {
		t.Errorf("pageCount = %v, want 3", res["pageCount"])
	}
	assertUnchanged(t, before)
}

func TestImmutabilityInsertMiddleMerge(t *testing.T) {
	env := newTestEnv(t)
	dir := t.TempDir()
	a := mustMultiPage(t, dir, "DOC_A", 3)
	b := mustMultiPage(t, dir, "DOC_B", 2)
	before := snapshot(t, a.Path, b.Path)

	docs := env.register(t, a.Path, b.Path)
	out := filepath.Join(dir, "insert.pdf")
	res := env.merge(t, []map[string]any{
		{"docId": docs[0].ID, "pages": []int{1}},
		{"docId": docs[1].ID, "pages": []int{1, 2}},
		{"docId": docs[0].ID, "pages": []int{2, 3}},
	}, out)

	if res["pageCount"].(float64) != 5 {
		t.Errorf("pageCount = %v, want 5", res["pageCount"])
	}
	assertUnchanged(t, before)
}

func TestImmutabilityReadOnlyInput(t *testing.T) {
	env := newTestEnv(t)
	dir := t.TempDir()
	a := mustMultiPage(t, dir, "DOC_A", 2)
	if err := os.Chmod(a.Path, 0o444); err != nil {
		t.Fatalf("chmod read-only: %v", err)
	}
	t.Cleanup(func() { os.Chmod(a.Path, 0o644) })
	before := snapshot(t, a.Path)

	docs := env.register(t, a.Path)
	out := filepath.Join(dir, "readonly.pdf")
	env.merge(t, []map[string]any{{"docId": docs[0].ID, "pages": []int{1, 2}}}, out)

	assertUnchanged(t, before)
}

func TestImmutabilityWrongPasswordAttempt(t *testing.T) {
	env := newTestEnv(t)
	dir := t.TempDir()
	locked, err := fixtures.UserPasswordLocked(dir, "DOC_A", 3)
	if err != nil {
		t.Fatalf("fixture locked: %v", err)
	}
	before := snapshot(t, locked.Path)
	docs := env.register(t, locked.Path)

	code, _ := env.do(t, "POST", "/api/unlock", map[string]any{"docId": docs[0].ID, "password": "definitely-wrong"})
	if code != http.StatusUnprocessableEntity {
		t.Errorf("wrong password unlock = %d, want 422", code)
	}
	assertUnchanged(t, before)
}

func TestImmutabilityCorruptRegistration(t *testing.T) {
	env := newTestEnv(t)
	dir := t.TempDir()
	bad, err := fixtures.NotAPDF(dir)
	if err != nil {
		t.Fatalf("fixture not-a-pdf: %v", err)
	}
	before := snapshot(t, bad)

	code, data := env.do(t, "POST", "/api/documents", map[string]any{"paths": []string{bad}})
	if code != http.StatusOK {
		t.Fatalf("corrupt registration = %d (%s)", code, data)
	}
	var resp struct {
		Documents []any `json:"documents"`
		Rejected  []any `json:"rejected"`
	}
	json.Unmarshal(data, &resp)
	if len(resp.Documents) != 0 || len(resp.Rejected) != 1 {
		t.Errorf("corrupt registration documents=%d rejected=%d, want 0/1", len(resp.Documents), len(resp.Rejected))
	}
	assertUnchanged(t, before)
}

func TestImmutabilityCancelledContextMerge(t *testing.T) {
	env := newTestEnv(t)
	dir := t.TempDir()
	a := mustMultiPage(t, dir, "DOC_A", 2)
	before := snapshot(t, a.Path)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already cancelled: the merge must fail without touching inputs
	out := filepath.Join(dir, "cancelled.pdf")
	if _, err := env.runner.MergePages(ctx, []engine.PageSlice{{InputPath: a.Path, Pages: []int{1}}}, out); err == nil {
		t.Fatal("merge with a cancelled context succeeded, want an error")
	}
	if _, err := os.Stat(out); err == nil {
		t.Errorf("cancelled merge left an output file behind")
	}
	assertUnchanged(t, before)
}

// 2) Page order proof through the full API.

func TestOrderProofSubsetSlices(t *testing.T) {
	env := newTestEnv(t)
	dir := t.TempDir()
	a := mustMultiPage(t, dir, "DOC_A", 3)
	b := mustMultiPage(t, dir, "DOC_B", 2)
	docs := env.register(t, a.Path, b.Path)

	out := filepath.Join(dir, "ordered.pdf")
	// DocA page 2 is deleted: keep 1 and 3, with DocB page 2 inserted between.
	res := env.merge(t, []map[string]any{
		{"docId": docs[0].ID, "pages": []int{1}},
		{"docId": docs[1].ID, "pages": []int{2}},
		{"docId": docs[0].ID, "pages": []int{3}},
	}, out)
	if res["pageCount"].(float64) != 3 {
		t.Fatalf("pageCount = %v, want 3", res["pageCount"])
	}

	got := markerOrder(t, out)
	want := []string{"DOC_A_PAGE_1", "DOC_B_PAGE_2", "DOC_A_PAGE_3"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("page order:\n got  %v\n want %v", got, want)
	}
}

// 3) Hostile filenames.

func TestHostileFilenames(t *testing.T) {
	env := newTestEnv(t)
	dir := t.TempDir()
	names := []string{
		"Report with spaces.pdf",
		"Owner's Statement.pdf",
		"Issue #12.pdf",
		"Tax & Revenue.pdf",
		"Letter (1).pdf",
		"Café — Résumé.pdf",
	}
	var paths []string
	for i := range names {
		doc, err := fixtures.MultiPage(dir, "DOC_H", 2)
		if err != nil {
			t.Fatalf("fixture hostile %d: %v", i, err)
		}
		dst := filepath.Join(dir, names[i])
		if err := os.Rename(doc.Path, dst); err != nil {
			t.Fatalf("rename hostile %d: %v", i, err)
		}
		paths = append(paths, dst)
	}
	before := snapshot(t, paths...)

	docs := env.register(t, paths...)
	if len(docs) != len(names) {
		t.Fatalf("registered %d docs, want %d", len(docs), len(names))
	}
	for _, d := range docs {
		found := false
		for _, want := range names {
			if d.Filename == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("registered filename %q does not match any hostile name", d.Filename)
		}
	}

	slices := make([]map[string]any, 0, len(docs))
	for _, d := range docs {
		slices = append(slices, map[string]any{"docId": d.ID, "pages": []int{1, 2}})
	}
	out := filepath.Join(dir, "Merged Output (1).pdf")
	res := env.merge(t, slices, out)
	if res["pageCount"].(float64) != float64(len(names)*2) {
		t.Errorf("pageCount = %v, want %d", res["pageCount"], len(names)*2)
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("merged output missing: %v", err)
	}
	assertUnchanged(t, before)
}

// 4) Password handling never hangs and never leaks scratch files.

func passwordScratchLeftovers(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatalf("read temp dir: %v", err)
	}
	var found []string
	for _, e := range entries {
		name := e.Name()
		// Any password-carrying scratch artefact left by any code path.
		if strings.HasPrefix(name, "pdfwb-pw-") || strings.HasPrefix(name, "password-") {
			found = append(found, name)
		}
	}
	return found
}

func TestPasswordRegisteredFields(t *testing.T) {
	env := newTestEnv(t)
	dir := t.TempDir()
	locked, err := fixtures.UserPasswordLocked(dir, "DOC_A", 3)
	if err != nil {
		t.Fatalf("fixture locked: %v", err)
	}
	docs := env.register(t, locked.Path)
	if !docs[0].RequiresPassword || docs[0].EncryptionState != "user_password" || docs[0].PageCount != 0 {
		t.Errorf("registered locked doc = %+v, want requiresPassword true, user_password, 0 pages", docs[0])
	}
}

func TestPasswordInspectionUnderTwoSeconds(t *testing.T) {
	env := newTestEnv(t)
	dir := t.TempDir()
	locked, err := fixtures.UserPasswordLocked(dir, "DOC_A", 3)
	if err != nil {
		t.Fatalf("fixture locked: %v", err)
	}
	start := time.Now()
	res, err := env.runner.InspectPDF(context.Background(), locked.Path, "")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("InspectPDF locked: %v", err)
	}
	if elapsed > 2*time.Second {
		t.Errorf("locked inspection took %v, want under 2s", elapsed)
	}
	if res.EncryptionState != engine.EncryptionUserPassword || res.PageCount != 0 {
		t.Errorf("locked inspect = %+v, want user_password with 0 pages", res)
	}
}

func TestPasswordWrongRejectedRightUnlocks(t *testing.T) {
	env := newTestEnv(t)
	dir := t.TempDir()
	locked, err := fixtures.UserPasswordLocked(dir, "DOC_A", 4)
	if err != nil {
		t.Fatalf("fixture locked: %v", err)
	}
	before := snapshot(t, locked.Path)
	docs := env.register(t, locked.Path)
	id := docs[0].ID

	code, _ := env.do(t, "POST", "/api/unlock", map[string]any{"docId": id, "password": "wrong-password"})
	if code != http.StatusUnprocessableEntity {
		t.Errorf("wrong password = %d, want 422", code)
	}
	code, data := env.do(t, "POST", "/api/unlock", map[string]any{"docId": id, "password": fixtures.UserPassword})
	if code != http.StatusOK {
		t.Fatalf("right password = %d (%s), want 200", code, data)
	}
	var doc regDoc
	json.Unmarshal(data, &doc)
	if doc.PageCount != 4 {
		t.Errorf("unlocked pageCount = %d, want 4", doc.PageCount)
	}
	assertUnchanged(t, before)
}

func TestPasswordNoScratchDirsLeft(t *testing.T) {
	env := newTestEnv(t)
	dir := t.TempDir()
	locked, err := fixtures.UserPasswordLocked(dir, "DOC_A", 3)
	if err != nil {
		t.Fatalf("fixture locked: %v", err)
	}
	docs := env.register(t, locked.Path)
	id := docs[0].ID

	if code, _ := env.do(t, "POST", "/api/unlock", map[string]any{"docId": id, "password": "nope"}); code != http.StatusUnprocessableEntity {
		t.Fatalf("wrong password = %d, want 422", code)
	}
	if code, _ := env.do(t, "POST", "/api/unlock", map[string]any{"docId": id, "password": fixtures.UserPassword}); code != http.StatusOK {
		t.Fatalf("right password failed")
	}
	if code, _ := env.do(t, "GET", "/api/pdf?docId="+id, nil); code != http.StatusOK {
		t.Fatalf("streaming unlocked pdf failed")
	}
	if left := passwordScratchLeftovers(t); len(left) != 0 {
		t.Errorf("password scratch dirs left behind: %v", left)
	}
}

// 5) Offline assets and MIME types.

func TestVendorMjsServedAsJavascript(t *testing.T) {
	env := newTestEnv(t)
	resp, err := http.Get(env.ts.URL + "/vendor/pdfjs/pdf.min.mjs")
	if err != nil {
		t.Fatalf("GET vendor mjs: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || len(body) == 0 {
		t.Fatalf("vendor mjs = %d, %d bytes", resp.StatusCode, len(body))
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/javascript") {
		t.Errorf("vendor mjs Content-Type = %q, want text/javascript", ct)
	}
}

func TestCSPBlocksExternalOrigins(t *testing.T) {
	env := newTestEnv(t)
	for _, path := range []string{"/", "/vendor/pdfjs/pdf.min.mjs", "/app.js"} {
		resp, err := http.Get(env.ts.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		csp := resp.Header.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'self'", "script-src 'self'", "connect-src 'self'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s CSP missing %q: %q", path, want, csp)
			}
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s = %d, want 200", path, resp.StatusCode)
		}
	}
}

var _ = errors.Is // reserved for future assertions
