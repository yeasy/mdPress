package markdown

import (
	"reflect"
	"testing"
)

func TestReadPropertiesKeepsAuthorOrderAndKinds(t *testing.T) {
	source := []byte("\xEF\xBB\xBF---\ntitle: AI 的密码学突破\ndate: 2026-12-06\nsummary: |\n  第一行\n  第二行\ntags:\n  - AI\n  - \"#密码学\"\nindex: 32\ndraft: false\nempty:\nnested:\n  a: 1\n---\n# Body\n")
	got := ReadProperties(source)
	want := []Property{
		{Key: "date", Values: []string{"2026-12-06"}, Date: true},
		{Key: "summary", Values: []string{"第一行 第二行"}},
		{Key: "tags", Values: []string{"AI", "密码学"}, List: true},
		{Key: "index", Values: []string{"32"}},
		{Key: "draft", Values: []string{"false"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ReadProperties() = %#v\nwant %#v", got, want)
	}
}

func TestReadPropertiesQuotedDateUnderDateKey(t *testing.T) {
	got := ReadProperties([]byte("---\nupdated: \"2026/12/06\"\nauthor: \"2026 team\"\n---\n"))
	if len(got) != 2 || !got[0].Date || got[1].Date {
		t.Fatalf("ReadProperties() = %#v, want updated as a date and author as text", got)
	}
}

func TestReadPropertiesWithoutFrontMatter(t *testing.T) {
	for _, source := range []string{"# Title\n", "---\n\nA thematic break opens this chapter.\n---\n", "---\n- a\n- b\n---\n"} {
		if got := ReadProperties([]byte(source)); got != nil {
			t.Errorf("ReadProperties(%q) = %#v, want nil", source, got)
		}
	}
}
