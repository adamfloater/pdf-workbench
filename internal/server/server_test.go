package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pdfworkbench/internal/dialog"
	"pdfworkbench/internal/engine"
	"pdfworkbench/testdata/fixtures"
)

// mockPicker is a scripted dialog.Picker for handler tests.
type mockPicker struct {
	openPaths []string
	openErr   error
	savePath  string
	saveErr   error
	revealed  string
}

func (m *mockPicker) OpenPDFs(string) ([]string, error) { return m.openPaths, m.openErr }
func (m *mockPicker) SavePDF(_, _, _ string) (string, error) {
	return m.savePath, m.saveErr
}
func (m *mockPicker) RevealInFolder(p string) error { m.revealed = p; return nil }

type testEnv struct {
	ts     *httptest.Server
	token  string
	picker *mockPicker
}

func newTestEnv(t *testing.T, picker *mockPicker) *testEnv {
	t.Helper()
	runner, err := engine.Locate()
	if err != nil {
		t.Skipf("engines not available: %v", err)
	}
	s := New(runner, picker, "0.1.0")
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return &testEnv{ts: ts, token: s.Token(), picker: picker}
}

func (e *testEnv) do(t *testing.T, method, path string, body any, withToken bool) (int, []byte) {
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
	if withToken {
		req.Header.Set("X-Workbench-Token", e.token)
	}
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

func decodeMap(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
	return m
}

func docsReq(paths ...string) map[string]any {
	return map[string]any{"paths": paths}
}

func TestAuthRequired(t *testing.T) {
	env := newTestEnv(t, &mockPicker{})
	code, _ := env.do(t, "GET", "/api/health", nil, false)
	if code != http.StatusForbidden {
		t.Errorf("health without token = %d, want 403", code)
	}
	code, data := env.do(t, "GET", "/api/health", nil, true)
	if code != http.StatusOK {
		t.Fatalf("health with token = %d (%s), want 200", code, data)
	}
	m := decodeMap(t, data)
	engines, _ := m["engines"].(map[string]any)
	if m["version"] != "0.1.0" || engines["qpdfVersion"] == "" || engines["gsVersion"] == "" {
		t.Errorf("health = %v, want version + both engine versions", m)
	}
}

func TestIndexTokenAndCSP(t *testing.T) {
	env := newTestEnv(t, &mockPicker{})
	resp, err := http.Get(env.ts.URL + "/")
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), `name="workbench-token" content="`+env.token+`"`) {
		t.Errorf("index does not carry the session token meta tag:\n%s", body[:min(200, len(body))])
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("CSP = %q, want default-src 'self'", csp)
	}
}

func TestRegisterAndUnlock(t *testing.T) {
	env := newTestEnv(t, &mockPicker{})
	dir := t.TempDir()
	plain, err := fixtures.MultiPage(dir, "DOC_A", 3)
	if err != nil {
		t.Fatalf("fixture plain: %v", err)
	}
	locked, err := fixtures.UserPasswordLocked(dir, "DOC_B", 4)
	if err != nil {
		t.Fatalf("fixture locked: %v", err)
	}
	notPDF, err := fixtures.NotAPDF(dir)
	if err != nil {
		t.Fatalf("fixture not-a-pdf: %v", err)
	}

	code, data := env.do(t, "POST", "/api/documents", docsReq(plain.Path, locked.Path, notPDF), true)
	if code != http.StatusOK {
		t.Fatalf("documents = %d (%s)", code, data)
	}
	m := decodeMap(t, data)
	docs, _ := m["documents"].([]any)
	rejected, _ := m["rejected"].([]any)
	if len(docs) != 2 || len(rejected) != 1 {
		t.Fatalf("documents=%d rejected=%d, want 2/1 (%s)", len(docs), len(rejected), data)
	}
	first := docs[0].(map[string]any)
	if first["pageCount"].(float64) != 3 || first["encryptionState"] != "none" || first["requiresPassword"] != false {
		t.Errorf("plain doc = %v, want 3 pages, none, no password", first)
	}
	second := docs[1].(map[string]any)
	if second["pageCount"].(float64) != 0 || second["encryptionState"] != "user_password" || second["requiresPassword"] != true {
		t.Errorf("locked doc = %v, want 0 pages, user_password, requiresPassword", second)
	}
	if rej := rejected[0].(map[string]any); !strings.Contains(rej["reason"].(string), "does not appear to be a valid PDF") {
		t.Errorf("rejected reason = %v", rej)
	}
	lockedID := second["id"].(string)

	// Wrong password → 422, right password → 200 with page count.
	code, data = env.do(t, "POST", "/api/unlock", map[string]any{"docId": lockedID, "password": "nope"}, true)
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("unlock wrong = %d (%s), want 422", code, data)
	}
	if m := decodeMap(t, data); m["code"] != "WRONG_PASSWORD" {
		t.Errorf("unlock wrong body = %v, want WRONG_PASSWORD", m)
	}
	code, data = env.do(t, "POST", "/api/unlock", map[string]any{"docId": lockedID, "password": fixtures.UserPassword}, true)
	if code != http.StatusOK {
		t.Fatalf("unlock right = %d (%s), want 200", code, data)
	}
	if m := decodeMap(t, data); m["pageCount"].(float64) != 4 || m["requiresPassword"] != false {
		t.Errorf("unlock right = %v, want 4 pages, no longer requires password", m)
	}
}

func TestPDFStreamingUnlockedIsPlain(t *testing.T) {
	env := newTestEnv(t, &mockPicker{})
	dir := t.TempDir()
	locked, err := fixtures.UserPasswordLocked(dir, "DOC_B", 2)
	if err != nil {
		t.Fatalf("fixture locked: %v", err)
	}
	_, data := env.do(t, "POST", "/api/documents", docsReq(locked.Path), true)
	id := decodeMap(t, data)["documents"].([]any)[0].(map[string]any)["id"].(string)

	code, body := env.do(t, "GET", "/api/pdf?docId="+id, nil, true)
	if code != http.StatusOK || !bytes.HasPrefix(body, []byte("%PDF")) {
		t.Fatalf("pdf before unlock = %d, %d bytes", code, len(body))
	}

	if code, data := env.do(t, "POST", "/api/unlock", map[string]any{"docId": id, "password": fixtures.UserPassword}, true); code != http.StatusOK {
		t.Fatalf("unlock = %d (%s)", code, data)
	}
	code, body = env.do(t, "GET", "/api/pdf?docId="+id, nil, true)
	if code != http.StatusOK || !bytes.HasPrefix(body, []byte("%PDF")) {
		t.Fatalf("pdf after unlock = %d, %d bytes", code, len(body))
	}
	// The streamed bytes must be an unencrypted PDF now.
	tmp := filepath.Join(dir, "streamed.pdf")
	if err := os.WriteFile(tmp, body, 0o644); err != nil {
		t.Fatalf("write streamed: %v", err)
	}
	runner, err := engine.Locate()
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	res, err := runner.InspectPDF(context.Background(), tmp, "")
	if err != nil || res.EncryptionState != engine.EncryptionNone {
		t.Errorf("streamed unlocked pdf inspect = %+v, %v; want none", res, err)
	}
}

func TestPickSaveRejectsInputPath(t *testing.T) {
	dir := t.TempDir()
	plain, err := fixtures.MultiPage(dir, "DOC_A", 1)
	if err != nil {
		t.Fatalf("fixture plain: %v", err)
	}
	picker := &mockPicker{savePath: plain.Path}
	env := newTestEnv(t, picker)
	env.do(t, "POST", "/api/documents", docsReq(plain.Path), true)

	code, data := env.do(t, "POST", "/api/pick-save", map[string]any{"defaultName": "Merged Document.pdf"}, true)
	if code != http.StatusBadRequest {
		t.Fatalf("pick-save onto input = %d (%s), want 400", code, data)
	}
	if m := decodeMap(t, data); m["code"] != "SAME_AS_INPUT" {
		t.Errorf("pick-save body = %v, want SAME_AS_INPUT", m)
	}

	picker.savePath = filepath.Join(dir, "Merged Document.pdf")
	code, data = env.do(t, "POST", "/api/pick-save", map[string]any{"defaultName": "Merged Document.pdf"}, true)
	if code != http.StatusOK {
		t.Fatalf("pick-save ok = %d (%s), want 200", code, data)
	}
	if m := decodeMap(t, data); m["outputPath"] != picker.savePath {
		t.Errorf("pick-save outputPath = %v, want %s", m["outputPath"], picker.savePath)
	}
}

func TestMergeAndRevealGate(t *testing.T) {
	picker := &mockPicker{}
	env := newTestEnv(t, picker)
	dir := t.TempDir()
	a, err := fixtures.MultiPage(dir, "DOC_A", 3)
	if err != nil {
		t.Fatalf("fixture a: %v", err)
	}
	b, err := fixtures.MultiPage(dir, "DOC_B", 2)
	if err != nil {
		t.Fatalf("fixture b: %v", err)
	}
	_, data := env.do(t, "POST", "/api/documents", docsReq(a.Path, b.Path), true)
	docs := decodeMap(t, data)["documents"].([]any)
	idA := docs[0].(map[string]any)["id"].(string)
	idB := docs[1].(map[string]any)["id"].(string)

	dest := filepath.Join(dir, "Merged Document.pdf")
	body := map[string]any{
		"slices": []any{
			map[string]any{"docId": idA, "pages": []int{1, 3}},
			map[string]any{"docId": idB, "pages": []int{2}},
		},
		"outputPath": dest,
	}
	code, data := env.do(t, "POST", "/api/merge", body, true)
	if code != http.StatusOK {
		t.Fatalf("merge = %d (%s), want 200", code, data)
	}
	m := decodeMap(t, data)
	if m["pageCount"].(float64) != 3 || m["filename"] != "Merged Document.pdf" {
		t.Errorf("merge result = %v, want 3 pages", m)
	}
	if _, err := os.Stat(dest); err != nil {
		t.Errorf("merged file missing: %v", err)
	}

	code, _ = env.do(t, "POST", "/api/reveal", map[string]any{"path": dest}, true)
	if code != http.StatusOK || picker.revealed != dest {
		t.Errorf("reveal produced = %d revealed=%q, want 200/%s", code, picker.revealed, dest)
	}
	code, _ = env.do(t, "POST", "/api/reveal", map[string]any{"path": a.Path}, true)
	if code != http.StatusForbidden {
		t.Errorf("reveal arbitrary = %d, want 403", code)
	}
}

func TestPickFilesCancelAndRegister(t *testing.T) {
	picker := &mockPicker{openErr: dialog.ErrCanceled}
	env := newTestEnv(t, picker)
	code, data := env.do(t, "POST", "/api/pick-files", map[string]any{}, true)
	if code != http.StatusOK {
		t.Fatalf("pick cancel = %d (%s)", code, data)
	}
	if m := decodeMap(t, data); m["canceled"] != true {
		t.Errorf("pick cancel body = %v, want canceled:true", m)
	}

	dir := t.TempDir()
	plain, err := fixtures.MultiPage(dir, "DOC_A", 1)
	if err != nil {
		t.Fatalf("fixture plain: %v", err)
	}
	picker.openErr = nil
	picker.openPaths = []string{plain.Path}
	code, data = env.do(t, "POST", "/api/pick-files", map[string]any{}, true)
	if code != http.StatusOK {
		t.Fatalf("pick ok = %d (%s)", code, data)
	}
	if m := decodeMap(t, data); len(m["documents"].([]any)) != 1 {
		t.Errorf("pick ok documents = %v, want 1", m["documents"])
	}
}

func TestMjsMimeType(t *testing.T) {
	env := newTestEnv(t, &mockPicker{})
	for _, p := range []string{"/vendor/pdfjs/pdf.min.mjs", "/vendor/pdfjs/pdf.worker.min.mjs", "/vendor/pdfjs/LICENSE"} {
		resp, err := http.Get(env.ts.URL + p)
		if err != nil {
			t.Fatalf("GET %s: %v", p, err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", p, resp.StatusCode)
			continue
		}
		if strings.HasSuffix(p, ".mjs") {
			if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/javascript") {
				t.Errorf("GET %s Content-Type = %q, want text/javascript", p, ct)
			}
		}
		if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
			t.Errorf("GET %s missing CSP header", p)
		}
	}
}
