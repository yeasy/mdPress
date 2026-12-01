package utils

import (
	"bytes"
	"testing"
)

func TestLimitedWriterReportsTruncation(t *testing.T) {
	var buf bytes.Buffer
	lw := &LimitedWriter{W: &buf, N: 5}
	_, _ = lw.Write([]byte("12345"))
	if lw.Truncated {
		t.Fatal("output that exactly fits is not truncated")
	}
	_, _ = lw.Write(nil)
	if lw.Truncated {
		t.Fatal("an empty write discards nothing")
	}
	_, _ = lw.Write([]byte("6"))
	if !lw.Truncated {
		t.Fatal("a discarded byte must set Truncated")
	}

	lw = &LimitedWriter{W: &buf, N: 3}
	_, _ = lw.Write([]byte("abcd"))
	if !lw.Truncated {
		t.Fatal("a partially written chunk must set Truncated")
	}
}
