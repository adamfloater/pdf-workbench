// Package fixtures builds deterministic synthetic PDFs for the PDF Workbench
// test suite.
//
// Every generated page carries a visible marker string, for example
// DOC_A_PAGE_1, DOC_A_PAGE_2, so tests can prove the exact page order of a
// merge, delete or insert rather than only counting pages.
//
// The pure-Go generators need nothing but the standard library and are
// byte-for-byte deterministic: no timestamps, no random file IDs. The
// encrypted and corrupt fixtures are derived with the locally installed qpdf
// binary (see QpdfPath); tests that use them should skip when qpdf is absent.
//
// Callers should always generate into a t.TempDir() so fixtures never leak
// into the repository or into a developer's working tree.
package fixtures

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// Passwords baked into the encrypted fixtures. Tests unlock with these values.
const (
	// OwnerPassword protects every encrypted fixture.
	OwnerPassword = "owner123"
	// UserPassword is the user (open) password on the UserPasswordLocked fixture.
	UserPassword = "secret42"
)

// qpdfTimeout bounds every qpdf invocation made by this package so a broken
// install can never hang the test suite.
const qpdfTimeout = 60 * time.Second

// Doc describes a generated multi-page PDF.
type Doc struct {
	// Path is the absolute or caller-relative path of the PDF on disk.
	Path string
	// Prefix is the marker prefix carried by every page, e.g. "DOC_A".
	Prefix string
	// Pages is the number of pages in the document.
	Pages int
}

// Marker returns the marker string embedded on the given 1-based page.
func Marker(prefix string, page int) string {
	return prefix + "_PAGE_" + strconv.Itoa(page)
}

// MultiPage writes a valid PDF containing pages pages into dir as
// <prefix>.pdf and returns a description of it.
func MultiPage(dir, prefix string, pages int) (Doc, error) {
	path := filepath.Join(dir, prefix+".pdf")
	if err := WriteMultiPagePDF(path, prefix, pages); err != nil {
		return Doc{}, err
	}
	return Doc{Path: path, Prefix: prefix, Pages: pages}, nil
}

// WriteMultiPagePDF writes a valid, unencrypted PDF with the given number of
// pages to path. Each page shows Marker(prefix, n) in large Helvetica type.
func WriteMultiPagePDF(path, prefix string, pages int) error {
	data, err := buildPDF(prefix, pages)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("fixtures: create %s: %w", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("fixtures: write %s: %w", path, err)
	}
	return nil
}

// OwnerRestricted writes a PDF whose user password is empty but whose owner
// password is OwnerPassword, with printing and modification disabled.
//
// qpdf --requires-password reports exit code 3 for this file, which the engine
// surfaces as EncryptionOwnerRestricted.
func OwnerRestricted(dir, prefix string, pages int) (Doc, error) {
	base, err := MultiPage(dir, prefix, pages)
	if err != nil {
		return Doc{}, err
	}
	out := filepath.Join(dir, prefix+"_owner_restricted.pdf")
	args := []string{
		"--encrypt", "", OwnerPassword, "256",
		"--print=none", "--modify=none",
		"--", base.Path, out,
	}
	if err := runQpdf(args...); err != nil {
		return Doc{}, err
	}
	return Doc{Path: out, Prefix: prefix, Pages: pages}, nil
}

// UserPasswordLocked writes a PDF that cannot be opened without UserPassword.
//
// qpdf --requires-password reports exit code 0 when no password (or the wrong
// password) is supplied, which the engine surfaces as EncryptionUserPassword.
func UserPasswordLocked(dir, prefix string, pages int) (Doc, error) {
	base, err := MultiPage(dir, prefix, pages)
	if err != nil {
		return Doc{}, err
	}
	out := filepath.Join(dir, prefix+"_user_locked.pdf")
	args := []string{
		"--encrypt", UserPassword, OwnerPassword, "256",
		"--", base.Path, out,
	}
	if err := runQpdf(args...); err != nil {
		return Doc{}, err
	}
	return Doc{Path: out, Prefix: prefix, Pages: pages}, nil
}

// Truncated writes a PDF cut in half, so its trailer and later pages are
// missing.
//
// qpdf --requires-password rejects it with exit code 2, which is the gate the
// engine uses to report ErrInvalidPDF. Note that qpdf --check may still repair
// a partially damaged file and exit 3 ("operation succeeded with warnings"),
// so a test must not treat exit 3 from --check as proof the file was readable.
func Truncated(dir string) (string, error) {
	data, err := buildPDF("DOC_TRUNC", 3)
	if err != nil {
		return "", err
	}
	cut := len(data) / 2
	if cut <= 0 {
		return "", errors.New("fixtures: generated PDF too small to truncate")
	}
	path := filepath.Join(dir, "truncated.pdf")
	if err := os.WriteFile(path, data[:cut], 0o644); err != nil {
		return "", fmt.Errorf("fixtures: write %s: %w", path, err)
	}
	return path, nil
}

// NotAPDF writes a plain-text file that merely claims to be a PDF by its name.
func NotAPDF(dir string) (string, error) {
	path := filepath.Join(dir, "not_really_a.pdf")
	const body = "This is a plain text note wearing a .pdf extension.\nIt contains no PDF structure at all.\n"
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		return "", fmt.Errorf("fixtures: write %s: %w", path, err)
	}
	return path, nil
}

// QpdfPath returns the qpdf binary from PATH, or a descriptive error.
func QpdfPath() (string, error) {
	path, err := exec.LookPath("qpdf")
	if err != nil {
		return "", fmt.Errorf("qpdf not found in PATH: %w", err)
	}
	return path, nil
}

func runQpdf(args ...string) error {
	bin, err := QpdfPath()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), qpdfTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdin = nil
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("fixtures: qpdf %v: %w: %s", args, err, bytes.TrimSpace(stderr.Bytes()))
	}
	return nil
}

// buildPDF renders a complete PDF file with one page per marker.
func buildPDF(prefix string, pages int) ([]byte, error) {
	if prefix == "" {
		return nil, errors.New("fixtures: marker prefix must not be empty")
	}
	if pages < 1 {
		return nil, fmt.Errorf("fixtures: page count must be at least 1, got %d", pages)
	}
	// Keep markers safely inside a PDF literal string.
	for _, r := range prefix {
		if r < 0x20 || r > 0x7e {
			return nil, fmt.Errorf("fixtures: marker prefix %q must be printable ASCII", prefix)
		}
	}

	const (
		catalogNum = 1
		pagesNum   = 2
		firstPage  = 3
	)
	// Page i (0-based) occupies object firstPage+2*i; its content stream and
	// the shared font object follow the pages.
	fontNum := firstPage + 2*pages
	totalObjects := fontNum

	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	// Binary comment marks the file as containing binary data, as recommended
	// by the PDF specification.
	b.WriteString("%\xe2\xe3\xcf\xd3\n")

	offsets := make([]int, 0, totalObjects)
	writeObject := func(body string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}

	writeObject(fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesNum))

	var kids bytes.Buffer
	for i := 0; i < pages; i++ {
		if i > 0 {
			kids.WriteString(" ")
		}
		fmt.Fprintf(&kids, "%d 0 R", firstPage+2*i)
	}
	writeObject(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids.String(), pages))

	for i := 1; i <= pages; i++ {
		contentNum := firstPage + 2*(i-1) + 1
		writeObject(fmt.Sprintf(
			"<< /Type /Page /Parent %d 0 R /MediaBox [0 0 595 842] "+
				"/Resources << /Font << /F1 %d 0 R >> >> /Contents %d 0 R >>",
			pagesNum, fontNum, contentNum,
		))

		stream := "BT /F1 24 Tf 72 780 Td (" + escapePDFString(Marker(prefix, i)) + ") Tj ET\n"
		writeObject(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream))
	}

	writeObject("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")

	xrefOffset := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n", totalObjects+1)
	b.WriteString("0000000000 65535 f \n")
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root %d 0 R >>\nstartxref\n%d\n%%%%EOF\n",
		totalObjects+1, catalogNum, xrefOffset)

	return b.Bytes(), nil
}

// escapePDFString escapes the characters that are special inside a PDF
// literal string.
func escapePDFString(s string) string {
	var b bytes.Buffer
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', ')', '\\':
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
