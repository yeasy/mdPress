package markdown

import (
	"strings"
	"testing"
)

// full is a line of 60 columns, as wide as prose is wrapped at.
const full = "这一行写满了三十个汉字所以换行只是因为写不下了而不是要另起一"

func TestJoinsWrappedCJKLines(t *testing.T) {
	for _, tt := range []struct{ name, source, want string }{
		{"a word over two lines", full + "可\n以", full + "可以"},
		{"Japanese", full + "ー\nテキスト", full + "ーテキスト"},
		{"after a comma, however short the line", "中文，\n测试", "中文，测试"},
		{"after a stop, before a Latin word", "装好了。\nDocker 会启动", "装好了。Docker 会启动"},
		{"after a colon, before code", "运行：\n`make`", "运行：<code>make</code>"},
		{"before a quotation", full + "\n“测试”", full + "“测试”"},
		{"between quotations", full + "“甲”\n“乙”", full + "“甲”“乙”"},
		{"out of emphasis", full + "**重点**\n说明", full + "<strong>重点</strong>说明"},
		{"into emphasis", full + "\n**重点**", full + "<strong>重点</strong>"},
		{"out of a link", full + "[链接](a.html)\n说明", full + `<a href="a.html">链接</a>说明`},
		{"three lines", full + "\n" + full + "\n完", full + full + "完"},

		{"Latin words", full + "\nDocker", full + "\nDocker"},
		{"after a Latin word", full + "Docker\n启动", full + "Docker\n启动"},
		{"English", "one two\nthree", "one two\nthree"},
		{"English quotations", strings.Repeat("word ", 14) + "“one”\n“two”", strings.Repeat("word ", 14) + "“one”\n“two”"},
		{"English after a Chinese title", strings.Repeat("word ", 14) + "《书》\nis", strings.Repeat("word ", 14) + "《书》\nis"},
		{"Korean", strings.Repeat("한국어 ", 12) + "한국어\n텍스트", strings.Repeat("한국어 ", 12) + "한국어\n텍스트"},
		{"an image", full + "\n![图](a.png)", full + "\n" + `<img loading="lazy" src="a.png" alt="图">`},
		{"a hard break", full + "  \n说明", full + "<br>\n说明"},

		{"a term and what it means", "**微调（Fine-tuning）**\n在预训练模型的基础上训练", "<strong>微调（Fine-tuning）</strong>\n在预训练模型的基础上训练"},
		{"a long term", "**" + full + "**\n说明", "<strong>" + full + "</strong>\n说明"},
		{"rows without markers", "**耗时**：两周\n**内容**：练习", "<strong>耗时</strong>：两周\n<strong>内容</strong>：练习"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, _, err := NewParser().Parse([]byte(tt.source))
			if err != nil {
				t.Fatal(err)
			}
			if want := "<p>" + tt.want + "</p>\n"; got != want {
				t.Errorf("got  %q\nwant %q", got, want)
			}
		})
	}
}

// The first line of an alert is its kind, whatever the next one starts with.
func TestWrappedCJKLinesKeepOtherSyntax(t *testing.T) {
	html, _, err := NewParser(WithWikiLinks()).Parse([]byte("> [!NOTE]\n> 《书名》" + full + "\n> 说明[^1]。\n> 完\n\n" +
		"- " + full + "\n  说明\n\n[^1]: " + full + "\n    脚注\n\n" + full + "[[笔记]]\n说明\n\n```\n中文，\n测试\n```\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"alert-note", full + "说明<sup", "</sup>。完", "<li>" + full + "说明", full + "脚注", "笔记</span>说明", "中文，\n测试"} {
		if !strings.Contains(html, want) {
			t.Errorf("no %q in %s", want, html)
		}
	}
}
