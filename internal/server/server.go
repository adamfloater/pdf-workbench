// Package server is the loopback-only HTTP API between the browser UI and
// the engine, per contracts §3. Every /api/* route requires the per-session
// X-Workbench-Token header; the token reaches the page only through the
// injected meta tag on GET /.
package server

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"pdfworkbench/internal/dialog"
	"pdfworkbench/internal/engine"
	"pdfworkbench/internal/safefile"
)

//go:embed web
var webFS embed.FS

const contentSecurityPolicy = "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'"

// Server holds the session state: registered documents and saved outputs.
type Server struct {
	runner  *engine.Runner
	picker  dialog.Picker
	version string
	token   string

	mu       sync.Mutex
	docs     map[string]*document
	docSeq   int
	outputs  map[string]bool
	listener net.Listener
	httpSrv  *http.Server
	done     chan struct{}
}

type document struct {
	path      string
	password  string
	pageCount int
	state     engine.EncryptionState
}

func (d *document) requiresPassword() bool {
	return d.state == engine.EncryptionUserPassword && d.pageCount == 0
}

// New creates a Server with a fresh random session token.
func New(runner *engine.Runner, picker dialog.Picker, version string) *Server {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		panic(fmt.Sprintf("server: generate token: %v", err))
	}
	return &Server{
		runner:  runner,
		picker:  picker,
		version: version,
		token:   hex.EncodeToString(raw),
		docs:    make(map[string]*document),
		outputs: make(map[string]bool),
		done:    make(chan struct{}),
	}
}

// Token returns the session token clients must send as X-Workbench-Token.
func (s *Server) Token() string { return s.token }

// Handler returns the full HTTP handler (auth + CSP + routing).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("POST /api/pick-files", s.handlePickFiles)
	mux.HandleFunc("POST /api/documents", s.handleDocuments)
	mux.HandleFunc("POST /api/unlock", s.handleUnlock)
	mux.HandleFunc("GET /api/pdf", s.handlePDF)
	mux.HandleFunc("POST /api/pick-save", s.handlePickSave)
	mux.HandleFunc("POST /api/merge", s.handleMerge)
	mux.HandleFunc("POST /api/reveal", s.handleReveal)
	mux.HandleFunc("POST /api/quit", s.handleQuit)
	mux.HandleFunc("GET /", s.handleStatic)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if r.Header.Get("X-Workbench-Token") != s.token {
				writeError(w, http.StatusForbidden, "FORBIDDEN", "You're not authorised to use this session. Please reopen PDF Workbench.")
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

// Start listens on addr (e.g. "127.0.0.1:0") and serves in the background,
// returning the base URL. Shutdown stops it; /api/quit triggers Shutdown.
func (s *Server) Start(addr string) (string, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return "", fmt.Errorf("listen on %s: %w", addr, err)
	}
	s.mu.Lock()
	s.listener = ln
	s.httpSrv = &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	srv := s.httpSrv
	s.mu.Unlock()
	go func() {
		srv.Serve(ln)
		close(s.done)
	}()
	return "http://" + ln.Addr().String(), nil
}

// Done is closed when the HTTP server stops (via Shutdown or /api/quit).
func (s *Server) Done() <-chan struct{} { return s.done }

// Shutdown gracefully stops the HTTP server.
func (s *Server) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	srv := s.httpSrv
	s.mu.Unlock()
	if srv == nil {
		return nil
	}
	return srv.Shutdown(ctx)
}

// --- JSON helpers ---

type errorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, errorResponse{Error: msg, Code: code})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_REQUEST", "The request could not be understood. Please try again.")
		return false
	}
	return true
}

// --- handlers ---

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	status, err := s.runner.SelfCheck(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "ENGINE_UNAVAILABLE", "The PDF engines are unavailable. Please check the bin folder and try again.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version": s.version,
		"engines": map[string]string{
			"qpdfVersion": status.QpdfVersion,
			"gsVersion":   status.GsVersion,
		},
	})
}

type docJSON struct {
	ID               string `json:"id"`
	Filename         string `json:"filename"`
	SizeBytes        int64  `json:"sizeBytes"`
	PageCount        int    `json:"pageCount"`
	EncryptionState  string `json:"encryptionState"`
	RequiresPassword bool   `json:"requiresPassword"`
}

type rejectedJSON struct {
	Filename string `json:"filename"`
	Reason   string `json:"reason"`
}

func (s *Server) docView(id string, d *document) docJSON {
	var size int64
	if info, err := os.Stat(d.path); err == nil {
		size = info.Size()
	}
	return docJSON{
		ID: id, Filename: filepath.Base(d.path), SizeBytes: size,
		PageCount: d.pageCount, EncryptionState: string(d.state),
		RequiresPassword: d.requiresPassword(),
	}
}

// register inspects paths and adds the readable ones to the session.
func (s *Server) register(ctx context.Context, paths []string) (documents []docJSON, rejected []rejectedJSON) {
	documents = []docJSON{}
	rejected = []rejectedJSON{}
	for _, p := range paths {
		res, err := s.runner.InspectPDF(ctx, p, "")
		if err != nil {
			reason := err.Error()
			if errors.Is(err, engine.ErrInvalidPDF) {
				reason = fmt.Sprintf("Could not read '%s' — this file does not appear to be a valid PDF.", filepath.Base(p))
			}
			rejected = append(rejected, rejectedJSON{Filename: filepath.Base(p), Reason: reason})
			continue
		}
		s.mu.Lock()
		s.docSeq++
		id := fmt.Sprintf("doc_%d", s.docSeq)
		doc := &document{path: p, pageCount: res.PageCount, state: res.EncryptionState}
		s.docs[id] = doc
		s.mu.Unlock()
		documents = append(documents, s.docView(id, doc))
	}
	return documents, rejected
}

type registerResponse struct {
	Canceled  bool           `json:"canceled"`
	Documents []docJSON      `json:"documents"`
	Rejected  []rejectedJSON `json:"rejected"`
}

func (s *Server) handlePickFiles(w http.ResponseWriter, r *http.Request) {
	paths, err := s.picker.OpenPDFs("Select PDF files to add")
	if errors.Is(err, dialog.ErrCanceled) {
		writeJSON(w, http.StatusOK, registerResponse{Canceled: true, Documents: []docJSON{}, Rejected: []rejectedJSON{}})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "PICK_FAILED", err.Error())
		return
	}
	docs, rejected := s.register(r.Context(), paths)
	writeJSON(w, http.StatusOK, registerResponse{Canceled: false, Documents: docs, Rejected: rejected})
}

// handleDocuments is the headless test hook: register paths directly.
func (s *Server) handleDocuments(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	docs, rejected := s.register(r.Context(), req.Paths)
	writeJSON(w, http.StatusOK, registerResponse{Canceled: false, Documents: docs, Rejected: rejected})
}

func (s *Server) handleUnlock(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DocID    string `json:"docId"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	s.mu.Lock()
	doc, ok := s.docs[req.DocID]
	s.mu.Unlock()
	if !ok {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "That file is no longer in the list. Please add it again.")
		return
	}
	res, err := s.runner.InspectPDF(r.Context(), doc.path, req.Password)
	if errors.Is(err, engine.ErrIncorrectPassword) || (err == nil && res.PageCount == 0 && res.EncryptionState == engine.EncryptionUserPassword) {
		writeError(w, http.StatusUnprocessableEntity, "WRONG_PASSWORD",
			fmt.Sprintf("Incorrect password for '%s'. Please try again or remove this file.", filepath.Base(doc.path)))
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_PDF", err.Error())
		return
	}
	s.mu.Lock()
	doc.password = req.Password
	doc.pageCount = res.PageCount
	doc.state = res.EncryptionState
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, s.docView(req.DocID, doc))
}

func (s *Server) handlePDF(w http.ResponseWriter, r *http.Request) {
	docID := r.URL.Query().Get("docId")
	s.mu.Lock()
	doc, ok := s.docs[docID]
	s.mu.Unlock()
	if !ok {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "That file is no longer in the list. Please add it again.")
		return
	}
	servePath := doc.path
	if doc.password != "" {
		decrypted, cleanup, err := s.decryptToScratch(r.Context(), doc)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "UNLOCK_FAILED", "The unlocked file could not be prepared. Please try again.")
			return
		}
		defer cleanup()
		servePath = decrypted
	}
	f, err := os.Open(servePath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "READ_FAILED", "The file could not be read. Please try again.")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "READ_FAILED", "The file could not be read. Please try again.")
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	http.ServeContent(w, r, filepath.Base(doc.path), info.ModTime(), f)
}

// decryptToScratch makes a temporary unencrypted copy of a password-opened
// document using the same password-file discipline as the engine.
func (s *Server) decryptToScratch(ctx context.Context, doc *document) (string, func(), error) {
	dir, err := os.MkdirTemp("", "pdfwb-serve-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { os.RemoveAll(dir) }

	pwFile, err := os.CreateTemp(dir, "password-*.txt")
	if err != nil {
		cleanup()
		return "", nil, err
	}
	if _, err := pwFile.WriteString(doc.password + "\n"); err != nil {
		pwFile.Close()
		cleanup()
		return "", nil, err
	}
	if err := pwFile.Close(); err != nil {
		cleanup()
		return "", nil, err
	}
	dst := filepath.Join(dir, "unlocked.pdf")
	cmdCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, s.runner.QpdfBin,
		"--password-file="+pwFile.Name(), "--decrypt", "--", doc.path, dst)
	cmd.Stdin = nil
	var stderr boundedWriter
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() != 3 {
			cleanup()
			return "", nil, fmt.Errorf("decrypt failed (exit %d): %s", exitErr.ExitCode(), stderr.String())
		}
		if !errors.As(err, &exitErr) {
			cleanup()
			return "", nil, err
		}
	}
	os.Remove(pwFile.Name())
	return dst, cleanup, nil
}

type boundedWriter struct{ buf []byte }

func (b *boundedWriter) Write(p []byte) (int, error) {
	if len(b.buf) < 32<<10 {
		b.buf = append(b.buf, p...)
	}
	return len(p), nil
}
func (b *boundedWriter) String() string { return string(b.buf) }

func (s *Server) handlePickSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DefaultName string `json:"defaultName"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	defaultDir, _ := os.UserHomeDir()
	out, err := s.picker.SavePDF("Save PDF", defaultDir, req.DefaultName)
	if errors.Is(err, dialog.ErrCanceled) {
		writeJSON(w, http.StatusOK, map[string]any{"canceled": true, "outputPath": ""})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "SAVE_FAILED", err.Error())
		return
	}
	s.mu.Lock()
	var inputs []string
	for _, d := range s.docs {
		inputs = append(inputs, d.path)
	}
	s.mu.Unlock()
	if err := safefile.ValidateOutputPath(out, inputs); err != nil {
		code := "INVALID_PATH"
		if strings.Contains(err.Error(), "Cannot overwrite an original") {
			code = "SAME_AS_INPUT"
		}
		writeError(w, http.StatusBadRequest, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"canceled": false, "outputPath": out})
}

func (s *Server) handleMerge(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Slices []struct {
			DocID string `json:"docId"`
			Pages []int  `json:"pages"`
		} `json:"slices"`
		OutputPath string `json:"outputPath"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	s.mu.Lock()
	slices := make([]engine.PageSlice, 0, len(req.Slices))
	for _, sl := range req.Slices {
		doc, ok := s.docs[sl.DocID]
		if !ok {
			s.mu.Unlock()
			writeError(w, http.StatusNotFound, "NOT_FOUND", "A selected file is no longer in the list. Please add it again.")
			return
		}
		slices = append(slices, engine.PageSlice{InputPath: doc.path, Password: doc.password, Pages: sl.Pages})
	}
	s.mu.Unlock()

	res, err := s.runner.MergePages(r.Context(), slices, req.OutputPath)
	if errors.Is(err, engine.ErrIncorrectPassword) {
		writeError(w, http.StatusUnprocessableEntity, "WRONG_PASSWORD", err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "MERGE_FAILED", err.Error())
		return
	}
	s.mu.Lock()
	s.outputs[res.OutputPath] = true
	s.mu.Unlock()
	warnings := res.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"outputPath": res.OutputPath,
		"filename":   filepath.Base(res.OutputPath),
		"pageCount":  res.PageCount,
		"sizeBytes":  res.SizeBytes,
		"warnings":   warnings,
	})
}

func (s *Server) handleReveal(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	s.mu.Lock()
	produced := s.outputs[req.Path]
	s.mu.Unlock()
	if !produced {
		writeError(w, http.StatusForbidden, "NOT_PRODUCED", "That file was not saved by PDF Workbench in this session.")
		return
	}
	if err := s.picker.RevealInFolder(req.Path); err != nil {
		writeError(w, http.StatusInternalServerError, "REVEAL_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleQuit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.Shutdown(ctx)
	}()
}

// --- static & index ---

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	urlPath := strings.TrimPrefix(r.URL.Path, "/")
	if urlPath == "" {
		s.serveIndex(w, r)
		return
	}
	if strings.Contains(urlPath, "..") {
		http.NotFound(w, r)
		return
	}
	data, err := webFS.ReadFile("web/" + path.Clean(urlPath))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", staticContentType(urlPath))
	_, _ = w.Write(data)
}

func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request) {
	data, err := webFS.ReadFile("web/index.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL", "The page could not be loaded. Please reopen PDF Workbench.")
		return
	}
	page := strings.ReplaceAll(string(data), "{{TOKEN}}", s.token)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, page)
}

// staticContentType pins .mjs/.js to text/javascript: Windows registry MIME
// mappings for .mjs are unreliable and a wrong type breaks ES module imports.
func staticContentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".mjs", ".js":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".html":
		return "text/html; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".pdf":
		return "application/pdf"
	default:
		if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
			return ct
		}
		return "application/octet-stream"
	}
}
