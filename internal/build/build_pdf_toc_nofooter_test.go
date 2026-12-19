package build

import "testing"

// TestPDFPrintsPageNumbers checks the guard that decides whether the table of
// contents may cite page numbers: the folio can come from either the footer or
// a header configured with {page}.
func TestPDFPrintsPageNumbers(t *testing.T) {
	tests := []struct {
		name           string
		header, footer string
		want           bool
	}{
		{"default footer", "", defaultPDFFooterTemplate, true},
		{"no header or footer", "", "", false},
		{"header without a page token", "<div>Title</div>", "", false},
		{"header carrying {page}", "<div>" + pdfPageNumberSpan + "</div>", "", true},
		{"footer with only the page count", "", "<div>" + pdfTotalPagesSpan + "</div>", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pdfPrintsPageNumbers(tt.header, tt.footer); got != tt.want {
				t.Errorf("pdfPrintsPageNumbers() = %v, want %v", got, tt.want)
			}
		})
	}
}
