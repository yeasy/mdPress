package cmd

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// commandsWithoutPage are top-level commands that need no page of their own
// under docs/commands. Keep this list short: a new command belongs here only
// when the COMMANDS.md table fully describes it.
var commandsWithoutPage = map[string]string{
	"help":    "cobra's built-in help",
	"version": "one line in docs/COMMANDS.md covers it",
}

// Every user-facing command has an English and a Chinese page, and both
// command indexes link to them. `mdpress kb` shipped without either, which no
// other docs test could notice: they only check what the docs already say.
func TestEveryCommandHasADocsPage(t *testing.T) {
	index, err := os.ReadFile(filepath.Join("..", "docs", "COMMANDS.md"))
	if err != nil {
		t.Fatal(err)
	}
	indexZh, err := os.ReadFile(filepath.Join("..", "docs", "COMMANDS_zh.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, command := range rootCmd.Commands() {
		name := command.Name()
		if !command.IsAvailableCommand() {
			continue
		}
		if _, ok := commandsWithoutPage[name]; ok {
			continue
		}
		for _, page := range []string{name + ".md", name + "_zh.md"} {
			if _, err := os.Stat(filepath.Join("..", "docs", "commands", page)); err != nil {
				t.Errorf("`mdpress %s` has no docs/commands/%s", name, page)
			}
		}
		if !strings.Contains(string(index), "(commands/"+name+".md)") {
			t.Errorf("docs/COMMANDS.md does not link commands/%s.md", name)
		}
		if !strings.Contains(string(indexZh), "(commands/"+name+"_zh.md)") {
			t.Errorf("docs/COMMANDS_zh.md does not link commands/%s_zh.md", name)
		}
	}
}

// The minimum Go version is stated in go.mod and repeated for humans in the
// contributor and installation guides; they once said 1.26.3 while go.mod said
// 1.26.0. Each guide must name exactly the go.mod version.
func TestDocumentedGoVersionMatchesGoMod(t *testing.T) {
	gomod, err := os.ReadFile(filepath.Join("..", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	want := regexp.MustCompile(`(?m)^go (\S+)$`).FindSubmatch(gomod)
	if want == nil {
		t.Fatal("go.mod has no go directive")
	}
	mentions := regexp.MustCompile(`Go (1\.\d+(?:\.\d+)?) (?:or later|or newer|或更高版本|或更新版本)`)
	for _, file := range []string{
		"../CONTRIBUTING.md",
		"../CONTRIBUTING_zh.md",
		"../docs/manual/en/getting-started/installation.md",
		"../docs/manual/zh/getting-started/installation.md",
	} {
		data, err := os.ReadFile(file) //nolint:gosec // G304: the repo's own docs
		if err != nil {
			t.Fatal(err)
		}
		found := mentions.FindAllSubmatch(data, -1)
		if len(found) == 0 {
			t.Errorf("%s does not state the minimum Go version", file)
		}
		for _, m := range found {
			if string(m[1]) != string(want[1]) {
				t.Errorf("%s says Go %s or later, but go.mod says go %s", file, m[1], want[1])
			}
		}
	}
}
