package markdown

import (
	"reflect"
	"testing"
)

// bom is the UTF-8 byte order mark, written as an escape so this source file
// does not itself start with one.
const bom = "\xef\xbb\xbf"

func TestStripLeadingMetadata(t *testing.T) {
	tests := []struct {
		name     string
		source   string
		wantBody string
		wantFM   FrontMatter
	}{
		{
			name:     "plain document is untouched",
			source:   "# Title\n\nbody\n",
			wantBody: "# Title\n\nbody\n",
		},
		{
			name:     "BOM is removed so the first heading parses",
			source:   bom + "# Title\n\nbody\n",
			wantBody: "# Title\n\nbody\n",
		},
		{
			name:     "front matter is removed and read",
			source:   "---\ntitle: Real Title\ndescription: A description\n---\n\n# Heading\n",
			wantBody: "\n# Heading\n",
			wantFM:   FrontMatter{Title: "Real Title", Description: "A description"},
		},
		{
			name:     "quoted values are unwrapped",
			source:   "---\ntitle: \"Quoted\"\n---\nbody\n",
			wantBody: "body\n",
			wantFM:   FrontMatter{Title: "Quoted"},
		},
		{
			name:     "front matter tags are read and unrelated fields are ignored",
			source:   "---\nlayout: post\ntags: [a, b]\ntitle: T\n---\nbody\n",
			wantBody: "body\n",
			wantFM:   FrontMatter{Title: "T", Tags: []string{"a", "b"}},
		},
		{
			name:     "BOM followed by front matter",
			source:   bom + "---\ntitle: T\n---\nbody\n",
			wantBody: "body\n",
			wantFM:   FrontMatter{Title: "T"},
		},
		{
			// Swallowing the document would be far worse than rendering a
			// stray rule.
			name:     "unterminated block is treated as content",
			source:   "---\ntitle: T\n\n# Heading\n",
			wantBody: "---\ntitle: T\n\n# Heading\n",
		},
		{
			// A chapter that opens with a thematic break used to lose
			// everything up to the next "---".
			name:     "a leading thematic break before prose is content",
			source:   "---\n\nIntro paragraph.\n\n---\n\n# Heading\n",
			wantBody: "---\n\nIntro paragraph.\n\n---\n\n# Heading\n",
		},
		{
			name:     "a leading thematic break before a non-blank line is content",
			source:   "---\nJust a paragraph of text.\n---\nbody\n",
			wantBody: "---\nJust a paragraph of text.\n---\nbody\n",
		},
		{
			name:     "prose with a colon that is not a YAML mapping is content",
			source:   "---\nNote: read this.\n\nThen more prose here.\n---\nbody\n",
			wantBody: "---\nNote: read this.\n\nThen more prose here.\n---\nbody\n",
		},
		{
			name:     "a list after a rule is content",
			source:   "---\n- one\n- two\n---\nbody\n",
			wantBody: "---\n- one\n- two\n---\nbody\n",
		},
		{
			name:     "empty front matter is removed",
			source:   "---\n---\nbody\n",
			wantBody: "body\n",
		},
		{
			name:     "block values and comments are read as YAML",
			source:   "---\n# a comment\ntitle: >-\n  Folded\n  title\ndescription: 'It''s here'\n---\nbody\n",
			wantBody: "body\n",
			wantFM:   FrontMatter{Title: "Folded title", Description: "It's here"},
		},
		{
			name:     "a rule later in the document is not front matter",
			source:   "# Title\n\n---\n\nmore\n",
			wantBody: "# Title\n\n---\n\nmore\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body, fm := StripLeadingMetadata([]byte(tt.source))
			if string(body) != tt.wantBody {
				t.Errorf("body = %q, want %q", body, tt.wantBody)
			}
			if !reflect.DeepEqual(fm, tt.wantFM) {
				t.Errorf("front matter = %+v, want %+v", fm, tt.wantFM)
			}
		})
	}
}
