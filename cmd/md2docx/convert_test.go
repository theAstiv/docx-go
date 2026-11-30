package main

import (
	"bytes"
	"flag"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/docx"
)

var update = flag.Bool("update", false, "rewrite testdata/sample.txt")

// writePNG writes a w×h red PNG to path.
func writePNG(t *testing.T, path string, w, h int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: 0xC0, A: 0xFF})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// reopen saves doc and opens the result, so tests read what a user gets.
func reopen(t *testing.T, doc *docx.Document) *docx.Document {
	t.Helper()
	var buf bytes.Buffer
	if err := doc.Save(&buf); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := docx.OpenBytes(buf.Bytes())
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	return got
}

// convertMD converts md into a new document (images relative to dir) and
// returns the reopened document and the warnings.
func convertMD(t *testing.T, md, dir string) (*docx.Document, []string) {
	t.Helper()
	doc := docx.New()
	warnings := convert(doc, []byte(md), dir)
	return reopen(t, doc), warnings
}

// sampleDir returns a directory holding testdata/sample.md and the image it
// names.
func sampleDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src, err := os.ReadFile(filepath.Join("testdata", "sample.md"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sample.md"), src, 0o600); err != nil {
		t.Fatal(err)
	}
	writePNG(t, filepath.Join(dir, "image.png"), 40, 30)
	return dir
}

func paragraphs(doc *docx.Document) []*docx.Paragraph {
	var ps []*docx.Paragraph
	for p := range doc.Body().Paragraphs() {
		ps = append(ps, p)
	}
	return ps
}

func TestSampleText(t *testing.T) {
	dir := sampleDir(t)
	src, err := os.ReadFile(filepath.Join(dir, "sample.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc, warnings := convertMD(t, string(src), dir)
	got := doc.Text() + "--- warnings\n" + strings.Join(warnings, "\n") + "\n"
	golden := filepath.Join("testdata", "sample.txt")
	if *update {
		if err := os.WriteFile(golden, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run go test -update)", err)
	}
	if got != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Errorf("Text() and warnings differ from %s (go test -update rewrites it):\n%s", golden, got)
	}
}

// para returns the first body paragraph whose text is text.
func para(t *testing.T, doc *docx.Document, text string) *docx.Paragraph {
	t.Helper()
	for _, p := range paragraphs(doc) {
		if p.Text() == text {
			return p
		}
	}
	t.Fatalf("no paragraph %q", text)
	return nil
}

// runWith returns the first run of p whose text is text.
func runWith(t *testing.T, p *docx.Paragraph, text string) *docx.Run {
	t.Helper()
	for r := range p.Runs() {
		if r.Text() == text {
			return r
		}
	}
	t.Fatalf("no run %q in %q", text, p.Text())
	return nil
}

func isOn(b *bool) bool { return b != nil && *b }

func TestSampleStructure(t *testing.T) {
	dir := sampleDir(t)
	src, err := os.ReadFile(filepath.Join(dir, "sample.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc, _ := convertMD(t, string(src), dir)

	t.Run("headings", func(t *testing.T) {
		for text, style := range map[string]string{
			"Sample report": "Heading1", "Lists": "Heading2", "Heading three": "Heading3",
			"Heading four": "Heading4", "Heading five": "Heading5", "Heading six": "Heading6",
		} {
			if got := para(t, doc, text).Format().Style(); got != style {
				t.Errorf("%q: style %q, want %q", text, got, style)
			}
			if doc.Styles().ByID(style) == nil {
				t.Errorf("style %s not defined", style)
			}
		}
		if lvl := doc.Styles().ByID("Heading5").Format().OutlineLevel(); lvl == nil || *lvl != 4 {
			t.Errorf("Heading5 outline level = %v, want 4", lvl)
		}
	})

	t.Run("runs", func(t *testing.T) {
		p := para(t, doc, "A paragraph with emphasis, strong, both, struck and inline code. A soft line break joins this line to the previous one.\nA hard line break starts this line.\nAnd an HTML break this one.")
		if !isOn(runWith(t, p, "emphasis").Font().Italic()) {
			t.Error("emphasis is not italic")
		}
		if !isOn(runWith(t, p, "strong").Font().Bold()) {
			t.Error("strong is not bold")
		}
		both := runWith(t, p, "both").Font()
		if !isOn(both.Bold()) || !isOn(both.Italic()) {
			t.Error("***both*** is not bold italic")
		}
		if !isOn(runWith(t, p, "struck").Font().Strike()) {
			t.Error("~~struck~~ is not struck through")
		}
		if got := runWith(t, p, "inline code").Font().Style(); got != styleVerbatimChar {
			t.Errorf("inline code style %q", got)
		}
		// Adjacent plain text shares a run.
		runWith(t, p, "A hard line break starts this line.")
	})

	t.Run("lists", func(t *testing.T) {
		level := func(text string) (int64, int64) {
			f := para(t, doc, text).Format()
			if f.NumID() == nil || f.NumILvl() == nil {
				t.Fatalf("%q is not in a list", text)
			}
			return *f.NumID(), *f.NumILvl()
		}
		bullet, l0 := level("First bullet")
		if id, l := level("Nested bullet"); id != bullet || l != 1 || l0 != 0 {
			t.Errorf("nested bullet: num %d level %d, want %d / 1", id, l, bullet)
		}
		// A nested ordered list is numbered at level 0 ("1.", not "1.1.1."),
		// indented to its depth.
		nested, l := level("Nested number one")
		if nested == bullet || l != 0 {
			t.Errorf("nested number: num %d level %d, want level 0", nested, l)
		}
		if li := para(t, doc, "Nested number one").Format().LeftIndent(); li == nil || *li != 3*720 {
			t.Errorf("nested number indent %v, want 2160", li)
		}
		if id, _ := level("Nested number two"); id != nested {
			t.Error("the items of one ordered list have different numbering")
		}
		three, _ := level("Starts at three")
		if three == nested || three == bullet {
			t.Error("a new ordered list does not restart its numbering")
		}
		cont := para(t, doc, "A second paragraph in item four.").Format()
		if cont.NumID() != nil || cont.LeftIndent() == nil || *cont.LeftIndent() != 720 {
			t.Errorf("continuation paragraph: numId %v indent %v, want none / 720", cont.NumID(), cont.LeftIndent())
		}
		if !strings.HasPrefix(para(t, doc, "☒ Done task").Text(), "☒") {
			t.Error("task check box missing")
		}
	})

	t.Run("code", func(t *testing.T) {
		p := para(t, doc, "func main() {\n\tfmt.Println(\"tab-indented\")\n    // four spaces\n}")
		if got := p.Format().Style(); got != styleSourceCode {
			t.Errorf("code block style %q", got)
		}
		st := doc.Styles().ByID(styleSourceCode)
		if st.Font().Name() != monoFont || st.Format().Shading() != codeShading {
			t.Errorf("Source Code style: font %q shading %q", st.Font().Name(), st.Format().Shading())
		}
	})

	t.Run("quotes", func(t *testing.T) {
		q := para(t, doc, "A block quote with strong text.").Format()
		if q.Style() != styleBlockText || q.LeftIndent() != nil {
			t.Errorf("quote: style %q indent %v, want BlockText / from the style", q.Style(), q.LeftIndent())
		}
		n := para(t, doc, "A nested quote.").Format()
		if n.LeftIndent() == nil || *n.LeftIndent() != 1440 {
			t.Errorf("nested quote indent %v, want 1440", n.LeftIndent())
		}
	})

	t.Run("tables", func(t *testing.T) {
		var tables []*docx.Table
		for tb := range doc.Body().Tables() {
			tables = append(tables, tb)
		}
		if len(tables) != 2 {
			t.Fatalf("%d tables, want 2", len(tables))
		}
		if tables[0].Style() != "TableGrid" {
			t.Errorf("table style %q", tables[0].Style())
		}
		var rows []*docx.Row
		for r := range tables[0].Rows() {
			rows = append(rows, r)
		}
		if len(rows) != 3 || !rows[0].IsHeader() || rows[1].IsHeader() {
			t.Fatalf("rows: %d, header flags wrong", len(rows))
		}
		var aligns []docx.AlignmentValue
		for c := range rows[1].Cells() {
			for p := range c.Paragraphs() {
				aligns = append(aligns, p.Format().Alignment())
			}
		}
		want := []docx.AlignmentValue{docx.AlignLeft, docx.AlignCenter, docx.AlignRight}
		if len(aligns) != 3 || aligns[0] != want[0] || aligns[1] != want[1] || aligns[2] != want[2] {
			t.Errorf("alignments %v, want %v", aligns, want)
		}
	})

	t.Run("links", func(t *testing.T) {
		p := para(t, doc, "See docx-go, https://example.com, www.example.org, someone@example.com, a relative link and the lists section.")
		var urls []string
		for h := range p.Hyperlinks() {
			if h.Anchor() != "" {
				urls = append(urls, "#"+h.Anchor())
			} else {
				urls = append(urls, h.URL())
			}
		}
		want := "https://github.com/theAstiv/docx-go https://example.com http://www.example.org mailto:someone@example.com #lists"
		if got := strings.Join(urls, " "); got != want {
			t.Errorf("links:\n got %s\nwant %s", got, want)
		}
		if doc.Bookmark("lists") == nil {
			t.Error("the linked heading has no bookmark")
		}
		if doc.Bookmark("code") != nil {
			t.Error("a heading no link targets has a bookmark")
		}
	})

	t.Run("image", func(t *testing.T) {
		var imgs []*docx.Image
		for _, p := range paragraphs(doc) {
			for r := range p.Runs() {
				for im := range r.Images() {
					imgs = append(imgs, im)
				}
			}
		}
		if len(imgs) != 1 {
			t.Fatalf("%d images, want 1", len(imgs))
		}
		w, h := imgs[0].Size()
		if w != 40*emuPerPixel || h != 30*emuPerPixel {
			t.Errorf("size %d×%d EMU, want 40×30 px", w, h)
		}
		if imgs[0].AltText() != "A red square" || imgs[0].Title() != "Red square" {
			t.Errorf("alt %q title %q", imgs[0].AltText(), imgs[0].Title())
		}
	})

	t.Run("thematic break", func(t *testing.T) {
		found := false
		for _, p := range paragraphs(doc) {
			if p.Format().Borders().Bottom != nil {
				found = true
			}
		}
		if !found {
			t.Error("no paragraph with a bottom border")
		}
	})
}

func TestCRLFInput(t *testing.T) {
	dir := sampleDir(t)
	src, err := os.ReadFile(filepath.Join(dir, "sample.md"))
	if err != nil {
		t.Fatal(err)
	}
	lf := strings.ReplaceAll(string(src), "\r\n", "\n")
	a, _ := convertMD(t, lf, dir)
	b, _ := convertMD(t, strings.ReplaceAll(lf, "\n", "\r\n"), dir)
	if a.Text() != b.Text() {
		t.Errorf("CRLF input converts differently:\n%q\n%q", a.Text(), b.Text())
	}
}

func TestImageScaledToTextWidth(t *testing.T) {
	dir := t.TempDir()
	writePNG(t, filepath.Join(dir, "wide.png"), 2000, 100)
	doc, warnings := convertMD(t, "![wide](wide.png)\n", dir)
	if len(warnings) != 0 {
		t.Fatalf("warnings: %v", warnings)
	}
	tw := textWidth(doc)
	for _, p := range paragraphs(doc) {
		for r := range p.Runs() {
			for im := range r.Images() {
				w, h := im.Size()
				if w != tw.EMU() || h != docx.EMU(float64(100*emuPerPixel)*float64(tw.EMU())/float64(2000*emuPerPixel)) {
					t.Errorf("size %d×%d, want width %d", w, h, tw.EMU())
				}
				return
			}
		}
	}
	t.Fatal("no image")
}

func TestWarnings(t *testing.T) {
	tests := []struct {
		md, text, warning string
	}{
		{"[x](javascript:alert(1))\n", "x\n", `link to "javascript:alert(1)" skipped`},
		{"[x](#nowhere)\n", "x\n", `link to "#nowhere" skipped: no heading has that id`},
		{"![alt](missing.png)\n", "alt\n", `image "missing.png" skipped`},
		{"![alt](data:image/png;base64,AAAA)\n", "alt\n", "only local image files"},
		{"a <span>b</span> c\n", "a b c\n", `inline HTML "<span>" skipped`},
		{"x\n\n<!-- comment -->\n", "x\n", "line 3: raw HTML block skipped"},
	}
	for _, tt := range tests {
		doc, warnings := convertMD(t, tt.md, t.TempDir())
		if got := doc.Text(); got != tt.text {
			t.Errorf("%q: text %q, want %q", tt.md, got, tt.text)
		}
		if len(warnings) == 0 || !strings.Contains(warnings[0], tt.warning) {
			t.Errorf("%q: warnings %q, want %q", tt.md, warnings, tt.warning)
		}
	}
}

func TestNesting(t *testing.T) {
	t.Run("list in quote", func(t *testing.T) {
		doc, _ := convertMD(t, "> - item\n>\n>   more\n", "")
		f := para(t, doc, "item").Format()
		if f.NumID() == nil || f.LeftIndent() == nil || *f.LeftIndent() != 1440 || f.HangingIndent() == nil {
			t.Errorf("list item in a quote: numId %v indent %v hanging %v, want indent 1440", f.NumID(), f.LeftIndent(), f.HangingIndent())
		}
		if m := para(t, doc, "more").Format(); m.LeftIndent() == nil || *m.LeftIndent() != 1440 {
			t.Errorf("continuation in a quoted list: indent %v, want 1440", m.LeftIndent())
		}
	})
	t.Run("item starting with code", func(t *testing.T) {
		doc, _ := convertMD(t, "1. ```\n   code\n   ```\n", "")
		ps := paragraphs(doc)
		if len(ps) != 2 || ps[0].Format().NumID() == nil || ps[1].Format().Style() != styleSourceCode {
			t.Fatalf("want a numbered empty paragraph and a code paragraph, got %d paragraphs", len(ps))
		}
		if li := ps[1].Format().LeftIndent(); li == nil || *li != 720 {
			t.Errorf("code in an item: indent %v, want 720", li)
		}
	})
	t.Run("deep list clamps at level 8", func(t *testing.T) {
		var b strings.Builder
		for i := range 12 {
			b.WriteString(strings.Repeat("  ", i) + "- l\n")
		}
		doc, _ := convertMD(t, b.String(), "")
		for _, p := range paragraphs(doc) {
			if lvl := p.Format().NumILvl(); lvl == nil || *lvl > maxListLevel {
				t.Fatalf("level %v", lvl)
			}
		}
	})
	t.Run("adjacent tables", func(t *testing.T) {
		doc, _ := convertMD(t, "|a|\n|-|\n|1|\n\n|b|\n|-|\n|2|\n", "")
		if got := doc.Text(); got != "a\n1\n\nb\n2\n" {
			t.Errorf("text %q: want an empty paragraph between the tables", got)
		}
	})
	t.Run("link text formatting", func(t *testing.T) {
		doc, _ := convertMD(t, "[**b** `c`](https://example.com) after\n", "")
		p := para(t, doc, "b c after")
		var h *docx.Hyperlink
		for h = range p.Hyperlinks() {
			break
		}
		var runs []*docx.Run
		for r := range h.Runs() {
			runs = append(runs, r)
		}
		if len(runs) != 3 || !isOn(runs[0].Font().Bold()) || runs[2].Font().Name() != monoFont {
			t.Fatalf("link runs wrong: %d", len(runs))
		}
		runWith(t, p, " after")
	})
}

// reference builds a reference document: A4 page, a header, a custom
// heading 1 under a localized id, and body content to clear.
func reference(t *testing.T) *docx.Document {
	t.Helper()
	ref := docx.New()
	sec := ref.LastSection()
	sec.SetPageSize(docx.Mm(210), docx.Mm(297))
	sec.SetHeader(docx.HeaderDefault).SetText("Reference header")
	h := ref.Styles().AddParagraphStyle("Berschrift1", "heading 1", docx.StyleOptions{})
	h.Font().SetColor("FF0000")
	body := ref.Body()
	body.AddParagraph().AddRun("old paragraph")
	body.AddTable(2, 2, docx.TableOptions{})
	body.AddParagraph().AddRun("old tail")
	return reopen(t, ref)
}

func TestReference(t *testing.T) {
	ref := reference(t)
	if w := clearBody(ref); len(w) != 0 {
		t.Errorf("clearBody warnings: %v", w)
	}
	warnings := convert(ref, []byte("# Title\n\ntext\n"), "")
	doc := reopen(t, ref)
	if len(warnings) != 0 {
		t.Errorf("warnings: %v", warnings)
	}
	if got := doc.Text(); got != "Title\ntext\n" {
		t.Errorf("text %q: the reference body was not cleared", got)
	}
	if got := para(t, doc, "Title").Format().Style(); got != "Berschrift1" {
		t.Errorf("heading style %q, want the reference's Berschrift1", got)
	}
	if doc.Styles().ByID("Heading1") != nil {
		t.Error("Heading1 added next to the reference's heading 1")
	}
	if c := doc.Styles().ByID("Berschrift1").Font().Color(); c != "FF0000" {
		t.Errorf("reference heading colour changed to %q", c)
	}
	sec := doc.LastSection()
	if w := sec.PageWidth(); w == nil || *w != docx.Mm(210) {
		t.Errorf("page width %v, want A4", w)
	}
	if h := sec.Header(docx.HeaderDefault); h == nil || h.Text() != "Reference header\n" {
		t.Error("reference header lost")
	}
}

func TestReferenceSectionBreak(t *testing.T) {
	ref := docx.New()
	p := ref.Body().AddParagraph()
	p.AddRun("first section")
	p.AddSectionBreak()
	ref.Body().AddParagraph().AddRun("gone")
	ref = reopen(t, ref)
	w := clearBody(ref)
	if len(w) != 1 || !strings.Contains(w[0], "ending a section kept") {
		t.Errorf("warnings %q", w)
	}
	if got := ref.Text(); got != "first section\n" {
		t.Errorf("text %q", got)
	}
}

// TestWriteValidationSample writes the sample converted with and without a
// Word-made reference document to $MD2DOCX_SAMPLE_DIR, for the OOXML
// validator and the LibreOffice smoke test in CI. Skipped when unset.
func TestWriteValidationSample(t *testing.T) {
	out := os.Getenv("MD2DOCX_SAMPLE_DIR")
	if out == "" {
		t.Skip("MD2DOCX_SAMPLE_DIR not set")
	}
	if err := os.MkdirAll(out, 0o750); err != nil {
		t.Fatal(err)
	}
	dir := sampleDir(t)
	in := filepath.Join(dir, "sample.md")
	var stderr bytes.Buffer
	if code := run([]string{"-o", filepath.Join(out, "md2docx-sample.docx"), in}, nil, nil, &stderr); code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	ref := filepath.Join("..", "..", "testdata", "fixtures", "word", "heading_styles.docx")
	if code := run([]string{"-reference", ref, "-o", filepath.Join(out, "md2docx-reference.docx"), in}, nil, nil, &stderr); code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
}
