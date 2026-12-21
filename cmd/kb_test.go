package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeasy/mdpress/internal/kb"
)

func TestKBSubcommandsJSON(t *testing.T) {
	root := t.TempDir()
	sourcesDir := filepath.Join(root, ".mdpress", "knowledge", "sources")
	conceptsDir := filepath.Join(root, ".mdpress", "knowledge", "concepts")
	if err := os.MkdirAll(sourcesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(conceptsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	card := "---\nid: \"c1\"\npaths: [\"a.md\"]\ntitle: \"Attention Notes\"\ntype: \"论文\"\ntags: [\"Transformer\"]\nextraction: \"ok\"\n---\n\n- Self-attention mechanism [1](../../a.md#top)\n"
	concept := "---\nslug: \"transformer-123456\"\nname: \"Transformer\"\nsources: [\"c1\"]\n---\n\n- **Attention Notes**: Core model [1.1](../../a.md#top)\n"
	if err := os.WriteFile(filepath.Join(sourcesDir, "c1.md"), []byte(card), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(conceptsDir, "transformer-123456.md"), []byte(concept), 0o600); err != nil {
		t.Fatal(err)
	}

	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		rootCmd.SetOut(&out)
		rootCmd.SetErr(&out)
		rootCmd.SetArgs(args)
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("mdpress %v failed: %v\noutput: %s", args, err, out.String())
		}
		return out.String()
	}

	// Reset persistent flags after test.
	defer func() {
		kbJSONFlag = false
		kbSearchLimit = 8
		kbSourcesLimit = 0
		kbFullFlag = false
		kbTagFlag = ""
		kbTypeFlag = ""
		kbSinceFlag = ""
		kbUntilFlag = ""
	}()

	searchOut := run("kb", "search", root, "Transformer", "--json", "--limit", "4")
	var hits []kb.SearchResult
	if err := json.Unmarshal([]byte(searchOut), &hits); err != nil || len(hits) == 0 {
		t.Fatalf("unexpected kb search json: err=%v out=%s", err, searchOut)
	}

	conceptOut := run("kb", "concept", root, "Transformer", "--json")
	var page kb.ConceptPage
	if err := json.Unmarshal([]byte(conceptOut), &page); err != nil || page.Name != "Transformer" {
		t.Fatalf("unexpected kb concept json: err=%v out=%s", err, conceptOut)
	}

	sourcesOut := run("kb", "sources", root, "--tag", "Transformer", "--json")
	var cards []kb.SourceCard
	if err := json.Unmarshal([]byte(sourcesOut), &cards); err != nil || len(cards) != 1 {
		t.Fatalf("unexpected kb sources json: err=%v out=%s", err, sourcesOut)
	}

	statusOut := run("kb", "status", root, "--json")
	var status kb.StatusReport
	if err := json.Unmarshal([]byte(statusOut), &status); err != nil || status.SourceCards != 1 || status.Concepts != 1 {
		t.Fatalf("unexpected kb status json: err=%v out=%s", err, statusOut)
	}

	pathOut := run("kb", "path", root, "Transformer", "Transformer", "--json")
	var pathRes kb.PathResult
	if err := json.Unmarshal([]byte(pathOut), &pathRes); err != nil || !pathRes.Found || pathRes.Hops != 0 {
		t.Fatalf("unexpected kb path json: err=%v out=%s", err, pathOut)
	}
}

func TestKBIndexCLI(t *testing.T) {
	t.Setenv("MDPRESS_CACHE_DIR", t.TempDir())
	t.Setenv("MDPRESS_DISABLE_CACHE", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("# Test\nEvergreen \x1b[31m"), 0600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	oldOut, oldErr := rootCmd.OutOrStdout(), rootCmd.ErrOrStderr()
	rootCmd.SetOut(&output)
	rootCmd.SetErr(&output)
	t.Cleanup(func() {
		rootCmd.SetOut(oldOut)
		rootCmd.SetErr(oldErr)
		rootCmd.SetArgs(nil)
		kbOpen, kbJSONFlag = false, false
		kbModel = ""
	})
	run := func(args ...string) error {
		output.Reset()
		rootCmd.SetArgs(append([]string{"kb"}, args...))
		return rootCmd.Execute()
	}
	if err := run("index", dir, "--json"); err != nil {
		t.Fatal(err)
	}
	var r kb.IndexReport
	if err := json.Unmarshal(output.Bytes(), &r); err != nil || r.Documents != 1 {
		t.Fatalf("%s: %v", output.String(), err)
	}
	if err := run("search", dir, "evergreen", "--json=false"); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(output.Bytes(), []byte("\x1b")) || !bytes.Contains(output.Bytes(), []byte("Evergreen \\x1b")) {
		t.Fatalf("%q", output.String())
	}
	if err := run("ask", dir, "evergreen"); err == nil {
		t.Fatal("missing model accepted")
	}
	if err := run("index", dir, "--open", "--json"); err == nil {
		t.Fatal("conflicting flags accepted")
	}
}

func TestKBFolderAndText(t *testing.T) {
	dir := t.TempDir()
	if folder, text, err := kbFolderAndText([]string{dir, "spring", "violet"}, "a phrase"); err != nil || folder != dir || text != "spring violet" {
		t.Errorf("folder and words: got %q, %q, %v", folder, text, err)
	}
	if folder, text, err := kbFolderAndText([]string{"spring violet"}, "a phrase"); err != nil || folder != "." || text != "spring violet" {
		t.Errorf("words alone should search the current folder: got %q, %q, %v", folder, text, err)
	}
	// A folder alone means the words were forgotten, not a search for its name.
	if _, _, err := kbFolderAndText([]string{dir}, "a phrase"); err == nil || !strings.Contains(err.Error(), "a phrase") {
		t.Errorf("a folder alone should ask for the phrase, got %v", err)
	}
	if kbFolder(nil) != "." || kbFolder([]string{dir}) != dir {
		t.Error("kbFolder should default to the current folder")
	}
}

// Without a folder the subcommands read the current one, and a folder given
// alone is reported as a missing phrase rather than searched for.
func TestKBSubcommandsUseCurrentFolder(t *testing.T) {
	root := t.TempDir()
	concepts := filepath.Join(root, ".mdpress", "knowledge", "concepts")
	if err := os.MkdirAll(concepts, 0o755); err != nil {
		t.Fatal(err)
	}
	page := "---\nslug: \"transformer-123456\"\nname: \"Transformer\"\nsources: [\"c1\"]\n---\n\nCore model\n"
	if err := os.WriteFile(filepath.Join(concepts, "transformer-123456.md"), []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	var out bytes.Buffer
	oldOut, oldErr := rootCmd.OutOrStdout(), rootCmd.ErrOrStderr()
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)
	t.Cleanup(func() {
		rootCmd.SetOut(oldOut)
		rootCmd.SetErr(oldErr)
		rootCmd.SetArgs(nil)
		kbModel, kbJSONFlag = "", false
	})
	run := func(args ...string) error {
		out.Reset()
		rootCmd.SetArgs(append([]string{"kb"}, args...))
		return rootCmd.Execute()
	}

	if err := run("path", "Transformer", "Transformer", "--json=false"); err != nil || !strings.Contains(out.String(), "same concept") {
		t.Errorf("kb path in the current folder: %v, %q", err, out.String())
	}
	if err := run("concept", "Transformer", "--json=false"); err != nil || !strings.Contains(out.String(), "Core model") {
		t.Errorf("kb concept in the current folder: %v, %q", err, out.String())
	}
	for missing, args := range map[string][]string{
		"a search phrase": {"search", root},
		"a concept name":  {"concept", root},
		"a question":      {"ask", root, "--model", "none"},
	} {
		if err := run(args...); err == nil || !strings.Contains(err.Error(), missing) {
			t.Errorf("kb %s without %s: %v", args[0], missing, err)
		}
	}
}
