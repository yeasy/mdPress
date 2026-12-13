package output

import (
	"encoding/json"
	"strings"
	"testing"
)

// The desktop sidebar draws a generated number before the title, and renames
// a chapter from the title alone: the two travel apart.
func TestReaderContentsKeepNumberApartFromTitle(t *testing.T) {
	entries := readerContentsEntries([]SiteChapter{
		{Title: "Start", Number: "Chapter 1", Filename: "start.html", Children: []SiteChapter{
			{Title: "Install", Number: "1.1", Filename: "install.html", Depth: 1},
		}},
		{Title: "Appendix", Filename: "appendix.html"},
	}, 0)
	data, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"title":"Start","number":"Chapter 1"`,
		`"title":"Install","number":"1.1"`,
		`{"title":"Appendix","chapter":"appendix.html"}`,
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("contents %s lack %s", data, want)
		}
	}
}
