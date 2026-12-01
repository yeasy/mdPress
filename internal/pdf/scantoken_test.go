package pdf

import "testing"

func TestScanPDFTokenEdgeCases(t *testing.T) {
	tests := []struct {
		name   string
		in     string
		want   string // the token scanPDFToken should return; "" means failure
		wantOK bool
	}{
		// A hex string's closing '>' directly followed by the dictionary's
		// ">>" used to be read as the dictionary end, one byte early.
		{"hex string before dict close", "<</T <FEFF0041>>> rest", "<</T <FEFF0041>>>", true},
		{"hex string first in nested dict", "<</A <</B <00>>>>> x", "<</A <</B <00>>>>>", true},
		{"hex string containing > lookalike", "<</T <3E3E>>> x", "<</T <3E3E>>>", true},
		{"array of hex strings in dict", "<</ID [<AA><BB>]>> x", "<</ID [<AA><BB>]>>", true},
		{"literal with >> inside", "<</T (a >> b)>> x", "<</T (a >> b)>>", true},
		{"escaped paren in literal", `<</T (a \) >> b)>> x`, `<</T (a \) >> b)>>`, true},
		{"nested literal parens", "(a (b) c) x", "(a (b) c)", true},
		{"hex string", "<414243> x", "<414243>", true},
		{"array with nested dict", "[<</A 1>> (x)] y", "[<</A 1>> (x)]", true},
		{"name", "/Title x", "/Title", true},
		{"number", "12 0 R", "12", true},
		{"unterminated dict", "<</T <FEFF>", "", false},
		{"unterminated hex in dict", "<</T <FEFF", "", false},
		{"unterminated literal", "(abc", "", false},
		{"unterminated array", "[1 2", "", false},
		{"unterminated hex", "<41", "", false},
		{"delimiter alone", ")", "", false},
		{"empty", "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			end, ok := scanPDFToken([]byte(tt.in), 0)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v (end=%d)", ok, tt.wantOK, end)
			}
			if ok && tt.in[:end] != tt.want {
				t.Errorf("token = %q, want %q", tt.in[:end], tt.want)
			}
		})
	}
}

// parsePDFDict must keep a hex-string value intact and still see the next key.
func TestParsePDFDictHexStringValue(t *testing.T) {
	entries, ok := parsePDFDict([]byte("/Title <FEFF0041> /Author (x)"))
	if !ok || len(entries) != 2 {
		t.Fatalf("parsePDFDict = %v, %v", entries, ok)
	}
	if string(entries[0].value) != "<FEFF0041>" || entries[1].key != "Author" {
		t.Errorf("unexpected entries: %q=%q, %q=%q", entries[0].key, entries[0].value, entries[1].key, entries[1].value)
	}
}

func FuzzScanPDFToken(f *testing.F) {
	for _, seed := range []string{
		"<</T <FEFF0041>>>", "<</A <</B <00>>>>>", "[<AA>(b)<</C [1]>>]", "(a\\)b)", "/Name", "<</T (x>>)>>",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		end, ok := scanPDFToken(b, 0)
		if !ok {
			return
		}
		if end <= 0 || end > len(b) {
			t.Fatalf("end %d out of range for %d bytes", end, len(b))
		}
		// A dictionary or array token must end on its own closing bracket.
		switch {
		case len(b) >= 2 && b[0] == '<' && b[1] == '<':
			if end < 4 || string(b[end-2:end]) != ">>" {
				t.Fatalf("dict token %q does not end with >>", b[:end])
			}
		case b[0] == '[':
			if b[end-1] != ']' {
				t.Fatalf("array token %q does not end with ]", b[:end])
			}
		}
		// Re-scanning the token alone yields the same token.
		if end2, ok2 := scanPDFToken(b[:end], 0); !ok2 || end2 != end {
			t.Fatalf("token %q is not self-delimiting: %d,%v", b[:end], end2, ok2)
		}
	})
}
