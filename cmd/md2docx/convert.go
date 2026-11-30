package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // register decoders for image.DecodeConfig
	_ "image/jpeg"
	_ "image/png"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/theAstiv/docx-go/docx"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// maxListLevel is the deepest list level Word numbering has (ilvl 0–8).
const maxListLevel = 8

// emuPerPixel is the size of a CSS pixel (1/96 inch) in EMU.
const emuPerPixel = 9525

// converter writes one parsed Markdown document into a docx.Document.
type converter struct {
	doc     *docx.Document
	src     []byte
	baseDir string // directory local image paths are relative to
	styles  styleIDs

	bullet    *docx.List // created on first use
	bookmarks map[string]string
	textWidth docx.Twip

	line      int  // source line of the block being converted, for warnings
	lastTable bool // the last block written to the body was a table
	warnings  []string

	// The last text run written, so that adjacent text with the same
	// formatting (goldmark splits text at many characters) shares one run.
	last     *docx.Run
	lastKey  runKey
	lastText string
}

// runKey identifies where a text run went and how it is formatted.
type runKey struct {
	o out
	m marks
}

// convert appends the Markdown in src to doc's body. Local images are read
// relative to baseDir. It returns the warnings for content it skipped or
// could not represent; the document is usable whatever they say.
func convert(doc *docx.Document, src []byte, baseDir string) []string {
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	)
	root := md.Parser().Parse(text.NewReader(src))
	c := &converter{
		doc:       doc,
		src:       src,
		baseDir:   baseDir,
		styles:    ensureStyles(doc),
		textWidth: textWidth(doc),
	}
	c.bookmarks = headingBookmarks(root)
	c.blocks(root, blockCtx{level: -1})
	return c.warnings
}

func (c *converter) warn(format string, a ...any) {
	c.warnings = append(c.warnings, fmt.Sprintf("line %d: ", c.line)+fmt.Sprintf(format, a...))
}

// textWidth is the width between the margins of the document's last section,
// the widest an image may be.
func textWidth(doc *docx.Document) docx.Twip {
	const fallback = docx.Twip(12240 - 2*1800) // docx-go's default page
	sec := doc.LastSection()
	if sec == nil {
		return fallback
	}
	w := sec.PageWidth()
	if w == nil {
		return fallback
	}
	m := sec.Margins()
	if tw := *w - m.Left - m.Right; tw > 0 {
		return tw
	}
	return fallback
}

// ── Blocks ──────────────────────────────────────────────────────────────────

// blockCtx is where a block goes: its left indent, the list item whose
// number its first paragraph carries, and the block-quote depth.
type blockCtx struct {
	indent docx.Twip // left edge of the content area
	quote  int       // block-quote depth
	level  int       // list level of the enclosing list item, -1 outside lists
	tight  bool      // inside a tight list (no space between items)
	item   *listItem // set for the first block of a list item
}

type listItem struct {
	list  *docx.List
	level int
}

func (c *converter) blocks(parent ast.Node, ctx blockCtx) {
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		c.block(n, ctx)
		ctx.item = nil // only the first block carries the number
	}
}

func (c *converter) block(n ast.Node, ctx blockCtx) {
	c.line = c.lineOf(n)
	switch n := n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		p := c.para(ctx)
		if ctx.quote > 0 && ctx.item == nil {
			p.Format().SetStyle(c.styles.quote)
			c.indent(p, ctx, quoteIndent)
		}
		c.inlines(out{p: p}, n, marks{})
	case *ast.Heading:
		p := c.para(ctx)
		p.Format().SetStyle(c.styles.heading[n.Level])
		c.inlines(out{p: p}, n, marks{})
		c.bookmark(p, n)
	case *ast.ThematicBreak:
		p := c.para(ctx)
		p.Format().SetBorders(docx.ParagraphBorderOptions{
			Bottom: &docx.Border{Style: docx.BorderSingle, Width: 6, Space: 1},
		})
	case *ast.CodeBlock, *ast.FencedCodeBlock:
		c.code(n, ctx)
	case *ast.Blockquote:
		ctx.quote++
		ctx.indent += quoteIndent
		c.blocks(n, ctx)
	case *ast.List:
		c.list(n, ctx)
	case *east.Table:
		c.table(n)
	case *ast.HTMLBlock:
		c.warn("raw HTML block skipped")
	case *ast.LinkReferenceDefinition:
		// Resolved by the parser; nothing to write.
	default:
		c.warn("%s block not supported; its text is written as a paragraph", n.Kind())
		c.inlines(out{p: c.para(ctx)}, n, marks{})
	}
}

// lineOf returns the 1-based source line where block n starts, or the
// current line for nodes without source lines.
func (c *converter) lineOf(n ast.Node) int {
	if n.Type() != ast.TypeBlock {
		return c.line
	}
	lines := n.Lines()
	if lines == nil || lines.Len() == 0 {
		if fc := n.FirstChild(); fc != nil && fc.Type() == ast.TypeBlock {
			return c.lineOf(fc)
		}
		return c.line
	}
	return bytes.Count(c.src[:lines.At(0).Start], []byte{'\n'}) + 1
}

// para appends a paragraph for a block in ctx: numbered when it starts a list
// item, else indented to the content area.
func (c *converter) para(ctx blockCtx) *docx.Paragraph {
	p := c.doc.Body().AddParagraph()
	c.lastTable = false
	f := p.Format()
	switch {
	case ctx.item != nil:
		p.SetList(ctx.item.list, ctx.item.level)
		// The numbering indents level n by (n+1)·720, which is the item's
		// content edge unless the list sits in a block quote or is a nested
		// ordered list (numbered at level 0).
		if left := ctx.indent; left != docx.Twip(ctx.item.level+1)*quoteIndent {
			hang := docx.Twip(360)
			f.SetLeftIndent(&left)
			f.SetHangingIndent(&hang)
		}
	case ctx.indent > 0:
		indent := ctx.indent
		f.SetLeftIndent(&indent)
	}
	if ctx.tight {
		f.SetContextualSpacing(docx.On())
	}
	return p
}

// indent sets p's left indent to the content area's, unless the paragraph
// style already gives exactly that (styleIndent), so a reference template's
// block-quote indent is kept for a plain quote.
func (c *converter) indent(p *docx.Paragraph, ctx blockCtx, styleIndent docx.Twip) {
	f := p.Format()
	if ctx.indent == styleIndent {
		f.SetLeftIndent(nil)
		return
	}
	indent := ctx.indent
	f.SetLeftIndent(&indent)
}

// code writes a code block as one paragraph in the source-code style, with
// a line break between lines: the block keeps one shaded box and the
// style's spacing before and after it. Spaces are kept (xml:space=
// "preserve") and tabs become tab characters.
func (c *converter) code(n ast.Node, ctx blockCtx) {
	p := c.para(ctx)
	p.Format().SetStyle(c.styles.code)
	lines := n.Lines()
	o := out{p: p}
	for i := range lines.Len() {
		seg := lines.At(i)
		line := strings.TrimRight(string(seg.Value(c.src)), "\r\n")
		if i > 0 {
			c.run(o).AddBreak(docx.BreakLine)
		}
		c.text(o, line, marks{})
	}
}

// list writes the items of a Markdown list.
//
// Bullet lists share one definition and use the Word list level of their
// nesting depth (•, o, ▪ …). Each ordered list gets a definition of its own,
// so its numbering starts at its own start number and never continues
// another list's, and uses level 0 indented to its depth: docx-go's numbered
// levels show the outline ("1.1.1." at level 2), while Markdown numbers each
// nested list on its own ("1.").
func (c *converter) list(n *ast.List, ctx blockCtx) {
	level := min(ctx.level+1, maxListLevel)
	var l *docx.List
	ilvl := level
	if n.IsOrdered() {
		l = c.doc.CreateList(docx.ListOptions{Style: docx.ListDecimal})
		if n.Start != 1 {
			l = l.RestartAt(0, max(n.Start, 0))
		}
		ilvl = 0
	} else {
		if c.bullet == nil {
			c.bullet = c.doc.CreateList(docx.ListOptions{Style: docx.ListBullet})
		}
		l = c.bullet
	}
	for it := n.FirstChild(); it != nil; it = it.NextSibling() {
		c.line = c.lineOf(it)
		item := blockCtx{
			indent: ctx.indent + quoteIndent,
			quote:  ctx.quote,
			level:  level,
			tight:  n.IsTight,
			item:   &listItem{list: l, level: ilvl},
		}
		first := it.FirstChild()
		if first == nil || !isParagraph(first) {
			// The number needs a paragraph of its own: an empty item, or one
			// that starts with a heading, code block, quote, list or table.
			c.para(item)
			item.item = nil
		}
		c.blocks(it, item)
	}
}

func isParagraph(n ast.Node) bool {
	switch n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		return true
	}
	return false
}

// table writes a GFM table in the table-grid style. The header row repeats
// on every page and is bold; column alignment is applied to each cell.
func (c *converter) table(n *east.Table) {
	if c.lastTable {
		// Word joins two tables with nothing between them into one.
		c.doc.Body().AddParagraph()
	}
	var rows []ast.Node
	for r := n.FirstChild(); r != nil; r = r.NextSibling() {
		rows = append(rows, r)
	}
	cols := len(n.Alignments)
	if cols == 0 || len(rows) == 0 {
		return
	}
	t := c.doc.Body().AddTable(len(rows), cols, docx.TableOptions{Style: c.styles.table})
	c.lastTable = true
	i := 0
	for row := range t.Rows() {
		if i == len(rows) {
			break
		}
		src := rows[i]
		i++
		_, header := src.(*east.TableHeader)
		if header {
			row.SetHeader(true)
		}
		cell := src.FirstChild()
		col := 0
		for dst := range row.Cells() {
			if cell == nil {
				break
			}
			var p *docx.Paragraph
			for p = range dst.Paragraphs() {
				break
			}
			if p == nil {
				p = dst.AddParagraph()
			}
			if col < len(n.Alignments) {
				switch n.Alignments[col] {
				case east.AlignLeft:
					p.Format().SetAlignment(docx.AlignLeft)
				case east.AlignCenter:
					p.Format().SetAlignment(docx.AlignCenter)
				case east.AlignRight:
					p.Format().SetAlignment(docx.AlignRight)
				}
			}
			c.inlines(out{p: p}, cell, marks{bold: header})
			cell = cell.NextSibling()
			col++
		}
	}
}

// ── Headings and internal links ─────────────────────────────────────────────

// headingBookmarks maps the id of every heading that an internal link
// ("#id") targets to a bookmark name Word accepts: ASCII letters, digits and
// underscores, starting with a letter, at most 40 characters, unique
// ignoring case.
func headingBookmarks(root ast.Node) map[string]string {
	targets := map[string]bool{}
	var ids []string
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Link:
			if d := string(n.Destination); strings.HasPrefix(d, "#") && len(d) > 1 {
				targets[d[1:]] = true
			}
		case *ast.Heading:
			if id, ok := n.AttributeString("id"); ok {
				if b, ok := id.([]byte); ok {
					ids = append(ids, string(b))
				}
			}
		}
		return ast.WalkContinue, nil
	})
	names := map[string]string{}
	used := map[string]bool{}
	for _, id := range ids {
		if !targets[id] || names[id] != "" {
			continue
		}
		base := bookmarkName(id)
		name := base
		for n := 2; used[strings.ToLower(name)]; n++ {
			suffix := fmt.Sprintf("_%d", n)
			name = base[:min(len(base), 40-len(suffix))] + suffix
		}
		used[strings.ToLower(name)] = true
		names[id] = name
	}
	return names
}

var notBookmarkChar = regexp.MustCompile(`[^A-Za-z0-9_]`)

func bookmarkName(id string) string {
	name := notBookmarkChar.ReplaceAllString(id, "_")
	if name == "" || !isASCIILetter(name[0]) {
		name = "h_" + name
	}
	return name[:min(len(name), 40)]
}

func isASCIILetter(b byte) bool {
	return 'A' <= b && b <= 'Z' || 'a' <= b && b <= 'z'
}

// bookmark wraps a heading that a link targets in its bookmark.
func (c *converter) bookmark(p *docx.Paragraph, n *ast.Heading) {
	id, ok := n.AttributeString("id")
	if !ok {
		return
	}
	b, _ := id.([]byte)
	name := c.bookmarks[string(b)]
	if name == "" {
		return
	}
	if _, err := p.AddBookmark(name); err != nil {
		c.warn("heading %q gets no bookmark, so links to it lead nowhere: %v", string(b), err)
	}
}

// ── Inlines ─────────────────────────────────────────────────────────────────

// out is where inline content goes: a paragraph, or a hyperlink in it.
type out struct {
	p *docx.Paragraph
	h *docx.Hyperlink
}

func (o out) run(s string) *docx.Run {
	if o.h != nil {
		return o.h.AddRun(s)
	}
	return o.p.AddRun(s)
}

// marks is the character formatting in effect.
type marks struct {
	bold, italic, strike, code bool
}

var htmlBreak = regexp.MustCompile(`(?i)^<br\s*/?>$`)

func (c *converter) inlines(o out, parent ast.Node, m marks) {
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		c.inline(o, n, m)
	}
}

func (c *converter) inline(o out, n ast.Node, m marks) {
	switch n := n.(type) {
	case *ast.Text:
		v := n.Segment.Value(c.src)
		if !n.IsRaw() {
			v = unescape(v)
		}
		c.text(o, string(v), m)
		switch {
		case n.HardLineBreak():
			c.run(o).AddBreak(docx.BreakLine)
		case n.SoftLineBreak():
			c.text(o, " ", m)
		}
	case *ast.String:
		c.text(o, string(n.Value), m)
	case *ast.CodeSpan:
		var b strings.Builder
		for t := n.FirstChild(); t != nil; t = t.NextSibling() {
			switch t := t.(type) {
			case *ast.Text:
				b.Write(t.Segment.Value(c.src))
				if t.SoftLineBreak() {
					b.WriteByte(' ')
				}
			case *ast.String:
				b.Write(t.Value)
			}
		}
		m.code = true
		c.text(o, strings.ReplaceAll(b.String(), "\n", " "), m)
	case *ast.Emphasis:
		if n.Level >= 2 {
			m.bold = true
		} else {
			m.italic = true
		}
		c.inlines(o, n, m)
	case *east.Strikethrough:
		m.strike = true
		c.inlines(o, n, m)
	case *ast.Link:
		c.link(o, string(n.Destination), string(n.Title), func(o out) { c.inlines(o, n, m) })
	case *ast.AutoLink:
		target := string(n.URL(c.src))
		if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(target), "mailto:") {
			target = "mailto:" + target
		}
		label := string(n.Label(c.src))
		c.link(o, target, "", func(o out) { c.text(o, label, m) })
	case *ast.Image:
		c.image(o, n, m)
	case *ast.RawHTML:
		var b strings.Builder
		for i := range n.Segments.Len() {
			seg := n.Segments.At(i)
			b.Write(seg.Value(c.src))
		}
		if htmlBreak.MatchString(strings.TrimSpace(b.String())) {
			c.run(o).AddBreak(docx.BreakLine)
			return
		}
		c.warn("inline HTML %q skipped", b.String())
	case *east.TaskCheckBox:
		box := "☐ "
		if n.IsChecked {
			box = "☒ "
		}
		c.text(o, box, m)
	default:
		c.inlines(o, n, m)
	}
}

// unescape resolves backslash escapes and character references in Markdown
// text, as goldmark's HTML renderer does when it writes text.
func unescape(v []byte) []byte {
	v = util.ResolveNumericReferences(v)
	v = util.ResolveEntityNames(v)
	return util.UnescapePunctuations(v)
}

// text writes s as runs with formatting m, extending the previous run when
// nothing else was written since and its formatting is the same. Tabs
// become w:tab elements.
func (c *converter) text(o out, s string, m marks) {
	key := runKey{o: o, m: m}
	for i, piece := range strings.Split(s, "\t") {
		if i > 0 {
			r := c.run(o)
			c.format(r, m, o)
			r.AddTab()
		}
		if piece == "" {
			continue
		}
		if c.last != nil && c.lastKey == key {
			c.lastText += piece
			c.last.SetText(c.lastText)
			continue
		}
		r := o.run(piece)
		c.format(r, m, o)
		c.last, c.lastKey, c.lastText = r, key, piece
	}
}

// run adds an empty run for content other than text (a break, a tab, a
// picture); the next text starts a run of its own.
func (c *converter) run(o out) *docx.Run {
	c.last = nil
	return o.run("")
}

func (c *converter) format(r *docx.Run, m marks, o out) {
	f := r.Font()
	if m.bold {
		f.SetBold(docx.On())
	}
	if m.italic {
		f.SetItalic(docx.On())
	}
	if m.strike {
		f.SetStrike(docx.On())
	}
	if m.code {
		if o.h != nil {
			// The run keeps the Hyperlink character style; a run has only one.
			f.SetName(monoFont)
		} else {
			f.SetStyle(c.styles.verbatim)
		}
	}
}

// link writes a hyperlink whose content body writes. A link to "#id" goes to
// the heading with that id. A target docx-go refuses (a relative path, a
// scheme other than http, https or mailto) is reported, and its content is
// written as plain text.
func (c *converter) link(o out, target, title string, body func(out)) {
	if o.h != nil { // links do not nest
		body(o)
		return
	}
	opts := docx.HyperlinkOptions{Tooltip: title}
	var h *docx.Hyperlink
	var err error
	if strings.HasPrefix(target, "#") {
		name := c.bookmarks[target[1:]]
		if name == "" {
			c.warn("link to %q skipped: no heading has that id", target)
			body(o)
			return
		}
		h, err = o.p.AddInternalLink(name, opts)
	} else {
		h, err = o.p.AddHyperlink(target, opts)
	}
	if err != nil {
		if errors.Is(err, docx.ErrInvalidURL) {
			c.warn("link to %q skipped: only absolute http, https and mailto links are written", target)
		} else {
			c.warn("link to %q skipped: %v", target, err)
		}
		body(o)
		return
	}
	c.last = nil // text after the link must not join a run before it
	body(out{p: o.p, h: h})
	c.last = nil
}

// image adds a local image, scaled down to the text width when wider. Remote
// images are not downloaded: they and images that cannot be read are
// reported, and their alt text is written instead.
func (c *converter) image(o out, n *ast.Image, m marks) {
	alt := plainText(n, c.src)
	dest := string(n.Destination)
	fallback := func(format string, a ...any) {
		c.warn("image %q skipped: "+format, append([]any{dest}, a...)...)
		if alt != "" {
			c.text(o, alt, m)
		}
	}
	path, ok := localPath(dest)
	if !ok {
		fallback("only local image files are added")
		return
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(c.baseDir, path)
	}
	data, err := os.ReadFile(path) // #nosec G304 -- an image the Markdown names; see the package doc
	if err != nil {
		fallback("%v", err)
		return
	}
	opts := docx.ImageOptions{AltText: alt, Title: string(n.Title)}
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil && cfg.Width > 0 && cfg.Height > 0 {
		w, h := docx.EMU(cfg.Width)*emuPerPixel, docx.EMU(cfg.Height)*emuPerPixel
		if limit := c.textWidth.EMU(); w > limit {
			h = docx.EMU(float64(h) * float64(limit) / float64(w))
			w = limit
		}
		opts.Width, opts.Height = w, h
	}
	if _, err := c.run(o).AddImage(bytes.NewReader(data), opts); err != nil {
		fallback("%v", err)
	}
}

// localPath returns the file path an image destination names, and false for
// a URL with a scheme (http:, data:, …). A Windows drive letter ("C:") is a
// path, not a scheme.
func localPath(dest string) (string, bool) {
	if dest == "" {
		return "", false
	}
	u, err := url.Parse(dest)
	if err != nil {
		return filepath.FromSlash(dest), true
	}
	if len(u.Scheme) > 1 || u.Host != "" {
		return "", false
	}
	if len(u.Scheme) == 1 { // C:/dir/x.png
		return filepath.FromSlash(dest), true
	}
	p, err := url.PathUnescape(u.Path)
	if err != nil {
		p = u.Path
	}
	return filepath.FromSlash(p), true
}

// plainText returns the text of n's inline descendants, for alt text.
func plainText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Text:
			b.Write(unescape(n.Segment.Value(src)))
			if n.SoftLineBreak() || n.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(n.Value)
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}
