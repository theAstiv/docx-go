package docx_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/docx"
	"github.com/theAstiv/docx-go/docx/template"
)

// P3c.14: creating, reading, editing and removing footnotes and endnotes.

func footnotes(d *docx.Document) []*docx.Footnote {
	var out []*docx.Footnote
	for f := range d.Footnotes() {
		out = append(out, f)
	}
	return out
}

func endnotes(d *docx.Document) []*docx.Endnote {
	var out []*docx.Endnote
	for e := range d.Endnotes() {
		out = append(out, e)
	}
	return out
}

func TestAddFootnote_NewDocument(t *testing.T) {
	d := docx.New()
	p := d.Body().AddParagraph()
	p.AddRun("Body text")
	f := p.AddFootnote("First note.")
	if f == nil {
		t.Fatal("AddFootnote returned nil")
	}
	if f.ID() != 1 {
		t.Errorf("first footnote id = %d, want 1", f.ID())
	}
	f2 := d.Body().AddParagraph().AddFootnote("Second\tnote\nline two")
	if f2.ID() != 2 {
		t.Errorf("second footnote id = %d, want 2", f2.ID())
	}
	e := p.AddEndnote("An endnote.")
	if e == nil || e.ID() != 1 {
		t.Fatalf("AddEndnote = %v", e)
	}
	if got := f.Text(); got != " First note.\n" {
		t.Errorf("footnote text = %q", got)
	}
	if got := f2.Text(); got != " Second\tnote\nline two\n" {
		t.Errorf("second footnote text = %q", got)
	}
	// Notes are not body text.
	if got := d.Text(); strings.Contains(got, "note") {
		t.Errorf("Document.Text includes note text: %q", got)
	}

	parts := savedParts(t, d)
	ct := string(parts["[Content_Types].xml"])
	for _, want := range []string{"/word/footnotes.xml", "footnotes+xml", "/word/endnotes.xml", "endnotes+xml"} {
		if !strings.Contains(ct, want) {
			t.Errorf("content types lack %s:\n%s", want, ct)
		}
	}
	rels := string(parts["word/_rels/document.xml.rels"])
	for _, want := range []string{"relationships/footnotes", "relationships/endnotes", "relationships/settings"} {
		if !strings.Contains(rels, want) {
			t.Errorf("document rels lack %s:\n%s", want, rels)
		}
	}
	set := string(parts["word/settings.xml"])
	if !hasElem(set, "footnotePr", "") || !hasElem(set, "endnotePr", "") || !hasElem(set, "footnote", "-1") || !hasElem(set, "footnote", "0") {
		t.Errorf("settings lack the note properties:\n%s", set)
	}
	fn := string(parts["word/footnotes.xml"])
	for _, want := range []string{"separator", "continuationSeparator", "footnoteRef", "FootnoteText"} {
		if !strings.Contains(fn, want) {
			t.Errorf("footnotes.xml lacks %s:\n%s", want, fn)
		}
	}
	doc := string(parts["word/document.xml"])
	if !hasElem(doc, "footnoteReference", "1") || !hasElem(doc, "footnoteReference", "2") || !hasElem(doc, "endnoteReference", "1") {
		t.Errorf("references missing:\n%s", doc)
	}
	sty := string(parts["word/styles.xml"])
	for _, want := range []string{"FootnoteText", "FootnoteReference", "EndnoteText", "EndnoteReference", "superscript"} {
		if !strings.Contains(sty, want) {
			t.Errorf("styles lack %s", want)
		}
	}

	r := reopen(t, d)
	got := footnotes(r)
	if len(got) != 2 || got[0].ID() != 1 || got[1].Text() != " Second\tnote\nline two\n" {
		t.Fatalf("reopened footnotes = %v", got)
	}
	if en := endnotes(r); len(en) != 1 || en[0].Text() != " An endnote.\n" {
		t.Errorf("reopened endnotes = %v", en)
	}
}

// A third note after a reopen takes the next id, and the separators and
// settings are not added twice.
func TestAddFootnote_ExistingPart(t *testing.T) {
	d := docx.New()
	d.Body().AddParagraph().AddFootnote("one")
	r := reopen(t, d)
	f := r.Body().AddParagraph().AddFootnote("two")
	if f == nil || f.ID() != 2 {
		t.Fatalf("AddFootnote on reopened document = %v", f)
	}
	parts := savedParts(t, r)
	if n := strings.Count(string(parts["word/footnotes.xml"]), `type="separator"`); n != 1 {
		t.Errorf("%d separator notes", n)
	}
	if n := strings.Count(string(parts["word/settings.xml"]), "footnotePr"); n != 2 { // start and end tag
		t.Errorf("footnotePr written %d times:\n%s", n/2, parts["word/settings.xml"])
	}
	if n := strings.Count(string(parts["word/_rels/document.xml.rels"]), "relationships/footnotes"); n != 1 {
		t.Errorf("%d footnotes relationships", n)
	}
}

func TestAddFootnote_Placement(t *testing.T) {
	d := docx.New()
	tbl := d.Body().AddTable(1, 1, docx.TableOptions{})
	var cell *docx.Cell
	for row := range tbl.Rows() {
		for c := range row.Cells() {
			cell = c
		}
	}
	var cp *docx.Paragraph
	for p := range cell.Paragraphs() {
		cp = p
	}
	if cp.AddFootnote("in a cell") == nil {
		t.Error("AddFootnote in a body table cell returned nil")
	}
	h := d.LastSection().SetHeader(docx.HeaderDefault)
	var hp *docx.Paragraph
	for p := range h.Paragraphs() {
		hp = p
	}
	if hp.AddFootnote("in a header") != nil {
		t.Error("AddFootnote in a header returned a note")
	}
	if strings.Contains(h.Text(), "\u0000") || hasElem(string(savedParts(t, d)["word/header1.xml"]), "footnoteReference", "") {
		t.Error("header got a footnote reference")
	}
	note := footnotes(d)[0]
	var np *docx.Paragraph
	for p := range note.Paragraphs() {
		np = p
	}
	if np.AddFootnote("in a note") != nil {
		t.Error("AddFootnote in a note returned a note")
	}
	gone := d.Body().AddParagraph()
	if err := gone.Remove(); err != nil {
		t.Fatal(err)
	}
	if gone.AddEndnote("detached") != nil {
		t.Error("AddEndnote on a removed paragraph returned a note")
	}
	if n := len(endnotes(d)); n != 0 {
		t.Errorf("%d endnotes", n)
	}
}

func TestFootnote_Edit(t *testing.T) {
	d := docx.New()
	f := d.Body().AddParagraph().AddFootnote("first")
	p := f.AddParagraph()
	p.AddRun("second paragraph")
	if got := f.Text(); got != " first\nsecond paragraph\n" {
		t.Errorf("text = %q", got)
	}
	if p.Format().Style() != "FootnoteText" {
		t.Errorf("added paragraph style = %q", p.Format().Style())
	}
	// A link in a note belongs to the footnotes part's relationships.
	h, err := p.AddHyperlink("https://example.com/", docx.HyperlinkOptions{})
	if err != nil {
		t.Fatal(err)
	}
	h.AddRun("link")
	parts := savedParts(t, d)
	if rels := string(parts["word/_rels/footnotes.xml.rels"]); !strings.Contains(rels, "https://example.com/") {
		t.Errorf("footnotes.xml.rels lacks the link:\n%s", rels)
	}
	if strings.Contains(string(parts["word/_rels/document.xml.rels"]), "example.com") {
		t.Error("the note's link went on the document's relationships")
	}
	// A paragraph of a note can be removed; the note keeps a paragraph.
	n := 0
	for q := range f.Paragraphs() {
		if err := q.Remove(); err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != 2 {
		t.Errorf("visited %d paragraphs", n)
	}
	if got := f.Text(); got != "\n" {
		t.Errorf("text after removing every paragraph = %q", got)
	}
}

// Removing a note removes its references, and with them the comments the
// note alone referenced.
func TestFootnote_Remove(t *testing.T) {
	d := notesDoc(t, `<w:p><w:r><w:t>a</w:t></w:r>`+footnoteRef("1")+`</w:p>`+
		`<w:p><w:r><w:t>b</w:t></w:r>`+footnoteRef("2")+footnoteRef("2")+`</w:p>`)
	notes := footnotes(d)
	if len(notes) != 2 {
		t.Fatalf("%d footnotes", len(notes))
	}
	if err := notes[1].Remove(); err != nil {
		t.Fatal(err)
	}
	if err := notes[1].Remove(); !errors.Is(err, docx.ErrNotInDocument) {
		t.Errorf("second Remove = %v, want ErrNotInDocument", err)
	}
	parts := savedParts(t, d)
	if doc := string(parts["word/document.xml"]); hasElem(doc, "footnoteReference", "2") || !hasElem(doc, "footnoteReference", "1") {
		t.Errorf("document.xml after removing footnote 2:\n%s", doc)
	}
	fn := string(parts["word/footnotes.xml"])
	if strings.Contains(fn, "note two") || !strings.Contains(fn, "note one") {
		t.Errorf("footnotes.xml after removing footnote 2:\n%s", fn)
	}
	if n := len(footnotes(reopen(t, d))); n != 1 {
		t.Errorf("%d footnotes after reopen", n)
	}
}

func TestFootnote_RemoveTakesComment(t *testing.T) {
	data := zipFiles(t, map[string]string{
		"[Content_Types].xml": contentTypes,
		"_rels/.rels":         rels(rel("rId1", relDoc, "word/document.xml")),
		"word/_rels/document.xml.rels": rels(
			rel("rId1", relFootnotes, "footnotes.xml"),
			rel("rId2", relComments, "comments.xml")),
		"word/document.xml": `<w:document ` + notesNS + `><w:body><w:p>` + footnoteRef("2") + `</w:p><w:sectPr/></w:body></w:document>`,
		"word/footnotes.xml": strings.Replace(footnotesXML, `<w:t>note two</w:t></w:r>`,
			`<w:t>note two</w:t></w:r><w:r><w:commentReference w:id="5"/></w:r>`, 1),
		"word/comments.xml": commentsXML,
	})
	d2, err := docx.OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	for n := range d2.Footnotes() {
		if n.ID() == 2 {
			if err := n.Remove(); err != nil {
				t.Fatal(err)
			}
		}
	}
	c := string(savedParts(t, d2)["word/comments.xml"])
	if strings.Contains(c, "comment five") || !strings.Contains(c, "comment six") {
		t.Errorf("comments.xml after removing the note that referenced comment 5:\n%s", c)
	}
}

// Removing the paragraph holding a reference removes the note (C3), and a
// comment that note referenced.
func TestNotes_RemovingReferenceRemovesNoteComment(t *testing.T) {
	data := zipFiles(t, map[string]string{
		"[Content_Types].xml": contentTypes,
		"_rels/.rels":         rels(rel("rId1", relDoc, "word/document.xml")),
		"word/_rels/document.xml.rels": rels(
			rel("rId1", relFootnotes, "footnotes.xml"),
			rel("rId2", relComments, "comments.xml")),
		"word/document.xml": `<w:document ` + notesNS + `><w:body><w:p>` + footnoteRef("2") + `</w:p><w:p/><w:sectPr/></w:body></w:document>`,
		"word/footnotes.xml": strings.Replace(footnotesXML, `<w:t>note two</w:t></w:r>`,
			`<w:t>note two</w:t></w:r><w:r><w:commentReference w:id="5"/></w:r>`, 1),
		"word/comments.xml": commentsXML,
	})
	d, err := docx.OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := nthParagraph(d, 0).Remove(); err != nil {
		t.Fatal(err)
	}
	parts := savedParts(t, d)
	if fn := string(parts["word/footnotes.xml"]); strings.Contains(fn, "note two") {
		t.Errorf("footnote 2 kept:\n%s", fn)
	}
	if c := string(parts["word/comments.xml"]); strings.Contains(c, "comment five") {
		t.Errorf("comment 5 kept:\n%s", c)
	}
}

// Notes nobody changes keep their bytes, even when they were handed out for
// editing.
func TestNotes_UntouchedPartKeepsBytes(t *testing.T) {
	d := notesDoc(t, `<w:p>`+footnoteRef("1")+footnoteRef("2")+`</w:p>`)
	for f := range d.Footnotes() {
		_ = f.Text()
	}
	d.Replace("absent", "x", docx.ReplaceOptions{})
	nthParagraph(d, 0).AddRun("more")
	if got := string(savedParts(t, d)["word/footnotes.xml"]); got != footnotesXML {
		t.Errorf("footnotes.xml rewritten:\n%s", got)
	}
}

func TestReplace_Notes(t *testing.T) {
	d := docx.New()
	d.Body().AddParagraph().AddRun("alpha")
	d.Body().AddParagraph().AddFootnote("alpha in a note")
	d.Body().AddParagraph().AddEndnote("alpha in an endnote")
	r := reopen(t, d)
	if res := r.Replace("alpha", "beta", docx.ReplaceOptions{SkipNotes: true}); res.Count != 1 {
		t.Errorf("SkipNotes: count = %d, want 1", res.Count)
	}
	if res := r.Replace("alpha", "gamma", docx.ReplaceOptions{}); res.Count != 2 {
		t.Errorf("count = %d, want 2", res.Count)
	}
	r = reopen(t, r)
	if got := footnotes(r)[0].Text(); got != " gamma in a note\n" {
		t.Errorf("footnote = %q", got)
	}
	if got := endnotes(r)[0].Text(); got != " gamma in an endnote\n" {
		t.Errorf("endnote = %q", got)
	}
}

func TestTemplate_Notes(t *testing.T) {
	d := docx.New()
	d.Body().AddParagraph().AddRun("{{title}}")
	d.Body().AddParagraph().AddFootnote("Source: {{source}}")
	f := d.Body().AddParagraph().AddEndnote("{{#each items}}")
	f.AddParagraph().AddRun("- {{.}}")
	f.AddParagraph().AddRun("{{/each}}")
	r := reopen(t, d)
	ps, err := template.Placeholders(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 5 {
		t.Errorf("placeholders = %d, want 5: %v", len(ps), ps)
	}
	issues, err := template.Execute(r, map[string]any{"title": "T", "source": "S", "items": []any{"a", "b"}}, template.Options{})
	if err != nil {
		t.Fatalf("Execute: %v %v", err, issues)
	}
	r = reopen(t, r)
	if got := footnotes(r)[0].Text(); got != " Source: S\n" {
		t.Errorf("footnote = %q", got)
	}
	if got := endnotes(r)[0].Text(); got != "- a\n- b\n" {
		t.Errorf("endnote = %q", got)
	}
}

// A failed Execute leaves the notes as they were.
func TestTemplate_NotesFailureKeepsNotes(t *testing.T) {
	d := docx.New()
	d.Body().AddParagraph().AddFootnote("{{missing}}")
	r := reopen(t, d)
	before := saveBytes(t, r)
	if _, err := template.Execute(r, map[string]any{}, template.Options{}); err == nil {
		t.Fatal("Execute with a missing key succeeded")
	}
	if !bytes.Equal(before, saveBytes(t, r)) {
		t.Error("a failed Execute changed the document")
	}
}

// A notes part that cannot be typed (a note id that is not a number) is
// kept as bytes: the document opens, saves unchanged, and gets no second
// footnotes part.
func TestNotes_UnparseablePartKept(t *testing.T) {
	bad := strings.Replace(footnotesXML, `<w:footnote w:id="2">`, `<w:footnote w:id="two">`, 1)
	data := zipFiles(t, map[string]string{
		"[Content_Types].xml":          contentTypes,
		"_rels/.rels":                  rels(rel("rId1", relDoc, "word/document.xml")),
		"word/_rels/document.xml.rels": rels(rel("rId1", relFootnotes, "footnotes.xml")),
		"word/document.xml":            `<w:document ` + notesNS + `><w:body><w:p>` + footnoteRef("1") + `</w:p><w:sectPr/></w:body></w:document>`,
		"word/footnotes.xml":           bad,
	})
	d, err := docx.OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(footnotes(d)); n != 0 {
		t.Errorf("%d footnotes from an unparseable part", n)
	}
	if d.Body().AddParagraph().AddFootnote("x") != nil {
		t.Error("AddFootnote with an unparseable part returned a note")
	}
	// Still scanned for ids: the bookmark name in note 1 is taken.
	if _, err := nthParagraph(d, 0).AddBookmark("Intro"); !errors.Is(err, docx.ErrDuplicateBookmark) {
		t.Errorf("AddBookmark = %v, want ErrDuplicateBookmark", err)
	}
	parts := savedParts(t, d)
	if got := string(parts["word/footnotes.xml"]); got != bad {
		t.Errorf("unparseable footnotes.xml rewritten:\n%s", got)
	}
	for name := range parts {
		if strings.Contains(name, "footnotes") && name != "word/footnotes.xml" {
			t.Errorf("a second footnotes part was saved: %s", name)
		}
	}
}

// A drawing added to a note takes an id unique across the document.
func TestNotes_ImageInNote(t *testing.T) {
	d := notesDoc(t, `<w:p>`+footnoteRef("1")+footnoteRef("2")+`</w:p>`)
	var note *docx.Footnote
	for f := range d.Footnotes() {
		note = f
	}
	run := note.AddParagraph().AddRun("")
	if _, err := run.AddImage(bytes.NewReader(pngBytes(t, 4, 4, 10)), docx.ImageOptions{}); err != nil {
		t.Fatal(err)
	}
	parts := savedParts(t, d)
	fn := string(parts["word/footnotes.xml"])
	if !hasElem(fn, "docPr", "41") {
		t.Errorf("drawing in a note does not take id 41:\n%s", fn)
	}
	if rels := string(parts["word/_rels/footnotes.xml.rels"]); !strings.Contains(rels, "relationships/image") {
		t.Errorf("image relationship not on the footnotes part:\n%s", rels)
	}
}
