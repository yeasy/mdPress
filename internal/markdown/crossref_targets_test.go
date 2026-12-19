package markdown

import (
	"strings"
	"testing"
)

func TestCrossRefTargets(t *testing.T) {
	tests := []struct {
		name, in   string
		want, deny []string
	}{
		{
			name: "figure",
			in:   "![Architecture](arch.png){#fig-arch}\n",
			want: []string{`<figure id="fig-arch"><img loading="lazy" src="arch.png" alt="Architecture"></figure>`},
			deny: []string{"{#fig-arch}", "<p>"},
		},
		{
			name: "linked figure",
			in:   "[![Arch](arch.png)](big.png){#fig-arch}\n",
			want: []string{`<figure id="fig-arch"><a href="big.png"><img loading="lazy" src="arch.png" alt="Arch"></a></figure>`},
		},
		{
			name: "attribute on the next line is text",
			in:   "![Arch](arch.png)\n{#fig-arch}\n",
			want: []string{"<p><img", "{#fig-arch}</p>"},
			deny: []string{"<figure"},
		},
		{
			name: "image inside a sentence is no figure",
			in:   "See ![Arch](arch.png) here {#fig-arch}\n",
			deny: []string{"<figure"},
		},
		{
			name: "table",
			in:   "| A | B |\n|---|---|\n| 1 | 2 |\n{#tab-ab}\n",
			want: []string{`<table id="tab-ab">`, "<td>2</td>"},
			deny: []string{"{#tab-ab}"},
		},
		{
			name: "table row with other cells stays a row",
			in:   "| A | B |\n|---|---|\n| {#tab-ab} | 2 |\n",
			want: []string{"<td>{#tab-ab}</td>"},
			deny: []string{`<table id`},
		},
		{
			name: "code sample stays literal",
			in:   "```text\n![Arch](arch.png){#fig-arch}\n```\n",
			want: []string{"{#fig-arch}"},
			deny: []string{"<figure"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _, err := NewParser().Parse([]byte(tt.in))
			if err != nil {
				t.Fatal(err)
			}
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("missing %s in\n%s", w, got)
				}
			}
			for _, d := range tt.deny {
				if strings.Contains(got, d) {
					t.Errorf("unexpected %s in\n%s", d, got)
				}
			}
		})
	}
}
