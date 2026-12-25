package ingest

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

var skipTags = map[string]struct{}{
	"script": {}, "style": {}, "noscript": {}, "svg": {}, "iframe": {},
	"nav": {}, "footer": {}, "aside": {}, "form": {}, "button": {},
	"input": {}, "select": {}, "textarea": {}, "canvas": {},
}

// ParsePage 从 HTML 抽出标题和 Markdown 正文，并在文末附上原文链接。
func ParsePage(page Page) (Parsed, error) {
	doc, err := html.Parse(strings.NewReader(page.HTML))
	if err != nil {
		return Parsed{}, fmt.Errorf("%w: 无法解析 HTML", ErrEmptyContent)
	}

	root := findContentRoot(doc)
	title := extractTitle(doc, root)
	body := strings.TrimSpace(renderMarkdown(root, page.URL))
	body = collapseBlankLines(body)
	if title == "" {
		title = fallbackTitle(page.URL)
	}
	if body == "" {
		return Parsed{}, fmt.Errorf("%w: 页面没有可读正文", ErrEmptyContent)
	}

	var b strings.Builder
	b.WriteString(body)
	if page.URL != "" {
		b.WriteString("\n\n> 原文：[")
		b.WriteString(escapeMarkdownText(title))
		b.WriteString("](")
		b.WriteString(page.URL)
		b.WriteString(")\n")
	}
	return Parsed{Title: clipTitle(title), Content: b.String(), SourceURL: page.URL}, nil
}

func findContentRoot(doc *html.Node) *html.Node {
	if n := findElement(doc, func(n *html.Node) bool { return n.Data == "article" }); n != nil {
		return n
	}
	if n := findElement(doc, func(n *html.Node) bool { return n.Data == "main" }); n != nil {
		return n
	}
	if n := findElement(doc, func(n *html.Node) bool {
		return attr(n, "role") == "main"
	}); n != nil {
		return n
	}
	if n := findElement(doc, func(n *html.Node) bool { return n.Data == "body" }); n != nil {
		return n
	}
	return doc
}

func extractTitle(doc, root *html.Node) string {
	if root != nil {
		if h1 := findElement(root, func(n *html.Node) bool { return n.Data == "h1" }); h1 != nil {
			if text := strings.TrimSpace(textContent(h1)); text != "" {
				return text
			}
		}
	}
	if og := metaContent(doc, "property", "og:title"); og != "" {
		return og
	}
	if title := findElement(doc, func(n *html.Node) bool { return n.Data == "title" }); title != nil {
		if text := strings.TrimSpace(textContent(title)); text != "" {
			return text
		}
	}
	if h1 := findElement(doc, func(n *html.Node) bool { return n.Data == "h1" }); h1 != nil {
		return strings.TrimSpace(textContent(h1))
	}
	return ""
}

func fallbackTitle(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Hostname() == "" {
		return "采集文章"
	}
	return parsed.Hostname()
}

func clipTitle(title string) string {
	title = strings.Join(strings.Fields(title), " ")
	runes := []rune(title)
	if len(runes) <= 500 {
		return title
	}
	return string(runes[:500])
}

func renderMarkdown(n *html.Node, baseURL string) string {
	var b strings.Builder
	renderNode(&b, n, baseURL, listContext{})
	return b.String()
}

type listContext struct {
	ordered bool
	index   int
	depth   int
}

func renderNode(b *strings.Builder, n *html.Node, baseURL string, list listContext) {
	if n == nil {
		return
	}
	if n.Type == html.TextNode {
		b.WriteString(collapseSpace(n.Data))
		return
	}
	if n.Type != html.ElementNode && n.Type != html.DocumentNode {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			renderNode(b, c, baseURL, list)
		}
		return
	}
	if n.Type == html.ElementNode {
		if _, skip := skipTags[n.Data]; skip {
			return
		}
	}

	switch n.Data {
	case "h1", "h2", "h3", "h4", "h5", "h6":
		level := int(n.Data[1] - '0')
		b.WriteString("\n\n")
		b.WriteString(strings.Repeat("#", level))
		b.WriteString(" ")
		b.WriteString(strings.TrimSpace(inlineText(n, baseURL)))
		b.WriteString("\n\n")
	case "p", "section", "div", "article", "main", "header", "figure", "figcaption":
		inner := strings.TrimSpace(renderChildren(n, baseURL, list))
		if inner == "" {
			return
		}
		if n.Data == "p" || n.Data == "figcaption" {
			b.WriteString("\n\n")
			b.WriteString(inner)
			b.WriteString("\n\n")
			return
		}
		b.WriteString(inner)
	case "br":
		b.WriteString("\n")
	case "hr":
		b.WriteString("\n\n---\n\n")
	case "blockquote":
		inner := strings.TrimSpace(renderChildren(n, baseURL, list))
		if inner == "" {
			return
		}
		b.WriteString("\n\n")
		for _, line := range strings.Split(inner, "\n") {
			b.WriteString("> ")
			b.WriteString(line)
			b.WriteString("\n")
		}
		b.WriteString("\n")
	case "pre":
		code := strings.TrimRight(textContent(n), "\n")
		b.WriteString("\n\n```\n")
		b.WriteString(code)
		b.WriteString("\n```\n\n")
	case "code":
		if n.Parent != nil && n.Parent.Data == "pre" {
			b.WriteString(textContent(n))
			return
		}
		b.WriteString("`")
		b.WriteString(strings.TrimSpace(textContent(n)))
		b.WriteString("`")
	case "ul", "ol":
		b.WriteString("\n\n")
		next := listContext{ordered: n.Data == "ol", index: 1, depth: list.depth + 1}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && c.Data == "li" {
				renderNode(b, c, baseURL, next)
				next.index++
			}
		}
		b.WriteString("\n")
	case "li":
		indent := strings.Repeat("  ", max(list.depth-1, 0))
		b.WriteString(indent)
		if list.ordered {
			fmt.Fprintf(b, "%d. ", list.index)
		} else {
			b.WriteString("- ")
		}
		item := strings.TrimSpace(renderChildren(n, baseURL, list))
		item = strings.ReplaceAll(item, "\n\n", "\n")
		b.WriteString(item)
		b.WriteString("\n")
	case "a":
		text := strings.TrimSpace(inlineText(n, baseURL))
		href := resolveURL(baseURL, attr(n, "href"))
		if href == "" {
			b.WriteString(text)
			return
		}
		if text == "" {
			text = href
		}
		b.WriteString("[")
		b.WriteString(escapeMarkdownText(text))
		b.WriteString("](")
		b.WriteString(href)
		b.WriteString(")")
	case "img":
		src := resolveURL(baseURL, attr(n, "src"))
		if src == "" {
			return
		}
		alt := strings.TrimSpace(attr(n, "alt"))
		b.WriteString("![")
		b.WriteString(escapeMarkdownText(alt))
		b.WriteString("](")
		b.WriteString(src)
		b.WriteString(")")
	case "strong", "b":
		b.WriteString("**")
		b.WriteString(strings.TrimSpace(inlineText(n, baseURL)))
		b.WriteString("**")
	case "em", "i":
		b.WriteString("*")
		b.WriteString(strings.TrimSpace(inlineText(n, baseURL)))
		b.WriteString("*")
	case "table":
		b.WriteString("\n\n")
		b.WriteString(renderTable(n, baseURL))
		b.WriteString("\n\n")
	default:
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			renderNode(b, c, baseURL, list)
		}
	}
}

func renderChildren(n *html.Node, baseURL string, list listContext) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		renderNode(&b, c, baseURL, list)
	}
	return b.String()
}

func inlineText(n *html.Node, baseURL string) string {
	return strings.TrimSpace(renderChildren(n, baseURL, listContext{}))
}

func renderTable(table *html.Node, baseURL string) string {
	var rows [][]string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "tr" {
			var cells []string
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.ElementNode && (c.Data == "td" || c.Data == "th") {
					cells = append(cells, strings.TrimSpace(inlineText(c, baseURL)))
				}
			}
			if len(cells) > 0 {
				rows = append(rows, cells)
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(table)
	if len(rows) == 0 {
		return ""
	}
	width := 0
	for _, row := range rows {
		if len(row) > width {
			width = len(row)
		}
	}
	var b strings.Builder
	writeRow := func(row []string) {
		b.WriteString("|")
		for i := 0; i < width; i++ {
			cell := ""
			if i < len(row) {
				cell = row[i]
			}
			b.WriteString(" ")
			b.WriteString(cell)
			b.WriteString(" |")
		}
		b.WriteString("\n")
	}
	writeRow(rows[0])
	b.WriteString("|")
	for i := 0; i < width; i++ {
		b.WriteString(" --- |")
	}
	b.WriteString("\n")
	for _, row := range rows[1:] {
		writeRow(row)
	}
	return strings.TrimSpace(b.String())
}

func findElement(n *html.Node, match func(*html.Node) bool) *html.Node {
	if n == nil {
		return nil
	}
	if n.Type == html.ElementNode && match(n) {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findElement(c, match); found != nil {
			return found
		}
	}
	return nil
}

func metaContent(doc *html.Node, key, value string) string {
	var found string
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if found != "" || n == nil {
			return
		}
		if n.Type == html.ElementNode && n.Data == "meta" && strings.EqualFold(attr(n, key), value) {
			found = strings.TrimSpace(attr(n, "content"))
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return found
}

func attr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, name) {
			return a.Val
		}
	}
	return ""
}

func textContent(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.TextNode {
			b.WriteString(node.Data)
			return
		}
		if node.Type == html.ElementNode {
			if _, skip := skipTags[node.Data]; skip {
				return
			}
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

func resolveURL(base, href string) string {
	href = strings.TrimSpace(href)
	if href == "" || strings.HasPrefix(href, "javascript:") || strings.HasPrefix(href, "data:") {
		return ""
	}
	parsed, err := url.Parse(href)
	if err != nil {
		return ""
	}
	if parsed.IsAbs() {
		return parsed.String()
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return href
	}
	return baseURL.ResolveReference(parsed).String()
}

func collapseSpace(value string) string {
	if value == "" {
		return ""
	}
	var b strings.Builder
	prevSpace := false
	for _, r := range value {
		if unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		b.WriteRune(r)
		prevSpace = false
	}
	return b.String()
}

func collapseBlankLines(value string) string {
	lines := strings.Split(value, "\n")
	out := make([]string, 0, len(lines))
	blank := 0
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			blank++
			if blank <= 1 {
				out = append(out, "")
			}
			continue
		}
		blank = 0
		out = append(out, strings.TrimRight(line, " "))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func escapeMarkdownText(value string) string {
	replacer := strings.NewReplacer("[", "\\[", "]", "\\]")
	return replacer.Replace(value)
}
