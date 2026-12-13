package dialog

import (
	"reflect"
	"testing"
	"unicode/utf16"
)

// encodeUTF16 turns the entries into the code-unit buffer the common dialog
// writes: each entry is a null-terminated segment, with a final terminator.
// entries that already contain "\x00" are used verbatim as segments, so a folder
// reply can be built with an empty entry in the middle.
func encodeUTF16(entries []string) []uint16 {
	var runes []rune
	for _, entry := range entries {
		runes = append(runes, []rune(entry)...)
		runes = append(runes, 0)
	}
	return utf16.Encode(runes)
}

// TestParseMultiSelectUTF16SingleFile pins the simple case: the common dialog
// writes the chosen path and then a terminating null. That is one file, not a
// directory of one.
func TestParseMultiSelectUTF16SingleFile(t *testing.T) {
	buf := encodeUTF16([]string{`a.pdf`})

	got := parseMultiSelectUTF16(buf)
	want := []string{`a.pdf`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseMultiSelectUTF16(%v) = %q, want %q", buf, got, want)
	}
}

// TestParseMultiSelectUTF16DirectoryThenFiles covers OFN_ALLOWMULTISELECT's
// legacy layout: when the answer is a folder, the buffer starts with the folder
// path, a null, a null, and then one path per segment ending in a null. The
// first element is the folder, never a file the user chose.
func TestParseMultiSelectUTF16DirectoryThenFiles(t *testing.T) {
	buf := encodeUTF16([]string{
		`C:\Users\Ada\Documents`,
		``,
		`C:\Users\Ada\Documents\Contract A.pdf`,
		`C:\Users\Ada\Documents\Bank Statement.pdf`,
	})

	got := parseMultiSelectUTF16(buf)
	want := []string{
		`C:\Users\Ada\Documents\Contract A.pdf`,
		`C:\Users\Ada\Documents\Bank Statement.pdf`,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseMultiSelectUTF16(%v) = %q, want %q", buf, got, want)
	}
	for _, path := range got {
		if path == `C:\Users\Ada\Documents` {
			t.Errorf("folder %q leaked into the selected file list", path)
		}
	}
}

// TestParseMultiSelectUTF16SpacesAndUnicode checks that a literal space inside a
// filename is kept intact and that non-ASCII text round-trips through the
// UTF-16 code units rather than being mangled into mojibake.
func TestParseMultiSelectUTF16SpacesAndUnicode(t *testing.T) {
	first := `C:\Users\Ada\Drafts\Café — Résumé (2026).pdf`
	second := `D:\My Documents\Contract — 最終版.pdf`

	buf := encodeUTF16([]string{first, second})

	got := parseMultiSelectUTF16(buf)
	want := []string{first, second}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseMultiSelectUTF16(%v) = %q, want %q", buf, got, want)
	}
}

// TestParseMultiSelectUTF16EmptyInputs covers the degenerate buffers the dialog
// can hand us. Each must be safe to pass: no panic, no stray empty entry at the
// end, and never a bogus path.
func TestParseMultiSelectUTF16EmptyInputs(t *testing.T) {
	cases := []struct {
		name   string
		buffer []uint16
		want   []string
	}{
		{
			name:   "nil buffer",
			buffer: nil,
			want:   nil,
		},
		{
			name:   "only the terminator",
			buffer: []uint16{0},
			want:   nil,
		},
		{
			name:   "unterminated single file",
			buffer: utf16.Encode([]rune("single.pdf")),
			want:   []string{"single.pdf"},
		},
		{
			// A folder reply with files is the shape the dialog really produces:
			// folder, marker, file, file, terminator.
			name:   "folder with files and terminator",
			buffer: encodeUTF16([]string{`C:\Users\Ada\Documents`, "", `C:\Users\Ada\Documents\One.pdf`, `C:\Users\Ada\Documents\Two.pdf`}),
			want: []string{
				`C:\Users\Ada\Documents\One.pdf`,
				`C:\Users\Ada\Documents\Two.pdf`,
			},
		},
	}

	for _, tc := range cases {
		got := parseMultiSelectUTF16(tc.buffer)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: parseMultiSelectUTF16(%v) = %q, want %q", tc.name, tc.buffer, got, tc.want)
		}
	}
}

// TestParseMultiSelectUTF16UnicodeSurrogatePair confirms that a character outside
// the BMP (an emoji) survives the UTF-16 code-unit round-trip intact, which is
// the case a naive unit-by-unit parser would mangle.
func TestParseMultiSelectUTF16UnicodeSurrogatePair(t *testing.T) {
	first := `C:\Users\Ada\Drafts\Report 😀 final.pdf`
	second := `D:\Archive\Канцлер — 契約.pdf`

	buf := encodeUTF16([]string{first, second})

	got := parseMultiSelectUTF16(buf)
	want := []string{first, second}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parseMultiSelectUTF16(%v) = %q, want %q", buf, got, want)
	}
}
