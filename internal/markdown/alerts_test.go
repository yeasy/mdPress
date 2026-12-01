package markdown

import (
	"strings"
	"testing"
)

// TestProcessAlertsNestedAndSequential pins alert conversion across shapes
// the single-pass rewrite must keep: alerts in sequence, an alert nested in
// an alert, an alert inside an ordinary blockquote, and an unclosed alert.
func TestProcessAlertsNestedAndSequential(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{
			name: "sequence",
			in:   "<blockquote>\n<p>[!NOTE]\nA</p>\n</blockquote>\n<p>x</p>\n<blockquote>\n<p>[!TIP]\nB</p>\n</blockquote>",
			want: "<div class=\"alert alert-note\">\n<p class=\"alert-title\">ℹ️ Note</p>\n<p>A</p>\n\n</div>\n<p>x</p>\n<div class=\"alert alert-tip\">\n<p class=\"alert-title\">💡 Tip</p>\n<p>B</p>\n\n</div>",
		},
		{
			name: "nested alert",
			in:   "<blockquote>\n<p>[!NOTE]\nA</p>\n<blockquote>\n<p>[!WARNING]\nB</p>\n</blockquote>\n</blockquote>",
			want: "<div class=\"alert alert-note\">\n<p class=\"alert-title\">ℹ️ Note</p>\n<p>A</p>\n<div class=\"alert alert-warning\">\n<p class=\"alert-title\">⚠️ Warning</p>\n<p>B</p>\n\n</div>\n\n</div>",
		},
		{
			name: "alert inside a plain quote",
			in:   "<blockquote>\n<p>quote</p>\n<blockquote>\n<p>[!TIP]\nB</p>\n</blockquote>\n</blockquote>",
			want: "<blockquote>\n<p>quote</p>\n<div class=\"alert alert-tip\">\n<p class=\"alert-title\">💡 Tip</p>\n<p>B</p>\n\n</div>\n</blockquote>",
		},
		{
			name: "unclosed alert is left alone",
			in:   "<blockquote>\n<p>[!NOTE]\nA</p>",
			want: "<blockquote>\n<p>[!NOTE]\nA</p>",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := processAlerts(tc.in); got != tc.want {
				t.Errorf("processAlerts\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

// BenchmarkProcessAlerts converts 2000 alerts in one page.
func BenchmarkProcessAlerts(b *testing.B) {
	var sb strings.Builder
	for i := 0; i < 2000; i++ {
		sb.WriteString("<p>Some prose between alerts, long enough to matter.</p>\n<blockquote>\n<p>[!NOTE]\nBody text.</p>\n</blockquote>\n")
	}
	html := sb.String()
	b.SetBytes(int64(len(html)))
	for i := 0; i < b.N; i++ {
		_ = processAlerts(html)
	}
}
