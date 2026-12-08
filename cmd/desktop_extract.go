package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/spf13/cobra"
	"golang.org/x/net/html"

	"github.com/yeasy/mdpress/internal/htmlmd"
)

const (
	maxDesktopExtractHTMLBytes  = 32 << 20
	maxDesktopExtractInputBytes = 16 << 20
)

var desktopExtractCmd = &cobra.Command{
	Use:    "desktop-extract",
	Hidden: true,
	Args:   cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runDesktopExtract(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout())
	},
}

type desktopExtractRequest struct {
	Items []desktopExtractItem `json:"items"`
}

type desktopExtractItem struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Output string `json:"output"`
	Kind   string `json:"kind"` // "epub" or "html"
}

type desktopExtractResponse struct {
	Results []desktopExtractResult `json:"results"`
}

type desktopExtractResult struct {
	ID       string `json:"id"`
	Title    string `json:"title,omitempty"`
	Language string `json:"language,omitempty"`
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
}

func runDesktopExtract(ctx context.Context, in io.Reader, out io.Writer) error {
	raw, err := io.ReadAll(io.LimitReader(in, maxDesktopExtractInputBytes+1))
	if err != nil {
		return fmt.Errorf("read request: %w", err)
	}
	if len(raw) > maxDesktopExtractInputBytes {
		return errors.New("extract batch request exceeds size limit")
	}

	var req desktopExtractRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return fmt.Errorf("decode request: %w", err)
	}

	results := make([]desktopExtractResult, len(req.Items))
	if len(req.Items) > 0 {
		workers := min(max(runtime.NumCPU(), 1), 4, len(req.Items))
		jobs := make(chan int, len(req.Items))
		for i := range req.Items {
			jobs <- i
		}
		close(jobs)

		var wg sync.WaitGroup
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				for idx := range jobs {
					results[idx] = extractDesktopItem(ctx, req.Items[idx])
				}
			}()
		}
		wg.Wait()
	}

	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	return enc.Encode(desktopExtractResponse{Results: results})
}

func extractDesktopItem(ctx context.Context, item desktopExtractItem) desktopExtractResult {
	res := desktopExtractResult{ID: item.ID}
	if err := ctx.Err(); err != nil {
		res.Error = err.Error()
		return res
	}
	if strings.TrimSpace(item.Source) == "" || strings.TrimSpace(item.Output) == "" {
		res.Error = "source and output paths are required"
		return res
	}

	kind := strings.ToLower(strings.TrimSpace(item.Kind))
	if kind == "" {
		switch strings.ToLower(filepath.Ext(item.Source)) {
		case ".epub":
			kind = "epub"
		case ".html", ".htm", ".xhtml":
			kind = "html"
		}
	}

	var markdown, title, language string
	var err error
	switch kind {
	case "epub":
		markdown, title, language, err = extractEPUBToMarkdown(ctx, item.Source)
	case "html":
		markdown, title, language, err = extractHTMLToMarkdown(item.Source)
	default:
		err = fmt.Errorf("unsupported extract kind %q", item.Kind)
	}
	if err != nil {
		res.Error = err.Error()
		return res
	}

	if err := writeAtomicMarkdown(item.Output, markdown); err != nil {
		res.Error = err.Error()
		return res
	}
	res.Title = title
	res.Language = language
	res.OK = true
	return res
}

func extractEPUBToMarkdown(ctx context.Context, source string) (string, string, string, error) {
	input, _, members, err := openEPUBArchive(source)
	if err != nil {
		return "", "", "", fmt.Errorf("could not open %s: %w", source, err)
	}
	defer input.Close()

	described, err := describeDesktopEPUB(members)
	if err != nil {
		return "", "", "", fmt.Errorf("could not read %s: %w", source, err)
	}

	var parts []string
	for _, entry := range described.Chapters {
		if err := ctx.Err(); err != nil {
			return "", "", "", err
		}
		data, err := readEPUBMember(members[entry.Path], maxEPUBFile)
		if err != nil {
			return "", "", "", fmt.Errorf("could not read chapter %s: %w", entry.Path, err)
		}
		doc, err := html.Parse(htmlText(data, "application/xhtml+xml"))
		if err != nil {
			return "", "", "", fmt.Errorf("could not parse chapter %s: %w", entry.Path, err)
		}
		body := epubBody(doc)
		if len(parts) == 0 && described.Cover != "" && (strings.TrimSpace(htmlmd.TextContent(body)) == "" ||
			strings.Contains(strings.ToLower(path.Base(entry.Path)), "cover")) {
			continue
		}

		chapterTitle := strings.TrimSpace(entry.Title)
		if chapterTitle == "" {
			chapterTitle = htmlmd.FirstHeading(body)
		}
		lowest, _ := htmlmd.HeadingRange(body)
		headingShift := 0
		if lowest > 0 && lowest < 2 {
			headingShift = 2 - lowest
		}
		md := strings.TrimSpace(htmlmd.Convert(body, htmlmd.Options{
			HeadingShift: headingShift,
		}))
		if md == "" {
			continue
		}
		if chapterTitle != "" && !strings.HasPrefix(md, "# ") && !strings.HasPrefix(md, "## ") {
			md = "# " + chapterTitle + "\n\n" + md
		}
		parts = append(parts, md)
	}

	if len(parts) == 0 {
		return "", "", "", fmt.Errorf("%s has no chapters with text", source)
	}

	title := strings.TrimSpace(described.Title)
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(source), filepath.Ext(source))
	}
	return strings.Join(parts, "\n\n") + "\n", title, strings.TrimSpace(described.Language), nil
}

func extractHTMLToMarkdown(source string) (string, string, string, error) {
	info, err := os.Lstat(source)
	if err != nil {
		return "", "", "", err
	}
	if !info.Mode().IsRegular() {
		return "", "", "", errors.New("HTML source must be a regular file")
	}
	if info.Size() > maxDesktopExtractHTMLBytes {
		return "", "", "", errors.New("HTML file exceeds the 32 MB limit")
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return "", "", "", err
	}

	doc, err := html.Parse(htmlText(data, "text/html"))
	if err != nil {
		return "", "", "", fmt.Errorf("could not parse HTML: %w", err)
	}
	meta := htmlmd.ReadMetadata(doc)
	content := htmlmd.Article(doc)
	if content == nil {
		return "", "", "", errors.New("HTML document has no readable content")
	}

	title := strings.TrimSpace(meta.Title)
	if title == "" {
		title = strings.TrimSpace(htmlmd.FirstHeading(content))
	}
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(source), filepath.Ext(source))
	}

	md := strings.TrimSpace(htmlmd.Convert(content, htmlmd.Options{}))
	if md == "" {
		return "", "", "", errors.New("HTML document has no extractable text")
	}
	if title != "" && !strings.HasPrefix(md, "# ") {
		md = "# " + title + "\n\n" + md
	}
	return md + "\n", title, strings.TrimSpace(meta.Language), nil
}

func writeAtomicMarkdown(outputPath string, content string) error {
	dir := filepath.Dir(outputPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mdpress-extract-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := io.WriteString(tmp, content); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, outputPath); err != nil {
		return err
	}
	committed = true
	return nil
}
