package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // Register the decoder for the poster frame.
	"image/jpeg"
	"image/png"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/yeasy/mdpress/internal/config"
	"github.com/yeasy/mdpress/internal/linkrewrite"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const (
	maxShareImageInput  = 8 << 20
	maxShareImageOutput = 12 << 20
	maxShareImagePixels = 12_000_000
	maxShareImageTotal  = 48 << 20
)

type shareChapterRenderer struct {
	chapters map[string]linkrewrite.Target
	root     *os.Root
	output   string
	bySource map[string]string
	written  map[string]bool
	size     int
}

func newShareChapterRenderer(root *os.Root, output string, chapters map[string]linkrewrite.Target) *shareChapterRenderer {
	return &shareChapterRenderer{
		root: root, output: output, chapters: chapters, bySource: make(map[string]string), written: make(map[string]bool),
	}
}

func (c *shareChapterRenderer) filterContent(content, source string) (string, error) {
	nodes, err := html.ParseFragment(strings.NewReader(content), &html.Node{
		Type: html.ElementNode, DataAtom: atom.Div, Data: "div",
	})
	if err != nil {
		return "", err
	}
	var result strings.Builder
	for _, node := range nodes {
		err := c.filterNode(node, source)
		if err != nil {
			return "", err
		}
		if node.Type != html.CommentNode {
			if err := html.Render(&result, node); err != nil {
				return "", err
			}
		}
	}
	return result.String(), nil
}

func (c *shareChapterRenderer) filterNode(node *html.Node, source string) error {
	if node.Type != html.ElementNode {
		return nil
	}
	switch node.DataAtom {
	case atom.A, atom.Blockquote, atom.Br, atom.Code, atom.Dd, atom.Del, atom.Div, atom.Dl, atom.Dt,
		atom.Em, atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Hr, atom.Img, atom.Input,
		atom.Li, atom.Ol, atom.P, atom.Pre, atom.S, atom.Section, atom.Span, atom.Strong, atom.Sub,
		atom.Sup, atom.Table, atom.Tbody, atom.Td, atom.Th, atom.Thead, atom.Tr, atom.Ul:
		// Limit even Markdown parser output to passive reader elements.
	default:
		discardShareNode(node)
		return nil
	}
	if node.Namespace != "" {
		discardShareNode(node)
		return nil
	}

	oldAttrs := node.Attr
	node.Attr = nil
	if node.DataAtom == atom.Img {
		return c.filterImage(node, source, oldAttrs)
	}
	if node.DataAtom == atom.Input {
		node.Attr = []html.Attribute{{Key: "type", Val: "checkbox"}, {Key: "disabled"}}
	}
	for _, attr := range oldAttrs {
		if attr.Namespace != "" {
			continue
		}
		switch attr.Key {
		case "id", "class", "title":
			node.Attr = append(node.Attr, attr)
		case "href":
			if node.DataAtom == atom.A {
				if href := c.allowedShareHref(source, attr.Val); href != "" {
					node.Attr = append(node.Attr, html.Attribute{Key: "href", Val: href})
				}
			}
		case "start":
			if node.DataAtom == atom.Ol {
				node.Attr = append(node.Attr, attr)
			}
		case "checked":
			if node.DataAtom == atom.Input {
				node.Attr = append(node.Attr, html.Attribute{Key: "checked"})
			}
		case "style":
			if (node.DataAtom == atom.Th || node.DataAtom == atom.Td) && allowedShareTableStyle(attr.Val) {
				node.Attr = append(node.Attr, attr)
			}
		}
	}
	for child := node.FirstChild; child != nil; {
		next := child.NextSibling
		if err := c.filterNode(child, source); err != nil {
			return err
		}
		if child.Type == html.CommentNode {
			node.RemoveChild(child)
		}
		child = next
	}
	return nil
}

func discardShareNode(node *html.Node) {
	for node.FirstChild != nil {
		node.RemoveChild(node.FirstChild)
	}
	node.Type, node.DataAtom, node.Data, node.Attr = html.CommentNode, 0, "", nil
}

func (c *shareChapterRenderer) allowedShareHref(source, raw string) string {
	ref, err := url.Parse(raw)
	if err != nil || ref.Scheme != "" || ref.Host != "" || ref.User != nil || ref.Opaque != "" {
		return ""
	}
	if ref.Path == "" {
		if ref.Fragment == "" {
			return ""
		}
		return (&url.URL{Fragment: ref.Fragment}).String()
	}
	destination := shareLinkedPath(source, ref.Path)
	chapter, included := c.chapters[linkrewrite.NormalizePath(destination)]
	if !included {
		return ""
	}
	return (&url.URL{Path: chapter.PageFilename, Fragment: ref.Fragment}).String()
}

func shareLinkedPath(source, destination string) string {
	if destination == "" || strings.HasPrefix(destination, "/") || strings.ContainsAny(destination, "\\\x00") {
		return ""
	}
	name := path.Join(path.Dir(source), destination)
	if !fs.ValidPath(name) {
		return ""
	}
	return name
}

func allowedShareTableStyle(value string) bool {
	switch strings.TrimSuffix(strings.ReplaceAll(value, " ", ""), ";") {
	case "text-align:left", "text-align:right", "text-align:center":
		return true
	default:
		return false
	}
}

func (c *shareChapterRenderer) filterImage(node *html.Node, source string, original []html.Attribute) error {
	var ref, alt string
	for _, attr := range original {
		if attr.Namespace != "" {
			continue
		}
		switch attr.Key {
		case "src":
			ref = attr.Val
		case "alt":
			alt = attr.Val
		}
	}
	name, err := c.publishImage(source, ref)
	if err != nil {
		return err
	}
	if name == "" {
		if alt == "" {
			discardShareNode(node)
		} else {
			node.Type, node.DataAtom, node.Data = html.TextNode, 0, alt
		}
		return nil
	}
	node.Attr = []html.Attribute{{Key: "src", Val: name}, {Key: "alt", Val: alt}, {Key: "loading", Val: "lazy"}}
	return nil
}

func (c *shareChapterRenderer) publishImage(source, raw string) (string, error) {
	ref, err := url.Parse(raw)
	if err != nil || ref.Scheme != "" || ref.Host != "" || ref.User != nil || ref.Opaque != "" {
		return "", nil
	}
	shared, found, err := c.publishImageFile(shareLinkedPath(source, ref.Path))
	if err != nil || found {
		return shared, err
	}
	// Not beside the chapter: some books write image paths from their root.
	shared, _, err = c.publishImageFile(shareLinkedPath("", ref.Path))
	return shared, err
}

// publishImageFile publishes one file of the book, and reports whether there
// is one of that name. The published name is empty for a file that is not
// shared, whose alt text stays.
func (c *shareChapterRenderer) publishImageFile(name string) (shared string, found bool, err error) {
	if name == "" || containsShareHiddenPath(name, true) {
		return "", false, nil
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif":
	default:
		return "", true, nil
	}
	if shared, ok := c.bySource[name]; ok {
		return shared, true, nil
	}
	data, err := config.ReadShareFile(c.root, name, maxShareImageInput)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", false, nil
		}
		c.bySource[name] = ""
		return "", true, nil // Keep alt text for unreadable or outside-book resources.
	}
	pixels, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || pixels.Width < 1 || pixels.Height < 1 || pixels.Width > maxShareImagePixels/pixels.Height ||
		(format != "png" && format != "jpeg" && format != "gif") {
		c.bySource[name] = ""
		return "", true, nil
	}
	picture, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		c.bySource[name] = ""
		return "", true, nil
	}
	var encoded bytes.Buffer
	ext := ".png"
	if format == "jpeg" {
		ext = ".jpg"
		err = jpeg.Encode(&encoded, picture, &jpeg.Options{Quality: 90})
	} else {
		err = png.Encode(&encoded, picture)
	}
	if err != nil || encoded.Len() > maxShareImageOutput {
		c.bySource[name] = ""
		return "", true, nil
	}
	sum := sha256.Sum256(encoded.Bytes())
	shared = "assets/img-" + hex.EncodeToString(sum[:8]) + ext
	if !c.written[shared] {
		if c.size+encoded.Len() > maxShareImageTotal {
			return "", true, fmt.Errorf("the book has too many large images to share")
		}
		path := filepath.Join(c.output, filepath.FromSlash(shared))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return "", true, err
		}
		if err := os.WriteFile(path, encoded.Bytes(), 0o600); err != nil {
			return "", true, err
		}
		c.size += encoded.Len()
		c.written[shared] = true
	}
	c.bySource[name] = shared
	return shared, true, nil
}

func containsShareHiddenPath(name string, gitBookAssets bool) bool {
	parts := strings.Split(name, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, ".") {
			if gitBookAssets && part == ".gitbook" && i+1 < len(parts) && parts[i+1] == "assets" {
				continue
			}
			return true
		}
	}
	return false
}
