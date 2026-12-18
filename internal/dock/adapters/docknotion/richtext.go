package docknotion

import (
	"net/url"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// Notion's limits on a rich text array (Request limits): an item's
// content and a link URL hold at most 2000 characters, an array at most
// 100 items. A reply past them goes out as several comments. Characters
// are counted as UTF-16 units (units), which Notion's JavaScript counts:
// an emoji is two, so a rune count could overrun.
const (
	maxContent = 2000
	maxItems   = 100
	maxURL     = 2000
)

// MaxComment bounds the characters (UTF-16 units) of one comment Seaport posts: longer
// replies are split at block boundaries into several comments (Notion's
// own bound, 100 items of 2000, is far past what reads as one comment).
const MaxComment = 12000

// richText is one item of a rich text array, as Notion answers it and as
// Seaport writes it (text items only; mentions and equations are read).
type richText struct {
	Type        string       `json:"type"`
	Text        *textContent `json:"text,omitempty"`
	Mention     *mention     `json:"mention,omitempty"`
	Annotations *annotations `json:"annotations,omitempty"`
	// PlainText and Href are what Notion answers (never written).
	PlainText string `json:"plain_text,omitempty"`
	Href      string `json:"href,omitempty"`
}

type textContent struct {
	Content string `json:"content"`
	Link    *link  `json:"link,omitempty"`
}

type link struct {
	URL string `json:"url"`
}

type mention struct {
	Type string `json:"type"`
	User *struct {
		ID string `json:"id"`
	} `json:"user,omitempty"`
}

type annotations struct {
	Bold          bool `json:"bold,omitempty"`
	Italic        bool `json:"italic,omitempty"`
	Strikethrough bool `json:"strikethrough,omitempty"`
	Code          bool `json:"code,omitempty"`
}

// ---- reading: a comment's rich text → Markdown ----

// readText turns a comment's rich text into the Markdown the crew reads:
// bold, italic, strikethrough, inline code and links kept; mentions as
// their names (@Ana, a page's title linked). A mention of botID (the
// dock's own connection) is dropped and reported: it called the crew.
func readText(items []richText, botID string) (md string, botMentioned bool) {
	var b strings.Builder
	for _, it := range items {
		if it.Type == "mention" && it.Mention != nil && it.Mention.Type == "user" && it.Mention.User != nil {
			if sameID(it.Mention.User.ID, botID) {
				botMentioned = true
				continue
			}
			name := strings.TrimSpace(it.PlainText)
			if name == "" {
				name = "@" + it.Mention.User.ID
			} else if !strings.HasPrefix(name, "@") {
				name = "@" + name
			}
			b.WriteString(name)
			continue
		}
		s := it.PlainText
		if s == "" && it.Text != nil {
			s = it.Text.Content
		}
		if s == "" {
			continue
		}
		href := it.Href
		if href == "" && it.Text != nil && it.Text.Link != nil {
			href = it.Text.Link.URL
		}
		b.WriteString(marked(s, it.Annotations, href))
	}
	return strings.TrimSpace(b.String()), botMentioned
}

// marked wraps s in the Markdown of its annotations and link, keeping
// its outer spaces outside the marks (" **x** ", not "** x **").
func marked(s string, a *annotations, href string) string {
	core := strings.TrimSpace(s)
	if core == "" {
		return s
	}
	lead := s[:strings.Index(s, core)]
	trail := s[len(lead)+len(core):]
	if a != nil {
		if a.Code {
			fence := "`"
			for strings.Contains(core, fence) {
				fence += "`"
			}
			if strings.HasPrefix(core, "`") || strings.HasSuffix(core, "`") {
				core = " " + core + " "
			}
			core = fence + core + fence
		}
		if a.Strikethrough {
			core = "~~" + core + "~~"
		}
		if a.Italic {
			core = "*" + core + "*"
		}
		if a.Bold {
			core = "**" + core + "**"
		}
	}
	if href != "" && safeURL(href) {
		core = "[" + core + "](" + href + ")"
	}
	return lead + core + trail
}

// safeURL: an absolute http(s) or mailto URL Notion takes as a link.
func safeURL(raw string) bool {
	if len(raw) > maxURL || strings.ContainsAny(raw, " \n\r\t()<>") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch u.Scheme {
	case "http", "https":
		return u.Host != ""
	case "mailto":
		return u.Opaque != ""
	}
	return false
}

// ---- writing: the agent's Markdown → rich text comments ----

var parser = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.Linkify)).Parser()

// toComments converts the Markdown an agent writes to the rich text of
// one or more comments. Comments render inline formatting only, so
// blocks become text: headings bold, list items "• " / "1. " lines,
// code blocks code-annotated, quotes "│ " lines, tables " | " rows,
// rules a line. Blocks stay whole in a comment unless one alone is
// past max characters.
func toComments(md string, max int) [][]richText {
	src := []byte(md)
	root := parser.Parse(text.NewReader(src))
	w := &writer{src: src}
	var blocks [][]richText
	for c := root.FirstChild(); c != nil; c = c.NextSibling() {
		blocks = append(blocks, w.block(c, "")...)
	}
	var out [][]richText
	var cur []richText
	size := 0
	flush := func() {
		if len(cur) > 0 {
			out = append(out, cur)
		}
		cur, size = nil, 0
	}
	for _, b := range blocks {
		b = cut(trimBlock(b))
		if len(b) == 0 {
			continue
		}
		n := length(b)
		sep := 0
		if len(cur) > 0 {
			sep = 2
		}
		if len(cur) > 0 && (size+sep+n > max || len(cur)+1+len(b) > maxItems) {
			flush()
			sep = 0
		}
		if sep > 0 {
			cur = appendItem(cur, plain("\n\n"))
			size += sep
		}
		for _, it := range b {
			l := units(it.Text.Content)
			if len(cur) > 0 && (size+l > max || len(cur) >= maxItems) {
				flush()
			}
			cur = appendItem(cur, it)
			size += l
		}
	}
	flush()
	return out
}

// units is s's length in UTF-16 code units (Notion's characters).
func units(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// prefixUnits is the longest prefix of s of at most max UTF-16 units,
// cut between runes (never inside a surrogate pair).
func prefixUnits(s string, max int) string {
	n := 0
	for i, r := range s {
		l := utf16.RuneLen(r)
		if n+l > max {
			return s[:i]
		}
		n += l
	}
	return s
}

func plain(s string) richText { return richText{Type: "text", Text: &textContent{Content: s}} }

func length(items []richText) int {
	n := 0
	for _, it := range items {
		n += units(it.Text.Content)
	}
	return n
}

// trimBlock drops the blank start and end of a block.
func trimBlock(b []richText) []richText {
	for len(b) > 0 && strings.TrimSpace(b[0].Text.Content) == "" {
		b = b[1:]
	}
	for len(b) > 0 && strings.TrimSpace(b[len(b)-1].Text.Content) == "" {
		b = b[:len(b)-1]
	}
	return b
}

// appendItem adds it, merged into the last item when both read the same
// and fit one item (fewer items: Notion takes at most 100).
func appendItem(items []richText, it richText) []richText {
	if it.Text.Content == "" {
		return items
	}
	if n := len(items); n > 0 && same(items[n-1], it) &&
		units(items[n-1].Text.Content)+units(it.Text.Content) <= maxContent {
		last := items[n-1]
		items[n-1] = richText{Type: "text", Text: &textContent{Content: last.Text.Content + it.Text.Content, Link: last.Text.Link},
			Annotations: last.Annotations}
		return items
	}
	return append(items, it)
}

func same(a, b richText) bool {
	if (a.Text.Link == nil) != (b.Text.Link == nil) || (a.Text.Link != nil && a.Text.Link.URL != b.Text.Link.URL) {
		return false
	}
	var x, y annotations
	if a.Annotations != nil {
		x = *a.Annotations
	}
	if b.Annotations != nil {
		y = *b.Annotations
	}
	return x == y
}

// cut splits items past maxContent characters (Notion refuses them) and
// drops empty ones.
func cut(items []richText) []richText {
	var out []richText
	for _, it := range items {
		s := it.Text.Content
		for units(s) > maxContent {
			head := prefixUnits(s, maxContent)
			out = append(out, richText{Type: "text", Text: &textContent{Content: head, Link: it.Text.Link}, Annotations: it.Annotations})
			s = s[len(head):]
		}
		if s != "" {
			out = append(out, richText{Type: "text", Text: &textContent{Content: s, Link: it.Text.Link}, Annotations: it.Annotations})
		}
	}
	return out
}

type writer struct{ src []byte }

// style is what the inline being written carries.
type style struct {
	annotations
	link string
}

func (s style) item(content string) richText {
	it := richText{Type: "text", Text: &textContent{Content: content}}
	if s.annotations != (annotations{}) {
		a := s.annotations
		it.Annotations = &a
	}
	if s.link != "" {
		it.Text.Link = &link{URL: s.link}
	}
	return it
}

// block converts one block to the text blocks it reads as; prefix starts
// each of its lines (quotes, list nesting).
func (w *writer) block(n ast.Node, prefix string) [][]richText {
	switch v := n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		return [][]richText{w.prefixed(prefix, w.inlines(n, style{}))}
	case *ast.Heading:
		return [][]richText{w.prefixed(prefix, w.inlines(n, style{annotations: annotations{Bold: true}}))}
	case *ast.FencedCodeBlock, *ast.CodeBlock:
		code := strings.TrimRight(w.lines(n), "\n")
		if code == "" {
			return nil
		}
		return [][]richText{w.prefixed(prefix, []richText{style{annotations: annotations{Code: true}}.item(code)})}
	case *ast.Blockquote:
		var out [][]richText
		for c := v.FirstChild(); c != nil; c = c.NextSibling() {
			out = append(out, w.block(c, prefix+"│ ")...)
		}
		return out
	case *ast.ThematicBreak:
		return [][]richText{{plain(prefix + "———")}}
	case *ast.List:
		return [][]richText{w.list(v, prefix)}
	case *ast.HTMLBlock:
		if s := strings.TrimSpace(w.lines(v)); s != "" {
			return [][]richText{w.prefixed(prefix, []richText{plain(s)})}
		}
		return nil
	case *east.Table:
		return [][]richText{w.table(v, prefix)}
	}
	var out [][]richText
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		out = append(out, w.block(c, prefix)...)
	}
	return out
}

func (w *writer) lines(n ast.Node) string {
	var b strings.Builder
	for i := 0; i < n.Lines().Len(); i++ {
		seg := n.Lines().At(i)
		b.Write(seg.Value(w.src))
	}
	return b.String()
}

// prefixed starts each line of items with prefix ("" leaves them).
func (w *writer) prefixed(prefix string, items []richText) []richText {
	if prefix == "" || len(items) == 0 {
		return items
	}
	out := []richText{plain(prefix)}
	for _, it := range items {
		parts := strings.Split(it.Text.Content, "\n")
		for i, p := range parts {
			if i > 0 {
				out = append(out, plain("\n"+prefix))
			}
			if p != "" {
				c := it
				c.Text = &textContent{Content: p, Link: it.Text.Link}
				out = append(out, c)
			}
		}
	}
	return out
}

// list writes a list as lines, nested lists indented.
func (w *writer) list(l *ast.List, prefix string) []richText {
	var out []richText
	i := l.Start
	if i <= 0 {
		i = 1
	}
	for item := l.FirstChild(); item != nil; item = item.NextSibling() {
		marker := "• "
		if l.IsOrdered() {
			marker = strconv.Itoa(i) + ". "
			i++
		}
		if len(out) > 0 {
			out = append(out, plain("\n"))
		}
		out = append(out, plain(prefix+marker))
		first := true
		for c := item.FirstChild(); c != nil; c = c.NextSibling() {
			if sub, ok := c.(*ast.List); ok {
				out = append(out, plain("\n"))
				out = append(out, w.list(sub, prefix+"    ")...)
				continue
			}
			for _, b := range w.block(c, "") {
				if !first {
					out = append(out, plain("\n"+prefix+"  "))
				}
				out = append(out, b...)
				first = false
			}
		}
	}
	return out
}

// table writes rows as "a | b" lines, the header bold.
func (w *writer) table(t *east.Table, prefix string) []richText {
	var out []richText
	for row := t.FirstChild(); row != nil; row = row.NextSibling() {
		_, header := row.(*east.TableHeader)
		if len(out) > 0 {
			out = append(out, plain("\n"))
		}
		out = append(out, plain(prefix))
		for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
			if cell != row.FirstChild() {
				out = append(out, plain(" | "))
			}
			out = append(out, w.inlines(cell, style{annotations: annotations{Bold: header}})...)
		}
	}
	return out
}

// inlines converts the inline children of n.
func (w *writer) inlines(n ast.Node, s style) []richText {
	var out []richText
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		out = append(out, w.inline(c, s)...)
	}
	return out
}

func (w *writer) inline(n ast.Node, s style) []richText {
	switch v := n.(type) {
	case *ast.Text:
		t := string(v.Value(w.src))
		if v.HardLineBreak() || v.SoftLineBreak() {
			t += "\n"
		}
		return []richText{s.item(t)}
	case *ast.String:
		return []richText{s.item(string(v.Value))}
	case *ast.CodeSpan:
		var b strings.Builder
		for c := v.FirstChild(); c != nil; c = c.NextSibling() {
			if t, ok := c.(*ast.Text); ok {
				b.Write(t.Value(w.src))
			}
		}
		s.Code = true
		return []richText{s.item(b.String())}
	case *ast.Emphasis:
		if v.Level >= 2 {
			s.Bold = true
		} else {
			s.Italic = true
		}
		return w.inlines(v, s)
	case *east.Strikethrough:
		s.Strikethrough = true
		return w.inlines(v, s)
	case *ast.Link:
		if u := string(v.Destination); safeURL(u) {
			s.link = u
		}
		return w.inlines(v, s)
	case *ast.AutoLink:
		u := string(v.URL(w.src))
		label := string(v.Label(w.src))
		if v.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(u, "mailto:") {
			u = "mailto:" + u
		}
		if safeURL(u) {
			s.link = u
		}
		return []richText{s.item(label)}
	case *ast.Image:
		alt := strings.TrimSpace(plainOf(v, w.src))
		if alt == "" {
			alt = "image"
		}
		if u := string(v.Destination); safeURL(u) {
			s.link = u
		}
		return []richText{s.item(alt)}
	case *ast.RawHTML:
		var b strings.Builder
		for i := 0; i < v.Segments.Len(); i++ {
			seg := v.Segments.At(i)
			b.Write(seg.Value(w.src))
		}
		return []richText{s.item(b.String())}
	}
	return w.inlines(n, s)
}

// plainOf is the text under n (an image's alt).
func plainOf(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if t, ok := c.(*ast.Text); ok && entering {
			b.Write(t.Value(src))
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}
