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
			want: "<div class=\"alert alert-note\">\n<p class=\"alert-title\">" + AlertIcon("NOTE") + "Note</p>\n<p>A</p>\n\n</div>\n<p>x</p>\n<div class=\"alert alert-tip\">\n<p class=\"alert-title\">" + AlertIcon("TIP") + "Tip</p>\n<p>B</p>\n\n</div>",
		},
		{
			name: "nested alert",
			in:   "<blockquote>\n<p>[!NOTE]\nA</p>\n<blockquote>\n<p>[!WARNING]\nB</p>\n</blockquote>\n</blockquote>",
			want: "<div class=\"alert alert-note\">\n<p class=\"alert-title\">" + AlertIcon("NOTE") + "Note</p>\n<p>A</p>\n<div class=\"alert alert-warning\">\n<p class=\"alert-title\">" + AlertIcon("WARNING") + "Warning</p>\n<p>B</p>\n\n</div>\n\n</div>",
		},
		{
			name: "alert inside a plain quote",
			in:   "<blockquote>\n<p>quote</p>\n<blockquote>\n<p>[!TIP]\nB</p>\n</blockquote>\n</blockquote>",
			want: "<blockquote>\n<p>quote</p>\n<div class=\"alert alert-tip\">\n<p class=\"alert-title\">" + AlertIcon("TIP") + "Tip</p>\n<p>B</p>\n\n</div>\n</blockquote>",
		},
		{
			name: "unclosed alert is left alone",
			in:   "<blockquote>\n<p>[!NOTE]\nA</p>",
			want: "<blockquote>\n<p>[!NOTE]\nA</p>",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := processAlerts(tc.in, "en"); got != tc.want {
				t.Errorf("processAlerts\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

// Text on the marker's line is the title when something stands below it, and an
// alert without one is titled in the book's language.
func TestAlertTitles(t *testing.T) {
	long := "这一行标题写得很长，长到源文件里已经排满了一整行，所以后面的换行看起来像是自动折行"
	cases := []struct{ language, in, title, body string }{
		{"en", "> [!TIP]\n> Text.", "Tip", "<p>Text.</p>"},
		{"zh-CN", "> [!TIP]\n> 正文。", "提示", "<p>正文。</p>"},
		{"zh_TW", "> [!CAUTION]\n>\n> 正文。", "当心", "<p>正文。</p>"},
		{"de", "> [!NOTE]\n> Text.", "Note", "<p>Text.</p>"},
		{"zh", "> [!tip]\n> 小写。", "提示", "<p>小写。</p>"},
		{"zh", "> [!TIP] 个人思考\n> 正文。", "个人思考", "<p>正文。</p>"},
		{"zh", "> [!TIP] 个人思考：\n> 正文。", "个人思考：", "<p>正文。</p>"},
		{"zh", "> [!TIP] " + long + "\n> 正文。", long, "<p>正文。</p>"},
		{"zh", "> [!TIP] 个人思考\n>\n> 正文。\n>\n> 又一段。", "个人思考", "<p>正文。</p>\n<p>又一段。</p>"},
		{"zh", "> [!TIP] 清单\n> - 甲\n> - 乙", "清单", "<ul>\n<li>甲</li>\n<li>乙</li>\n</ul>"},
		{"en", "> [!TIP] *Two* `words`  \n> Text.", "<em>Two</em> <code>words</code>", "<p>Text.</p>"},
		{"en", "> [!TIP] Only this *one\n> phrase* here\n> Text.", "Only this <em>one\nphrase</em> here", "<p>Text.</p>"},
		{"zh", "> [!TIP] 只有这一行。", "提示", "<p>只有这一行。</p>"},
		{"zh", "> [!TIP]", "提示", ""},
	}
	for _, tc := range cases {
		html, _, err := NewParser(WithLanguage(tc.language)).Parse([]byte(tc.in))
		if err != nil {
			t.Fatal(err)
		}
		_, html, _ = strings.Cut(html, "</svg>")
		title, body, _ := strings.Cut(html, "</p>\n")
		body, _, _ = strings.Cut(body, "\n</div>")
		if title != tc.title || strings.TrimSpace(body) != tc.body {
			t.Errorf("%s: %q\n got %q, %q\nwant %q, %q", tc.language, tc.in, title, strings.TrimSpace(body), tc.title, tc.body)
		}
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
		_ = processAlerts(html, "en")
	}
}
