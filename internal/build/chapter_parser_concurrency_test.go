package build

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/yeasy/mdpress/internal/config"
)

// TestSharedChapterParserIsConcurrencySafe parses a varied set of chapters
// through one shared ChapterParser from many goroutines and checks every
// result against a sequential parse. Run with -race it also catches shared
// mutable state anywhere in the parser stack — goldmark, its extensions, the
// highlighter or mdpress's own transformers.
func TestSharedChapterParserIsConcurrencySafe(t *testing.T) {
	t.Setenv("MDPRESS_DISABLE_CACHE", "1")
	dir := t.TempDir()
	bodies := []string{
		"# Setup {#custom}\n\n## Install\n\n## Install\n\nText with a footnote[^1].\n\n[^1]: The note.\n",
		"# 数学\n\n## 能量 $E=mc^2$ 公式\n\n$$\\int_0^1 x\\,dx$$\n\n- [x] done\n- [ ] todo\n",
		"# Code\n\n```go\nfunc main() { fmt.Println(\"hi\") }\n```\n\n```python {hl_lines=[1]}\nprint(1)\n```\n",
		"# Tables\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n~~gone~~ https://example.com\n",
		"# Alerts\n\n> [!NOTE]\n> Careful.\n\n```mermaid\ngraph TD; A-->B\n```\n",
	}
	cfg := &config.BookConfig{}
	cfg.SetBaseDir(dir)
	var paths []string
	for i, body := range bodies {
		path := filepath.Join(dir, fmt.Sprintf("ch%d.md", i))
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}

	want := make([]*chapterDocument, len(paths))
	sequential := NewChapterParser(cfg, nil, nil)
	for i, path := range paths {
		doc, err := sequential.Load(path, path)
		if err != nil {
			t.Fatalf("sequential parse of %s: %v", path, err)
		}
		want[i] = doc
	}

	shared := NewChapterParser(cfg, nil, nil)
	const rounds = 8
	var wg sync.WaitGroup
	errs := make(chan error, rounds*len(paths))
	for range rounds {
		for i, path := range paths {
			wg.Add(1)
			go func() {
				defer wg.Done()
				doc, err := shared.Load(path, path)
				if err != nil {
					errs <- err
					return
				}
				if !reflect.DeepEqual(doc, want[i]) {
					errs <- fmt.Errorf("%s: concurrent parse differs from sequential parse", path)
				}
			}()
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
