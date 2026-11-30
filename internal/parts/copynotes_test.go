package parts

import (
	"bytes"
	"encoding/xml"
	"strconv"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/opc"
	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// notesDoc builds a saved and reopened package whose body is body (XML) and
// whose footnotes (endnotes) part holds a note per id in fn (en), with the
// text "<prefix> fn <id>" ("<prefix> en <id>").
func notesDoc(t *testing.T, prefix, body string, fn, en []int64) *Package {
	t.Helper()
	p := New()
	add := func(notes *[]*wml.CT_FtnEdn, endnote bool, ids []int64) {
		kind := " fn "
		if endnote {
			kind = " en "
		}
		for _, id := range ids {
			*notes = append(*notes, &wml.CT_FtnEdn{Endnote: endnote, ID: id,
				Children: []wml.BlockElement{textPara(prefix + kind + strconv.FormatInt(id, 10))}})
		}
	}
	if len(fn) > 0 {
		add(p.EnsureFootnotesPart(), false, fn)
	}
	if len(en) > 0 {
		add(p.EnsureEndnotesPart(), true, en)
	}
	if err := p.DocPart.Parse(docXML(`xmlns:r="`+ns.R+`"`, body)); err != nil {
		t.Fatal(err)
	}
	_, re := saveReopen(t, p, "")
	return re
}

func fnRef(id int) string {
	return `<w:r><w:footnoteReference w:id="` + strconv.Itoa(id) + `"/></w:r>`
}

func enRef(id int) string {
	return `<w:r><w:endnoteReference w:id="` + strconv.Itoa(id) + `"/></w:r>`
}

// insRef is a footnote reference inside a tracked insertion, which the
// typed model keeps raw.
func insRef(id int) string {
	return `<w:ins w:id="90" w:author="a" w:date="2020-01-01T00:00:00Z">` + fnRef(id) + `</w:ins>`
}

// noteTexts maps each note id of kind in p to its text.
func noteTexts(p *Package, kind NoteKind) map[int64]string {
	out := map[int64]string{}
	for _, n := range p.NoteList(kind) {
		if n.IsNormal() {
			out[n.ID] = strings.TrimSpace(wml.BlocksText(n.Children))
		}
	}
	return out
}

// refTexts returns, in body order, the text of the note each footnote and
// endnote reference of blocks leads to ("fn?"/"en?" when it leads nowhere).
func refTexts(p *Package, blocks []wml.BlockElement) []string {
	var scan wml.IDScan
	wml.ScanBlocks(blocks, &scan)
	fn, en := noteTexts(p, Footnotes), noteTexts(p, Endnotes)
	var out []string
	for _, r := range scan.Refs {
		switch r.Kind {
		case wml.MarkFootnoteRef:
			if s, ok := fn[r.ID]; ok {
				out = append(out, s)
			} else {
				out = append(out, "fn?")
			}
		case wml.MarkEndnoteRef:
			if s, ok := en[r.ID]; ok {
				out = append(out, s)
			} else {
				out = append(out, "en?")
			}
		}
	}
	return out
}

// Notes referenced by appended content are copied under ids the target does
// not use, typed and raw references alike are renumbered, a reference to a
// missing note is dropped, and a missing endnotes part is created.
func TestApplySections_Notes(t *testing.T) {
	src := notesDoc(t, "src",
		`<w:p>`+fnRef(1)+enRef(1)+`</w:p><w:p>`+insRef(2)+`</w:p><w:p>`+fnRef(7)+`</w:p>`, // 7: no such note
		[]int64{1, 2, 3}, []int64{1}) // footnote 3 is not referenced
	dst := notesDoc(t, "dst", `<w:p>`+fnRef(1)+fnRef(2)+`</w:p><w:p>`+fnRef(5)+`</w:p>`, // 5: dangling in the target
		[]int64{1, 2}, nil)
	if dst.NotePath(Endnotes) != "" {
		t.Fatal("target has an endnotes part")
	}
	before := len(dst.DocPart.Body().Children)
	_, fx := mergeDoc(t, dst, src, -1, SectionOptions{Mode: UseTarget, PageBreakBefore: false})
	if fx.DroppedNoteRefs != 1 || fx.NoteRefs != 3 {
		t.Errorf("DroppedNoteRefs %d, NoteRefs %d; want 1, 3", fx.DroppedNoteRefs, fx.NoteRefs)
	}
	// Above every id the target's notes and references use (5 included).
	if fx.FootnoteMap[1] != 6 || fx.FootnoteMap[2] != 7 || fx.EndnoteMap[1] != 1 {
		t.Errorf("FootnoteMap %v, EndnoteMap %v", fx.FootnoteMap, fx.EndnoteMap)
	}
	_, re := saveReopen(t, dst, "sections-notes.docx")
	checkPackage(t, re) // checkNoteRefs would object to the target's own dangling reference
	body := re.DocPart.Body().Children
	if got, want := strings.Join(refTexts(re, body[before:]), "|"), "src fn 1|src en 1|src fn 2"; got != want {
		t.Errorf("appended references lead to %q, want %q", got, want)
	}
	if got, want := strings.Join(refTexts(re, body[:before]), "|"), "dst fn 1|dst fn 2|fn?"; got != want {
		t.Errorf("target references lead to %q, want %q", got, want)
	}
	if !bytes.Contains(blocksXML(t, body[before+1:before+2]), []byte(`id="7"`)) {
		t.Errorf("the raw reference was not renumbered: %s", blocksXML(t, body[before+1:before+2]))
	}
	if _, ok := noteTexts(re, Footnotes)[5]; ok {
		t.Error("a copied note took id 5, which a target reference uses")
	}
	if len(noteTexts(re, Footnotes)) != 4 {
		t.Errorf("footnotes %v; the unreferenced source note must not be copied", noteTexts(re, Footnotes))
	}
	if ids := re.SetPart.CT().NotePrIDs(true); len(ids) != 2 {
		t.Errorf("settings endnotePr lists %v", ids)
	}
}

// A target whose separator notes are 0 and 1 (Word 2007, POI) gives a
// copied note an id above both.
func TestApplySections_NotesOldSeparators(t *testing.T) {
	dst := openFixture(t, "poi/headerPic.docx")
	src := notesDoc(t, "src", `<w:p>`+fnRef(1)+`</w:p>`, []int64{1}, nil)
	_, fx := mergeDoc(t, dst, src, -1, SectionOptions{Mode: KeepSource, PageBreakBefore: false})
	if fx.FootnoteMap[1] != 2 {
		t.Errorf("FootnoteMap = %v, want 1 → 2", fx.FootnoteMap)
	}
	_, re := saveReopen(t, dst, "sections-notes-old-separators.docx")
	checkSectionsPackage(t, re)
	if got := strings.Join(refTexts(re, re.DocPart.Body().Children), "|"); got != "src fn 1" {
		t.Errorf("references lead to %q", got)
	}
}

// A document appended to itself gets a second copy of each note it
// references.
func TestApplySections_NotesSelfAppend(t *testing.T) {
	p := notesDoc(t, "x", `<w:p>`+fnRef(1)+`</w:p><w:p>`+fnRef(2)+enRef(1)+`</w:p>`, []int64{1, 2}, []int64{1})
	mergeDoc(t, p, p, -1, SectionOptions{Mode: KeepSource, PageBreakBefore: false})
	_, re := saveReopen(t, p, "sections-notes-self.docx")
	checkSectionsPackage(t, re)
	if got, want := strings.Join(refTexts(re, re.DocPart.Body().Children), "|"),
		"x fn 1|x fn 2|x en 1|x fn 1|x fn 2|x en 1"; got != want {
		t.Errorf("references lead to %q, want %q", got, want)
	}
	if n := len(noteTexts(re, Footnotes)); n != 4 {
		t.Errorf("%d footnotes, want 4", n)
	}
}

// A notes part that does not parse, in the source or in the target: the
// references to it are dropped and counted, and the other kind still copies.
func TestApplySections_BrokenNotes(t *testing.T) {
	body := `<w:p>` + fnRef(1) + enRef(1) + `</w:p>`
	broken := []byte(`<?xml version="1.0"?><w:other xmlns:w="` + ns.W + `"/>`)

	src := notesDoc(t, "src", body, []int64{1}, []int64{1})
	src.pkg.SetPart(src.NotePath(Footnotes), broken)
	src.notes = [2]*notesState{}
	dst := New()
	_, fx := mergeDoc(t, dst, src, -1, SectionOptions{Mode: UseTarget, PageBreakBefore: false})
	if fx.DroppedNoteRefs != 1 {
		t.Errorf("broken source: DroppedNoteRefs = %d, want 1", fx.DroppedNoteRefs)
	}
	_, re := saveReopen(t, dst, "")
	checkSectionsPackage(t, re)
	if re.NotePath(Footnotes) != "" {
		t.Error("a footnotes part was made for nothing")
	}

	src = notesDoc(t, "src", body, []int64{1}, []int64{1})
	dst = notesDoc(t, "dst", `<w:p/>`, []int64{1}, nil)
	dst.pkg.SetPart(dst.NotePath(Footnotes), broken)
	dst.notes = [2]*notesState{}
	_, fx = mergeDoc(t, dst, src, -1, SectionOptions{Mode: UseTarget, PageBreakBefore: false})
	if fx.DroppedNoteRefs != 1 {
		t.Errorf("broken target: DroppedNoteRefs = %d, want 1", fx.DroppedNoteRefs)
	}
	data, re := saveReopen(t, dst, "")
	if got := zipPart(t, data, re.NotePath(Footnotes)); !bytes.Equal(got, broken) {
		t.Error("the target's broken footnotes part was rewritten")
	}
	if got := strings.Join(refTexts(re, re.DocPart.Body().Children), "|"); got != "src en 1" {
		t.Errorf("references lead to %q", got)
	}
}

// A note referenced from a copied header is copied, and the header's
// reference renumbered.
func TestApplySections_NoteInHeader(t *testing.T) {
	src := notesDoc(t, "src", `<w:p>`+fnRef(1)+`</w:p>`, []int64{1, 2}, nil)
	h := src.AddHeaderPart()
	h.Part.ct.Children = []wml.BlockElement{mustBlock(t, `<w:p xmlns:w="`+ns.W+`">`+fnRef(2)+`</w:p>`)}
	src.DocPart.Body().SectPr.AddHeaderRef(wml.HdrFtrDefault, h.RelID)
	_, src = saveReopen(t, src, "")

	dst := notesDoc(t, "dst", `<w:p>`+fnRef(1)+fnRef(2)+`</w:p>`, []int64{1, 2}, nil)
	mergeDoc(t, dst, src, -1, SectionOptions{Mode: KeepSource, PageBreakBefore: false})
	_, re := saveReopen(t, dst, "")
	checkSectionsPackage(t, re)
	hdr := re.HeaderByRelID(re.DocPart.Body().SectPr.HeaderRefs()[0].RelID)
	if got := strings.Join(refTexts(re, hdr.Part.ct.Children), "|"); got != "src fn 2" {
		t.Errorf("the copied header's reference leads to %q", got)
	}
}

// mustBlock parses a w:p.
func mustBlock(t *testing.T, s string) wml.BlockElement {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(s))
	for {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		if se, ok := tok.(xml.StartElement); ok {
			p := new(wml.CT_P)
			if err := p.UnmarshalXML(dec, se); err != nil {
				t.Fatal(err)
			}
			return p
		}
	}
}

// Everything ApplySections adds (notes, a notes part, settings, header and
// footer parts with their images, styles) is undone by Restore.
func TestApplySections_SnapshotRestore(t *testing.T) {
	for _, tc := range []struct{ name, dst string }{{"new", ""}, {"fixture", "poi/bug57031.docx"}} {
		t.Run(tc.name, func(t *testing.T) {
			src := openFixture(t, "poi/headerPic.docx")
			// The fixture's separator notes are 0 and 1.
			notes := src.EnsureFootnotesPart()
			*notes = append(*notes, &wml.CT_FtnEdn{ID: 2, Children: []wml.BlockElement{textPara("n")}})
			en := src.EnsureEndnotesPart()
			*en = append(*en, &wml.CT_FtnEdn{Endnote: true, ID: 2, Children: []wml.BlockElement{textPara("e")}})
			src.DocPart.Body().Children = append(src.DocPart.Body().Children, mustBlock(t, `<w:p xmlns:w="`+ns.W+`">`+fnRef(2)+enRef(2)+`</w:p>`))
			_, src = saveReopen(t, src, "")

			dst := New()
			if tc.dst != "" {
				dst = openFixture(t, tc.dst)
			}
			dst.NoteList(Footnotes) // loaded before the snapshot
			before := saveBytes(t, dst)
			snap, err := dst.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			c := NewCopier(dst, src)
			body := src.DocPart.Body()
			pl, err := c.PlanSections(body.Children, body.SectPr, SectionOptions{Mode: KeepSource, PageBreakBefore: false})
			if err != nil {
				t.Fatal(err)
			}
			var refs wml.StyleRefs
			for _, el := range pl.Content() {
				if err := refs.Scan(el); err != nil {
					t.Fatal(err)
				}
			}
			sp, err := c.PlanStyles(&refs, RenameSource)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.ApplyStyles(sp, nil); err != nil {
				t.Fatal(err)
			}
			fx := &wml.CloneFixup{StyleMap: sp.Map}
			if err := c.ApplySections(pl, fx); err != nil {
				t.Fatal(err)
			}
			if len(fx.FootnoteMap) != 1 || len(fx.EndnoteMap) != 1 || len(dst.Headers) == 0 {
				t.Fatalf("nothing copied: %v %v, %d headers", fx.FootnoteMap, fx.EndnoteMap, len(dst.Headers))
			}
			if bytes.Equal(saveBytes(t, dst), before) {
				t.Fatal("ApplySections changed nothing")
			}
			dst.Restore(snap)
			if after := saveBytes(t, dst); !bytes.Equal(after, before) {
				t.Error("restored package saves differently")
				diffParts(t, before, after)
			}
			// Restoring twice is the same.
			dst.Restore(snap)
			if after := saveBytes(t, dst); !bytes.Equal(after, before) {
				t.Error("second restore saves differently")
			}
		})
	}
}

// diffParts logs the parts that differ between two saved packages.
func diffParts(t *testing.T, a, b []byte) {
	t.Helper()
	pa, err := opc.Open(bytes.NewReader(a), int64(len(a)))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := opc.Open(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range pa.PartPaths() {
		if !bytes.Equal(pa.Part(n), pb.Part(n)) {
			t.Logf("part %s differs:\n%s\n---\n%s", n, pa.Part(n), pb.Part(n))
		}
	}
	for _, n := range pb.PartPaths() {
		if pa.Part(n) == nil {
			t.Logf("part %s added", n)
		}
	}
}

// Plans are used once, in order, by the copier that made them.
func TestSectionPlan_Order(t *testing.T) {
	dst, src := New(), New()
	c := NewCopier(dst, src)
	pl, err := c.PlanSections(nil, nil, SectionOptions{Mode: UseTarget, PageBreakBefore: false})
	if err != nil {
		t.Fatal(err)
	}
	if err := pl.Place(0, nil); err == nil {
		t.Error("Place before ApplySections succeeded")
	}
	if err := NewCopier(dst, src).ApplySections(pl, new(wml.CloneFixup)); err == nil {
		t.Error("another copier applied the plan")
	}
	if err := c.ApplySections(pl, new(wml.CloneFixup)); err != nil {
		t.Fatal(err)
	}
	if err := c.ApplySections(pl, new(wml.CloneFixup)); err == nil {
		t.Error("applied twice")
	}
	if err := pl.Place(5, []wml.BlockElement{new(wml.CT_P)}); err == nil {
		t.Error("Place outside the body succeeded")
	}
	if _, err := c.PlanSections(nil, nil, SectionOptions{Mode: 7, PageBreakBefore: false}); err == nil {
		t.Error("unknown mode accepted")
	}
}
