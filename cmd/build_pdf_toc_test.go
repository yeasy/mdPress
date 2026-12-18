package cmd

import (
	"os/exec"
	"strconv"
	"testing"
)

// pdfPageText returns the text of one page of a PDF, laid out as printed.
func pdfPageText(t *testing.T, path string, page int) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "pdftotext", "-layout", //nolint:gosec // G204: test-controlled arguments
		"-f", strconv.Itoa(page), "-l", strconv.Itoa(page), path, "-").Output()
	if err != nil {
		t.Fatalf("pdftotext page %d of %s: %v", page, path, err)
	}
	return string(out)
}
