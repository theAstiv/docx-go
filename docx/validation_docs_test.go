package docx_test

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/theAstiv/docx-go/docx"
	"github.com/theAstiv/docx-go/docx/template"
)

// TestGenerateValidationDocs writes documents that use every Phase 3a feature
// to the directory named by DOCX_VALIDATION_DIR, for scripts/validate-
// generated.sh to run through the OOXML schema validator. Fixture-based
// validation only re-saves existing files; this is what checks content docx-go
// itself creates. Without the variable the test is skipped.
func TestGenerateValidationDocs(t *testing.T) {
	dir := os.Getenv("DOCX_VALIDATION_DIR")
	if dir == "" {
		t.Skip("DOCX_VALIDATION_DIR not set")
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	write := func(name string, d *docx.Document) {
		t.Helper()
		var buf bytes.Buffer
		if err := d.Save(&buf); err != nil {
			t.Fatalf("%s: save: %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	write("gen-baseline.docx", baselineDoc())
	write("gen-features.docx", featuresDoc(t))
	write("gen-formatting-order.docx", formattingOrderDoc())
	write("gen-coreprops.docx", corePropsDoc())
	write("gen-structure.docx", structureDoc(t))
	write("gen-template.docx", templateDoc(t))
	write("gen-notes.docx", notesValidationDoc(t))
	write("gen-floating.docx", floatingDoc(t))
	write("gen-append.docx", appendValidationDoc(t))
	write("gen-include.docx", includeValidationDoc(t))
}

// includeValidationDoc is a template filled with includes (P3c.12): a whole
// sample document (styles, lists, images, notes, bookmarks; its sections
// dropped) in the body, a clause with a filled footnote in a table cell, and
// a part with a picture, a footnote and a bookmark repeated by {{#each}},
// each copy filled from its item.
func includeValidationDoc(t *testing.T) *docx.Document {
	t.Helper()
	d := docx.New()
	d.Styles().EnsureBuiltin(docx.StyleTableGrid)
	b := d.Body()
	b.AddParagraph().AddRun("Report for {{client}}")
	b.AddParagraph().AddRun("{{> sample}}")
	tbl := b.AddTable(1, 2, docx.TableOptions{Style: "TableGrid", ColWidth: []docx.Twip{3000, 3000}})
	for row := range tbl.Rows() {
		c := 0
		for cell := range row.Cells() {
			cell.SetText([]string{"Clause", "{{> clause}}"}[c])
			c++
		}
	}
	for _, s := range []string{"{{#each parts}}", "{{> part}}", "{{/each}}", "End."} {
		b.AddParagraph().AddRun(s)
	}

	clause := docx.New()
	cp := clause.Body().AddParagraph()
	cp.AddRun("Terms for {{client}}.")
	cp.AddFootnote("Agreed by {{client}}.")

	part := docx.New()
	pp := part.Body().AddParagraph()
	if _, err := pp.AddBookmark("part"); err != nil {
		t.Fatal(err)
	}
	pp.AddRun("Part {{.name}} ")
	if _, err := pp.AddRun("").AddImage(bytes.NewReader(pngBytes(t, 12, 12, 0x80)), docx.ImageOptions{AltText: "part"}); err != nil {
		t.Fatal(err)
	}
	pp.AddFootnote("Note on {{.name}}.")

	if _, err := template.Execute(d, map[string]any{
		"client": "Acme",
		"parts":  []any{map[string]any{"name": "one"}, map[string]any{"name": "two"}},
	}, template.Options{Includes: map[string]*docx.Document{
		"sample": mergeSampleDoc(t, "b", "0070C0", 0xE0),
		"clause": clause,
		"part":   part,
	}}); err != nil {
		t.Fatal(err)
	}
	return d
}

// notesValidationDoc has footnotes and endnotes (P3c.14): in the body and a
// table cell, with several paragraphs, a link and an image in a note, one
// removed note, and template tags filled inside notes.
func notesValidationDoc(t *testing.T) *docx.Document {
	t.Helper()
	d := docx.New()
	b := d.Body()
	p := b.AddParagraph()
	p.AddRun("A claim that needs a source.")
	f := p.AddFootnote("Source: {{source}}.")
	more := f.AddParagraph()
	more.AddRun("See also ")
	link, err := more.AddHyperlink("https://example.com/", docx.HyperlinkOptions{})
	if err != nil {
		t.Fatal(err)
	}
	link.AddRun("example.com")
	if _, err := f.AddParagraph().AddRun("").AddImage(bytes.NewReader(pngBytes(t, 16, 8, 0x40)), docx.ImageOptions{AltText: "note picture"}); err != nil {
		t.Fatal(err)
	}
	b.AddParagraph().AddFootnote("A note that is removed again.")
	tbl := b.AddTable(1, 2, docx.TableOptions{})
	for row := range tbl.Rows() {
		for cell := range row.Cells() {
			cell.SetText("Cell").AddFootnote("A note referenced from a table cell.")
		}
	}
	q := b.AddParagraph()
	q.AddRun("An endnote follows.")
	q.AddEndnote("Endnote {{#if ok}}with a condition{{/if}}.")
	for n := range d.Footnotes() {
		if n.Text() == " A note that is removed again.\n" {
			if err := n.Remove(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := template.Execute(d, map[string]any{"source": "the annual report", "ok": true}, template.Options{}); err != nil {
		t.Fatal(err)
	}
	return d
}

// floatingDoc places floating pictures with every wrap mode in the body,
// floating pictures in a table cell and in a header, a cropped picture, and
// an SVG picture with its PNG fallback, inline and floating.
func floatingDoc(t *testing.T) *docx.Document {
	t.Helper()
	d := docx.New()
	d.Styles().EnsureBuiltin(docx.StyleTableGrid)
	b := d.Body()
	lorem := "Lorem ipsum dolor sit amet, consectetur adipiscing elit, sed do eiusmod tempor incididunt ut labore et dolore magna aliqua. " +
		"Ut enim ad minim veniam, quis nostrud exercitation ullamco laboris nisi ut aliquip ex ea commodo consequat."
	add := func(r *docx.Run, data []byte, opts docx.FloatOptions) {
		t.Helper()
		if _, err := r.AddFloatingImage(bytes.NewReader(data), opts); err != nil {
			t.Fatal(err)
		}
	}
	size := docx.ImageOptions{Width: docx.Inches(1).EMU(), AltText: "floating picture"}
	for _, c := range []struct {
		label string
		opts  docx.FloatOptions
	}{
		{"Square, left of the column", docx.FloatOptions{ImageOptions: size, Wrap: docx.WrapSquare}},
		{"Tight, right-aligned in the margin", docx.FloatOptions{ImageOptions: size, Wrap: docx.WrapTight,
			H: docx.Position{RelativeTo: docx.RelativeToMargin, Align: docx.FloatAlignRight}}},
		{"Top and bottom, centred on the page", docx.FloatOptions{ImageOptions: size, Wrap: docx.WrapTopAndBottom,
			H: docx.Position{RelativeTo: docx.RelativeToPage, Align: docx.FloatAlignCenter}}},
		{"None, 2 inches in and half an inch down", docx.FloatOptions{ImageOptions: size, Wrap: docx.WrapNone,
			H: docx.Position{Offset: docx.Inches(2).EMU()}, V: docx.Position{Offset: docx.Inches(0.5).EMU()}}},
		{"Behind the text, with distances", docx.FloatOptions{ImageOptions: size, Wrap: docx.WrapBehindText,
			Distance: &docx.WrapDistance{Top: 91440, Bottom: 91440, Left: 91440, Right: 91440}}},
		{"In front of the text, at the bottom of the margin", docx.FloatOptions{ImageOptions: size, Wrap: docx.WrapInFront,
			V: docx.Position{RelativeTo: docx.RelativeToMargin, Align: docx.FloatAlignBottom}, AllowOverlap: docx.Off()}},
	} {
		b.AddParagraph().AddRun(c.label).Font().SetBold(docx.On())
		p := b.AddParagraph()
		add(p.AddRun(""), pngBytes(t, 60, 40, 0x30), c.opts)
		p.AddRun(lorem + " " + lorem)
	}

	tbl := b.AddTable(1, 2, docx.TableOptions{Style: "TableGrid", ColWidth: []docx.Twip{4000, 4000}})
	for row := range tbl.Rows() {
		i := 0
		for cell := range row.Cells() {
			p := cell.SetText("")
			add(p.AddRun(""), pngBytes(t, 30, 30, 0x90), docx.FloatOptions{
				ImageOptions: docx.ImageOptions{Width: docx.Inches(0.5).EMU(), AltText: "cell picture"},
				LayoutInCell: []*bool{docx.On(), docx.Off()}[i],
			})
			p.AddRun(lorem)
			i++
		}
	}

	h := d.LastSection().SetHeader(docx.HeaderDefault)
	hp := h.SetText("Header with a floating logo")
	add(hp.AddRun(""), pngBytes(t, 40, 20, 0x10), docx.FloatOptions{
		ImageOptions: docx.ImageOptions{Width: docx.Inches(0.75).EMU(), AltText: "header logo"},
		H:            docx.Position{RelativeTo: docx.RelativeToMargin, Align: docx.FloatAlignRight},
		V:            docx.Position{RelativeTo: docx.RelativeToPage, Offset: docx.Inches(0.3).EMU()},
		Wrap:         docx.WrapNone,
	})

	b.AddParagraph().AddRun("Cropped: 20% off the left, 10% off the bottom")
	img, err := b.AddParagraph().AddRun("").AddImage(bytes.NewReader(pngBytes(t, 80, 40, 0x60)), docx.ImageOptions{AltText: "cropped"})
	if err != nil {
		t.Fatal(err)
	}
	img.SetCrop(docx.Crop{Left: docx.PercentThousandths(20), Bottom: docx.PercentThousandths(10)})

	svg := docx.ImageOptions{AltText: "SVG badge (PNG fallback in older viewers)", FallbackPNG: badgePNG(t)}
	b.AddParagraph().AddRun("SVG, inline:")
	if _, err := b.AddParagraph().AddRun("").AddImage(bytes.NewReader(badgeSVG(t)), svg); err != nil {
		t.Fatal(err)
	}
	b.AddParagraph().AddRun("SVG, floating right with square wrapping:")
	p := b.AddParagraph()
	add(p.AddRun(""), badgeSVG(t), docx.FloatOptions{ImageOptions: svg,
		H: docx.Position{RelativeTo: docx.RelativeToColumn, Align: docx.FloatAlignRight}})
	p.AddRun(lorem)
	return d
}

// templateDoc builds a template from scratch with the v0.5.0 templating
// features ({{else}}, formatters, inline conditions, image values in the
// body, a header and a row loop) and fills it.
func templateDoc(t *testing.T) *docx.Document {
	t.Helper()
	d := docx.New()
	d.Styles().EnsureBuiltin(docx.StyleTableGrid)
	b := d.Body()
	for _, s := range []string{
		`Client: {{client | upper}}, fee {{fee | currency "€" 2}}, due {{due | date "2 January 2006"}}.`,
		"Dear {{#if vip}}valued {{/if}}customer, status {{#if ok}}pass{{else}}fail{{/if}}.",
		"{{#if none}}", "Never shown.", "{{else}}", "Shown in place of an empty block.", "{{/if}}",
		"Logo: {{image logo}}",
		"Risk: {{risk}}; see {{site}}.",
	} {
		b.AddParagraph().AddRun(s)
	}
	tbl := b.AddTable(3, 2, docx.TableOptions{Style: "TableGrid", ColWidth: []docx.Twip{3000, 3000}})
	cells := [][]string{
		{"Item", "Picture"},
		{"{{#each items}}{{.name}}{{#if .new}} (new){{/if}}", "{{image .pic}}"},
		{"{{else}}No items", "—{{/each}}"},
	}
	r := 0
	for row := range tbl.Rows() {
		c := 0
		for cell := range row.Cells() {
			cell.SetText(cells[r][c])
			c++
		}
		r++
	}
	d.LastSection().SetHeader(docx.HeaderDefault).SetText("{{image logo}} Report")

	logo := pngBytes(t, 40, 20, 0x20)
	pic := func(shade uint8) template.Image {
		return template.Image{Data: pngBytes(t, 8, 8, shade), Width: docx.Inches(0.5).EMU(), AltText: "item picture"}
	}
	data := map[string]any{
		"client": "Acme", "fee": 1234.5, "due": "2026-12-15", "vip": true, "ok": false,
		"logo": template.Image{Data: logo, Width: docx.Inches(1).EMU(), AltText: "Logo"},
		"risk": template.Rich{Runs: []template.RichRun{
			{Text: "High", Bold: docx.On(), Color: "C00000"}, {Text: " (review\nby Friday)", Italic: docx.On(), Underline: docx.On()},
		}},
		"site": template.Rich{Runs: []template.RichRun{{Text: "the "}, {Text: "portal", Link: "https://example.com/portal"}}},
		"items": []any{
			map[string]any{"name": "First", "new": true, "pic": pic(0x40)},
			map[string]any{"name": "Second", "new": false, "pic": pic(0x80)},
		},
	}
	if _, err := template.Execute(d, data, template.Options{}); err != nil {
		t.Fatalf("template: %v", err)
	}
	return d
}

// structureDoc builds content and then edits it with every structural
// method: removals in the body, a cell and a header, row removal and
// insertion around vertical merges, and inserted paragraphs and tables.
func structureDoc(t *testing.T) *docx.Document {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	d := docx.New()
	d.Styles().EnsureBuiltin(docx.StyleTableGrid)
	b := d.Body()
	var ps []*docx.Paragraph
	for _, s := range []string{"Keep 1", "Drop", "Keep 2", "Drop with bookmark"} {
		ps = append(ps, b.AddParagraph())
		ps[len(ps)-1].AddRun(s)
	}
	_, err := ps[3].AddBookmark("Dropped")
	must(err)
	must(ps[1].Remove())
	must(ps[3].Remove())

	ps[0].InsertParagraphBefore("Inserted first")
	ps[2].InsertParagraphAfter("Inserted after Keep 2").AddPageNumber()

	tbl := ps[0].InsertTableAfter(4, 3, docx.TableOptions{Style: "TableGrid", ColWidth: []docx.Twip{2000, 2000, 2000}})
	rs := slices.Collect(tbl.Rows())
	col := func(r *docx.Row) *docx.Cell { return slices.Collect(r.Cells())[1] }
	col(rs[0]).SetVMerge(docx.VMergeStart)
	col(rs[1]).SetVMerge(docx.VMergeContinue)
	col(rs[2]).SetVMerge(docx.VMergeContinue)
	slices.Collect(rs[3].Cells())[0].SetShading("D9E2F3")
	must(rs[0].Remove())                 // the merge start passes down
	tbl.InsertRow(1, docx.RowOptions{})  // inside the merge
	tbl.InsertRow(99, docx.RowOptions{}) // copies the shaded last row
	tbl.InsertRow(0, docx.RowOptions{Header: true})
	tbl.InsertParagraphAfter("After the table")

	c := slices.Collect(slices.Collect(tbl.Rows())[2].Cells())[0]
	cp := c.SetText("cell text")
	cp.InsertTableAfter(1, 2, docx.TableOptions{Style: "TableGrid", ColWidth: []docx.Twip{900, 900}})
	must(cp.Remove())

	h := d.LastSection().SetHeader(docx.HeaderDefault)
	h.SetText("Header")
	h.AddTable(1, 1, docx.TableOptions{})
	hps := slices.Collect(h.Paragraphs())
	must(hps[len(hps)-1].Remove()) // the header gets a new final paragraph

	p := b.AddParagraph()
	p.AddRun("x")
	gone := p.AddRun("removed run")
	p.AddRun("y")
	must(gone.Remove())

	// Find and replace across split runs, with breaks and tabs.
	sp := b.AddParagraph()
	sp.AddRun("Dear CL").Font().SetBold(docx.On())
	sp.AddRun("IENT, see ")
	sp.AddRun("CLIENT")
	if res := d.Replace("CLIENT", "Acme Ltd\nAttn:\tLegal", docx.ReplaceOptions{}); res.Count != 2 {
		t.Fatalf("Replace: %+v", res)
	}
	return d
}

// corePropsDoc sets every core property the API exposes, on a document that
// had no docProps/core.xml.
func corePropsDoc() *docx.Document {
	d := docx.New()
	d.Body().AddParagraph().AddRun("Core properties")
	cp := d.CoreProperties()
	cp.SetTitle("Validation: core properties & <escaping>")
	cp.SetSubject("docx-go")
	cp.SetAuthor("docx-go tests")
	cp.SetKeywords("validation; core.xml")
	cp.SetDescription("Every core property docx-go writes.")
	cp.SetCategory("Test")
	cp.SetLastModifiedBy("docx-go tests")
	cp.SetRevision(2)
	cp.SetCreated(time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC))
	cp.SetModified(time.Date(2026, 11, 14, 10, 0, 0, 0, time.UTC))
	return d
}

// formattingOrderDoc sets every paragraph and run property in reverse schema
// order, on a paragraph, a run, and a style. A setter that appends instead of
// inserting at its xs:sequence position produces a schema error here.
func formattingOrderDoc() *docx.Document {
	d := docx.New()
	st := d.Styles()
	st.EnsureBuiltin(docx.StyleHeading1)

	applyPara := func(f *docx.ParagraphFormat) {
		line := docx.LineSpacing240(276)
		f.SetMirrorIndents(docx.On())
		f.SetContextualSpacing(docx.On())
		f.SetHangingIndent(tw(100))
		f.SetFirstLineIndent(nil)
		f.SetRightIndent(tw(200))
		f.SetLeftIndent(tw(300))
		f.SetLineSpacingAuto(line)
		after, before := docx.Twip(120), docx.Twip(240)
		f.SetSpaceAfter(&after)
		f.SetSpaceBefore(&before)
		f.SetAlignment(docx.AlignJustify)
		lvl := int64(1)
		f.SetOutlineLevel(&lvl)
		f.SetTabStops([]docx.TabStop{
			{Position: 9000, Align: docx.TabAlignRight, Leader: docx.TabLeaderDot},
			{Position: 4500, Align: docx.TabAlignCenter},
			{Position: 2000, Align: docx.TabAlignClear},
			{Position: 720, Align: docx.TabAlignDecimal, Leader: docx.TabLeaderMiddleDot},
		})
		f.SetShading("F2F2F2")
		edge := &docx.Border{Style: docx.BorderSingle, Width: 6, Space: 1, Color: "1F3864"}
		f.SetBorders(docx.ParagraphBorderOptions{
			Top: edge, Left: edge, Bottom: edge, Right: edge,
			Between: &docx.Border{Style: docx.BorderDotted, Width: 4},
			Bar:     &docx.Border{Style: docx.BorderDouble, Width: 4},
		})
		f.SetSuppressLineNumbers(docx.On())
		f.SetWidowControl(docx.On())
		f.SetPageBreakBefore(docx.On())
		f.SetKeepLines(docx.On())
		f.SetKeepNext(docx.On())
		f.SetStyle("Heading1")
	}
	applyFont := func(f *docx.RunFont) {
		f.SetVertAlign(docx.VertAlignSuperscript)
		f.SetUnderline(docx.UnderlineSingle)
		f.SetColor("336699")
		f.SetSizePt(13)
		f.SetStrike(docx.On())
		f.SetItalic(docx.On())
		f.SetBold(docx.On())
		f.SetName("Arial")
		f.SetStyle("Strong")
	}

	p := d.Body().AddParagraph()
	applyPara(p.Format())
	r := p.AddRun("ordered")
	applyFont(r.Font())

	s := st.AddParagraphStyle("Probe", "Probe", docx.StyleOptions{})
	applyPara(s.Format())
	applyFont(s.Font())
	// A style's own pPr/rPr cannot reference another style.
	s.Format().SetStyle("")
	s.Font().SetStyle("")
	st.DocDefaultsFont().SetSizePt(10)
	st.DocDefaultsFormat().SetKeepNext(docx.On())
	return d
}

func baselineDoc() *docx.Document {
	d := docx.New()
	d.Body().AddParagraph().AddRun("Hello")
	return d
}

func jpegBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 24, 12)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func gifBytes(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	pal := image.NewPaletted(image.Rect(0, 0, 16, 16), color.Palette{color.Black, color.White})
	if err := gif.Encode(&buf, pal, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// featuresDoc exercises: styles (built-in, custom paragraph/character/table,
// docDefaults), bookmarks, internal and external links, images in the body, a
// table cell, a header and a hyperlink, PNG/JPEG/GIF, formatted tables, and
// fields (generic, PAGE/NUMPAGES, TOC, updateFields).
func featuresDoc(t *testing.T) *docx.Document {
	d := docx.New()
	body := d.Body()
	st := d.Styles()

	for _, b := range []docx.BuiltinStyle{
		docx.StyleNormal, docx.StyleTitle, docx.StyleHeading1, docx.StyleHeading2, docx.StyleHeading3,
		docx.StyleHyperlink, docx.StyleTableGrid, docx.StyleTOC1, docx.StyleTOC2, docx.StyleTOC3, docx.StyleCaption,
	} {
		st.EnsureBuiltin(b)
	}
	prio := int64(20)
	callout := st.AddParagraphStyle("Callout", "Callout", docx.StyleOptions{
		BasedOn: "Normal", Next: "Callout", UIPriority: &prio, QuickStyle: true,
	})
	callout.Font().SetBold(docx.On())
	callout.Font().SetColor("C00000")
	callout.Format().SetKeepNext(docx.On())
	st.AddCharacterStyle("Code", "Code", docx.StyleOptions{BasedOn: "DefaultParagraphFont"}).Font().SetName("Consolas")
	st.AddTableStyle("Report", "Report", docx.StyleOptions{BasedOn: "TableNormal"})
	st.DocDefaultsFont().SetSizePt(11)
	after := docx.Pt(6)
	st.DocDefaultsFormat().SetSpaceAfter(&after)

	// Headings with bookmarks, a TOC, links.
	if _, err := d.AddTOC(docx.TOCOptions{Hyperlinks: true}); err != nil {
		t.Fatal(err)
	}
	h := body.AddParagraph()
	h.Format().SetStyle("Heading1")
	h.AddRun("Introduction")
	if _, err := h.AddBookmark("intro"); err != nil {
		t.Fatal(err)
	}
	p := body.AddParagraph()
	p.Format().SetStyle("Callout")
	p.AddRun("See ")
	il, err := p.AddInternalLink("intro", docx.HyperlinkOptions{Tooltip: "back"})
	if err != nil {
		t.Fatal(err)
	}
	il.AddRun("the introduction")
	p.AddRun(" and ")
	el, err := p.AddHyperlink("https://example.com/a?b=1&c=2", docx.HyperlinkOptions{History: docx.Off()})
	if err != nil {
		t.Fatal(err)
	}
	el.AddRun("an external page")
	p.AddField(`REF intro \h`, "Introduction")

	// Images: PNG, JPEG, GIF in the body, one inside a hyperlink.
	pic := body.AddParagraph()
	for _, data := range [][]byte{pngBytes(t, 40, 20, 5), jpegBytes(t), gifBytes(t)} {
		if _, err := pic.AddRun("").AddImage(bytes.NewReader(data), docx.ImageOptions{AltText: "sample", Title: "t"}); err != nil {
			t.Fatal(err)
		}
	}
	linked, err := body.AddParagraph().AddHyperlink("https://example.com/img", docx.HyperlinkOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := linked.AddRun("").AddImage(bytes.NewReader(pngBytes(t, 8, 8, 9)), docx.ImageOptions{AltText: "linked"}); err != nil {
		t.Fatal(err)
	}

	// Formatted table: borders, widths in each unit, margins, layout, shading,
	// merged cell, header and cantSplit rows, an image in a cell.
	tbl := body.AddTable(3, 3, docx.TableOptions{Style: "TableGrid", ColWidth: []docx.Twip{2000, 3000, 3000}})
	tbl.SetWidth(docx.WidthPercent(docx.Percent(100)))
	tbl.SetLayout(docx.LayoutFixed)
	edge := &docx.Border{Style: docx.BorderSingle, Width: 4, Color: "808080"}
	tbl.SetBorders(docx.BorderOptions{Top: edge, Left: edge, Bottom: edge, Right: edge, InsideH: edge, InsideV: edge})
	pad := docx.Pt(3)
	tbl.SetCellMargins(docx.CellMargins{Top: &pad, Left: &pad, Bottom: &pad, Right: &pad})
	var rows []*docx.Row
	for r := range tbl.Rows() {
		rows = append(rows, r)
	}
	rows[0].SetHeader(true)
	rows[0].SetCantSplit(docx.On())
	var c00, c01, c11 *docx.Cell
	for i, c := range cellsIn(rows[0]) {
		c.SetShading("1F3864")
		if i == 0 {
			c00 = c
		}
		if i == 1 {
			c01 = c
		}
	}
	c00.SetWidth(docx.WidthTwips(2000))
	c01.SetWidth(docx.WidthPercent(docx.Percent(40)))
	cellsIn(rows[0])[2].SetWidth(docx.WidthAuto())
	c00.SetBorders(docx.BorderOptions{
		Top:   &docx.Border{Style: docx.BorderDouble, Width: 6},
		TL2BR: &docx.Border{Style: docx.BorderSingle, Width: 4},
	})
	c11 = cellsIn(rows[1])[1]
	c11.SetSpan(1, 2)
	if _, err := c11.AddParagraph().AddRun("").AddImage(bytes.NewReader(pngBytes(t, 10, 10, 3)), docx.ImageOptions{AltText: "in cell"}); err != nil {
		t.Fatal(err)
	}

	// Header with an image and a link; footer with Page X of Y.
	hdr := d.LastSection().SetHeader(docx.HeaderDefault)
	hp := hdr.AddParagraph()
	if _, err := hp.AddRun("").AddImage(bytes.NewReader(pngBytes(t, 20, 10, 1)), docx.ImageOptions{AltText: "logo"}); err != nil {
		t.Fatal(err)
	}
	hl, err := hp.AddHyperlink("https://example.com/h", docx.HyperlinkOptions{})
	if err != nil {
		t.Fatal(err)
	}
	hl.AddRun("home")
	ftr := d.LastSection().SetFooter(docx.FooterDefault)
	fp := ftr.AddParagraph()
	fp.AddRun("Page ")
	fp.AddPageNumber()
	fp.AddRun(" of ")
	fp.AddPageCount()

	d.SetUpdateFieldsOnOpen(true)
	return d
}

func cellsIn(r *docx.Row) []*docx.Cell {
	var out []*docx.Cell
	for c := range r.Cells() {
		out = append(out, c)
	}
	return out
}
