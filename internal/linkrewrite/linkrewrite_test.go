package linkrewrite

import (
	"testing"
)

func TestNormalizePath(t *testing.T) {
	tests := []struct {
		input string
		want  string
	}{
		{"chapter01/README.md", "chapter01/README.md"},
		{"./chapter01/README.md", "chapter01/README.md"},
		{"chapter01/../chapter02/README.md", "chapter02/README.md"},
		{"chapter01/README.MD", "chapter01/README.md"},
		{"docs/guide.Md", "docs/guide.md"},
		{"Makefile", "Makefile"},
		{"docs/README", "docs/README"},
		{".", ""},
		{"", ""},
	}
	for _, tt := range tests {
		got := NormalizePath(tt.input)
		if got != tt.want {
			t.Errorf("NormalizePath(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestRewriteLinksHTMLEntities(t *testing.T) {
	targets := map[string]Target{"ch/R&D.md": {ChapterID: "research", PageFilename: "ch/R&D.html"}}
	const input = `<a href="R&amp;D.md?a=1&amp;b=2#design">Design</a>`
	for mode, want := range map[Mode]string{
		ModeSite:   `<a href="R&amp;D.html?a=1&amp;b=2#design">Design</a>`,
		ModeSingle: `<a href="#design" data-mdpress-target="research#design">Design</a>`,
		ModeEpub:   `<a href="ch/R&amp;D.html#design">Design</a>`,
	} {
		if got := RewriteLinks(input, "ch/start.md", targets, mode); got != want {
			t.Errorf("%s: %q, want %q", mode, got, want)
		}
	}
	// The editor supplies an authored URL, not an HTML attribute.
	if got, ok := SiteDestination("R&D.md#design", "ch/start.md", "ch/start.html", targets); !ok || got != "R&D.html#design" {
		t.Errorf("editor link = %q, ok = %t", got, ok)
	}
}

func TestRewriteLinks_SingleMode(t *testing.T) {
	targets := map[string]Target{
		"chapter01/README.md": {ChapterID: "ch01"},
		"chapter02/README.md": {ChapterID: "ch02"},
		"appendix.md":         {ChapterID: "appendix"},
	}

	tests := []struct {
		name        string
		html        string
		currentFile string
		want        string
	}{
		{
			name:        "rewrite relative .md link",
			html:        `<a href="chapter01/README.md">Chapter 1</a>`,
			currentFile: "README.md",
			want:        `<a href="#ch01" data-mdpress-target="ch01">Chapter 1</a>`,
		},
		{
			name:        "rewrite .md link with fragment",
			html:        `<a href="chapter02/README.md#section">Section</a>`,
			currentFile: "README.md",
			want:        `<a href="#section" data-mdpress-target="ch02#section">Section</a>`,
		},
		{
			name:        "leave http links unchanged",
			html:        `<a href="https://example.com">Example</a>`,
			currentFile: "README.md",
			want:        `<a href="https://example.com">Example</a>`,
		},
		{
			name:        "leave anchor links unchanged",
			html:        `<a href="#section">Section</a>`,
			currentFile: "README.md",
			want:        `<a href="#section">Section</a>`,
		},
		{
			name:        "leave non-md links unchanged",
			html:        `<a href="image.png">Image</a>`,
			currentFile: "README.md",
			want:        `<a href="image.png">Image</a>`,
		},
		{
			name:        "mark unresolved .md links",
			html:        `<a href="missing.md">Missing</a>`,
			currentFile: "README.md",
			want:        `<a href="missing.md" data-mdpress-link="unresolved-markdown" title="Markdown link target is outside the current build graph">Missing</a>`,
		},
		{
			name:        "rewrite sibling link from subdirectory",
			html:        `<a href="../appendix.md">Appendix</a>`,
			currentFile: "chapter01/README.md",
			want:        `<a href="#appendix" data-mdpress-target="appendix">Appendix</a>`,
		},
		{
			name:        "leave mailto links unchanged",
			html:        `<a href="mailto:test@example.com">Email</a>`,
			currentFile: "README.md",
			want:        `<a href="mailto:test@example.com">Email</a>`,
		},
		{
			name:        "empty html returns empty",
			html:        "",
			currentFile: "README.md",
			want:        "",
		},
		{
			name:        "single quote href",
			html:        `<a href='chapter01/README.md'>Ch1</a>`,
			currentFile: "README.md",
			want:        `<a href='#ch01' data-mdpress-target="ch01">Ch1</a>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RewriteLinks(tt.html, tt.currentFile, targets, ModeSingle)
			if got != tt.want {
				t.Errorf("RewriteLinks() =\n  %q\nwant:\n  %q", got, tt.want)
			}
		})
	}
}

func TestRewriteLinks_SiteMode(t *testing.T) {
	targets := map[string]Target{
		"chapter01/README.md": {ChapterID: "ch01", PageFilename: "chapter01/index.html"},
		"chapter01/index.md":  {ChapterID: "other", PageFilename: "ch_001.html"},
		"chapter02/README.md": {ChapterID: "ch02", PageFilename: "chapter02/index.html"},
	}

	tests := []struct {
		name        string
		html        string
		currentFile string
		want        string
	}{
		{
			name:        "rewrite to page filename",
			html:        `<a href="chapter01/README.md">Chapter 1</a>`,
			currentFile: "README.md",
			want:        `<a href="chapter01/index.html">Chapter 1</a>`,
		},
		{
			name:        "rewrite with fragment to page filename",
			html:        `<a href="chapter02/README.md#intro">Intro</a>`,
			currentFile: "README.md",
			want:        `<a href="chapter02/index.html#intro">Intro</a>`,
		},
		{
			name:        "rewrite relative path between chapter directories",
			html:        `<a href="../chapter02/README.md">Chapter 2</a>`,
			currentFile: "chapter01/README.md",
			want:        `<a href="../chapter02/index.html">Chapter 2</a>`,
		},
		{
			name:        "chapter moved to a fallback page at the site root",
			html:        `<a href="README.md#intro">Intro</a>`,
			currentFile: "chapter01/index.md",
			want:        `<a href="chapter01/index.html#intro">Intro</a>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RewriteLinks(tt.html, tt.currentFile, targets, ModeSite)
			if got != tt.want {
				t.Errorf("RewriteLinks() =\n  %q\nwant:\n  %q", got, tt.want)
			}
		})
	}
}

func TestRewriteLinks_EdgeCases(t *testing.T) {
	targets := map[string]Target{
		"docs/chapter.md": {ChapterID: "ch01"},
	}

	tests := []struct {
		name        string
		html        string
		currentFile string
		targets     map[string]Target
		want        string
	}{
		{
			name:        "empty targets map returns unchanged",
			html:        `<a href="chapter.md">Link</a>`,
			currentFile: "README.md",
			targets:     map[string]Target{},
			want:        `<a href="chapter.md">Link</a>`,
		},
		{
			name:        "empty currentFile returns unchanged",
			html:        `<a href="chapter.md">Link</a>`,
			currentFile: "",
			want:        `<a href="chapter.md">Link</a>`,
		},
		{
			name:        "multiple links in content",
			html:        `<a href="docs/chapter.md">Ch1</a> and <a href="https://example.com">Example</a>`,
			currentFile: "README.md",
			want:        `<a href="#ch01" data-mdpress-target="ch01">Ch1</a> and <a href="https://example.com">Example</a>`,
		},
		{
			name:        "mixed quote styles",
			html:        `<a href="docs/chapter.md">A</a><b href='docs/chapter.md'>B</b>`,
			currentFile: "README.md",
			want:        `<a href="#ch01" data-mdpress-target="ch01">A</a><b href='#ch01' data-mdpress-target="ch01">B</b>`,
		},
		{
			name:        "link with leading and trailing whitespace",
			html:        `<a href=" docs/chapter.md ">Link</a>`,
			currentFile: "README.md",
			want:        `<a href=" docs/chapter.md ">Link</a>`,
		},
		{
			name:        "uppercase .MD extension",
			html:        `<a href="docs/chapter.MD">Link</a>`,
			currentFile: "README.md",
			want:        `<a href="#ch01" data-mdpress-target="ch01">Link</a>`,
		},
		{
			name:        "protocol-relative URL unchanged",
			html:        `<a href="//example.com/path">Link</a>`,
			currentFile: "README.md",
			want:        `<a href="//example.com/path">Link</a>`,
		},
		{
			name:        "javascript: protocol unchanged",
			html:        `<a href="javascript:alert('test')">Link</a>`,
			currentFile: "README.md",
			want:        `<a href="javascript:alert('test')">Link</a>`,
		},
		{
			name:        "data: protocol unchanged",
			html:        `<a href="data:text/html,<script>alert('xss')</script>">Link</a>`,
			currentFile: "README.md",
			want:        `<a href="data:text/html,<script>alert('xss')</script>">Link</a>`,
		},
		{
			name:        "absolute path unchanged",
			html:        `<a href="/absolute/path.md">Link</a>`,
			currentFile: "README.md",
			want:        `<a href="/absolute/path.md">Link</a>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			currentTargets := targets
			if tt.targets != nil {
				currentTargets = tt.targets
			}
			got := RewriteLinks(tt.html, tt.currentFile, currentTargets, ModeSingle)
			if got != tt.want {
				t.Errorf("RewriteLinks() =\n  %q\nwant:\n  %q", got, tt.want)
			}
		})
	}
}

func TestRewriteLinks_DeepPaths(t *testing.T) {
	targets := map[string]Target{
		"part1/chapter1/section1.md":   {ChapterID: "s1"},
		"part1/chapter1/section2.md":   {ChapterID: "s2"},
		"part1/chapter2/section1.md":   {ChapterID: "s3"},
		"part2/chapter1/subsection.md": {ChapterID: "s4"},
		"shared/resource.md":           {ChapterID: "res"},
	}

	tests := []struct {
		name        string
		html        string
		currentFile string
		want        string
	}{
		{
			name:        "same directory relative link",
			html:        `<a href="section2.md">S2</a>`,
			currentFile: "part1/chapter1/section1.md",
			want:        `<a href="#s2" data-mdpress-target="s2">S2</a>`,
		},
		{
			name:        "parent directory relative link",
			html:        `<a href="../chapter2/section1.md">S3</a>`,
			currentFile: "part1/chapter1/section1.md",
			want:        `<a href="#s3" data-mdpress-target="s3">S3</a>`,
		},
		{
			name:        "multi-level parent directory link",
			html:        `<a href="../../part2/chapter1/subsection.md">S4</a>`,
			currentFile: "part1/chapter1/section1.md",
			want:        `<a href="#s4" data-mdpress-target="s4">S4</a>`,
		},
		{
			name:        "shared resource from deep directory",
			html:        `<a href="../../shared/resource.md">Resource</a>`,
			currentFile: "part1/chapter1/section1.md",
			want:        `<a href="#res" data-mdpress-target="res">Resource</a>`,
		},
		{
			name:        "fragment preservation in deep paths",
			html:        `<a href="../chapter2/section1.md#intro">Intro</a>`,
			currentFile: "part1/chapter1/section1.md",
			want:        `<a href="#intro" data-mdpress-target="s3#intro">Intro</a>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RewriteLinks(tt.html, tt.currentFile, targets, ModeSingle)
			if got != tt.want {
				t.Errorf("RewriteLinks() =\n  %q\nwant:\n  %q", got, tt.want)
			}
		})
	}
}

func TestRewriteLinks_EmptyTargets(t *testing.T) {
	tests := []struct {
		name        string
		targets     map[string]Target
		html        string
		currentFile string
		want        string
	}{
		{
			name:        "nil targets",
			targets:     nil,
			html:        `<a href="test.md">Link</a>`,
			currentFile: "README.md",
			want:        `<a href="test.md">Link</a>`,
		},
		{
			name:        "empty targets",
			targets:     map[string]Target{},
			html:        `<a href="test.md">Link</a>`,
			currentFile: "README.md",
			want:        `<a href="test.md">Link</a>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RewriteLinks(tt.html, tt.currentFile, tt.targets, ModeSingle)
			if got != tt.want {
				t.Errorf("RewriteLinks() =\n  %q\nwant:\n  %q", got, tt.want)
			}
		})
	}
}

func TestRewriteLinks_ModeVariations(t *testing.T) {
	targets := map[string]Target{
		"chapter.md": {ChapterID: "ch1", PageFilename: "page/index.html"},
	}

	tests := []struct {
		name        string
		mode        Mode
		html        string
		currentFile string
		want        string
	}{
		{
			name:        "invalid mode defaults to single",
			mode:        Mode("invalid"),
			html:        `<a href="chapter.md">Link</a>`,
			currentFile: "README.md",
			want:        `<a href="#ch1" data-mdpress-target="ch1">Link</a>`,
		},
		{
			name:        "site mode without PageFilename",
			mode:        ModeSite,
			html:        `<a href="chapter.md">Link</a>`,
			currentFile: "README.md",
			want:        `<a href="page/index.html">Link</a>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RewriteLinks(tt.html, tt.currentFile, targets, tt.mode)
			if got != tt.want {
				t.Errorf("RewriteLinks() =\n  %q\nwant:\n  %q", got, tt.want)
			}
		})
	}
}

func TestHasAnchor(t *testing.T) {
	const content = `<H2 ID = 'manual'>Local</H2><a name="legacy"></a><h2 id=plain></h2><i id="a&amp;b"></i>` +
		`<!-- <h2 id="comment"> --><p data-id="data" title="see id='quoted'"></p>` +
		`<code>&lt;a id="example"&gt;</code><a href="#link">Link</a><input name="other">`
	for _, id := range []string{"manual", "legacy", "plain", "a&b"} {
		if !HasAnchor(content, id) {
			t.Errorf("missing anchor %q", id)
		}
	}
	for _, id := range []string{"", "missing", "man", "MANUAL", "comment", "data", "quoted", "example", "link", "other"} {
		if HasAnchor(content, id) {
			t.Errorf("unexpected anchor %q", id)
		}
	}
}

func TestRewriteGlossaryLinks(t *testing.T) {
	const keep = `<a href="#glossary-title">Top</a><a href='#glossary-%E4%B8%AD'>Local</a><h2 id="glossary-中">Heading</h2>` +
		`<a href="#glossary-api" data-mdpress-target="other#glossary-api">Other</a><code><a href="#glossary-api">Sample</a></code>`
	const terms = `<a href="#glossary-title" class="link glossary-term">Title</a><a href="#glossary-api">API</a>`
	for page, want := range map[string]string{
		"../terms.html": `<a href="../terms.html#glossary-title" class="link glossary-term">Title</a><a href="../terms.html#glossary-api">API</a>`,
		"":              `<a href="#glossary-title" data-mdpress-target="glossary#glossary-title" class="link glossary-term">Title</a><a href="#glossary-api" data-mdpress-target="glossary#glossary-api">API</a>`,
	} {
		if got := RewriteGlossaryLinks(terms+keep, page, "glossary-title"); got != want+keep {
			t.Errorf("page %q:\ngot  %s\nwant %s", page, got, want+keep)
		}
	}
}

// TestRewriteLinks_PercentEncodedPaths covers chapter paths that goldmark
// percent-encodes on the way in. Before the decode step these hrefs missed the
// target map entirely and shipped as dead .md links in the site and the ePub.
func TestRewriteLinks_PercentEncodedPaths(t *testing.T) {
	targets := map[string]Target{
		"user guide/README.md": {ChapterID: "user-guide", PageFilename: "userguide/index.html"},
		"epub guide/README.md": {PageFilename: "user-guide.xhtml"},
		"第一章 guide/README.md":  {ChapterID: "guide-cjk", PageFilename: "第一章guide/index.html"},
	}

	tests := []struct {
		name        string
		mode        Mode
		html        string
		currentFile string
		want        string
	}{
		{
			name:        "site mode resolves a space encoded as %20",
			mode:        ModeSite,
			html:        `<a href="user%20guide/README.md">Guide</a>`,
			currentFile: "intro.md",
			want:        `<a href="userguide/index.html">Guide</a>`,
		},
		{
			name:        "site mode keeps the fragment on an encoded path",
			mode:        ModeSite,
			html:        `<a href="user%20guide/README.md#install">Install</a>`,
			currentFile: "intro.md",
			want:        `<a href="userguide/index.html#install">Install</a>`,
		},
		{
			name:        "epub mode resolves a space encoded as %20",
			mode:        ModeEpub,
			html:        `<a href="epub%20guide/README.md">Guide</a>`,
			currentFile: "intro.md",
			want:        `<a href="user-guide.xhtml">Guide</a>`,
		},
		{
			name:        "single mode resolves a space encoded as %20",
			mode:        ModeSingle,
			html:        `<a href="user%20guide/README.md">Guide</a>`,
			currentFile: "intro.md",
			want:        `<a href="#user-guide" data-mdpress-target="user-guide">Guide</a>`,
		},
		{
			name:        "site mode resolves a percent-encoded non-ASCII path",
			mode:        ModeSite,
			html:        `<a href="%E7%AC%AC%E4%B8%80%E7%AB%A0%20guide/README.md">CJK</a>`,
			currentFile: "intro.md",
			want:        `<a href="第一章guide/index.html">CJK</a>`,
		},
		{
			name:        "a stray percent is left alone rather than dropping the link",
			mode:        ModeSite,
			html:        `<a href="100%off.md">Sale</a>`,
			currentFile: "intro.md",
			want:        `<a href="100%off.md" data-mdpress-link="unresolved-markdown" title="Markdown link target is outside the current build graph">Sale</a>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RewriteLinks(tt.html, tt.currentFile, targets, tt.mode)
			if got != tt.want {
				t.Errorf("RewriteLinks() =\n  %q\nwant:\n  %q", got, tt.want)
			}
		})
	}
}

// TestRewriteLinks_QueryString covers "install.md?os=linux". The query used to
// defeat the .md extension check, so the href was passed through untouched and
// published as a link to a .md file that does not exist in the output.
func TestRewriteLinks_QueryString(t *testing.T) {
	targets := map[string]Target{
		"install.md": {ChapterID: "install", PageFilename: "install.html"},
		"setup.md":   {PageFilename: "install.xhtml"},
	}

	tests := []struct {
		name        string
		mode        Mode
		html        string
		currentFile string
		want        string
	}{
		{
			name:        "site mode rewrites the path and keeps the query",
			mode:        ModeSite,
			html:        `<a href="install.md?os=linux">Linux setup</a>`,
			currentFile: "README.md",
			want:        `<a href="install.html?os=linux">Linux setup</a>`,
		},
		{
			name:        "site mode keeps query and fragment in URL order",
			mode:        ModeSite,
			html:        `<a href="install.md?os=linux#step-2">Step 2</a>`,
			currentFile: "README.md",
			want:        `<a href="install.html?os=linux#step-2">Step 2</a>`,
		},
		{
			name:        "epub mode drops the query so the href names a real package document",
			mode:        ModeEpub,
			html:        `<a href="setup.md?os=linux#start">Linux setup</a>`,
			currentFile: "README.md",
			want:        `<a href="install.xhtml#start">Linux setup</a>`,
		},
		{
			name:        "single mode resolves to the chapter anchor",
			mode:        ModeSingle,
			html:        `<a href="install.md?os=linux">Linux setup</a>`,
			currentFile: "README.md",
			want:        `<a href="#install" data-mdpress-target="install">Linux setup</a>`,
		},
		{
			name:        "an unknown .md target with a query is reported as unresolved",
			mode:        ModeSite,
			html:        `<a href="nope.md?x=1">Nope</a>`,
			currentFile: "README.md",
			want:        `<a href="nope.md?x=1" data-mdpress-link="unresolved-markdown" title="Markdown link target is outside the current build graph">Nope</a>`,
		},
		{
			name:        "a query on a non-markdown link is left alone",
			mode:        ModeSite,
			html:        `<a href="assets/report.pdf?v=2">Report</a>`,
			currentFile: "README.md",
			want:        `<a href="assets/report.pdf?v=2">Report</a>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RewriteLinks(tt.html, tt.currentFile, targets, tt.mode)
			if got != tt.want {
				t.Errorf("RewriteLinks() =\n  %q\nwant:\n  %q", got, tt.want)
			}
		})
	}
}

func TestUnlinkUnresolved(t *testing.T) {
	in := `<p>See <a href="a.md">A</a>, <a href="missing.md"><em>Missing</em></a> and <a href="https://example.com">web</a>.</p>` +
		`<pre><code>&lt;a href="missing.md"` + unresolvedMarker + `&gt;</code></pre>`
	marked := RewriteLinks(in, "intro.md", map[string]Target{"a.md": {PageFilename: "ch001.xhtml"}}, ModeEpub)
	got := UnlinkUnresolved(marked)
	want := `<p>See <a href="ch001.xhtml">A</a>, <span><em>Missing</em></span> and <a href="https://example.com">web</a>.</p>` +
		`<pre><code>&lt;a href="missing.md"` + unresolvedMarker + `&gt;</code></pre>`
	if got != want {
		t.Errorf("UnlinkUnresolved =\n%s\nwant\n%s", got, want)
	}
	if plain := `<p><a href="x.html">x</a></p>`; UnlinkUnresolved(plain) != plain {
		t.Error("a document without unresolved links changed")
	}
}
