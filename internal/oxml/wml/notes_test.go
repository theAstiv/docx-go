package wml_test

import (
	"bytes"
	"encoding/xml"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/roundtrip"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

const notesWNS = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`

const footnotesInput = `<w:footnotes ` + notesWNS + ` xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml">` +
	`<w:footnote w:type="separator" w:id="-1"><w:p><w:r><w:separator/></w:r></w:p></w:footnote>` +
	`<w:footnote w:type="continuationSeparator" w:id="0"><w:p><w:r><w:continuationSeparator/></w:r></w:p></w:footnote>` +
	`<w:footnote w:id="1" w14:extra="x"><w:p><w:pPr><w:pStyle w:val="FootnoteText"/></w:pPr>` +
	`<w:r><w:rPr><w:rStyle w:val="FootnoteReference"/></w:rPr><w:footnoteRef/></w:r>` +
	`<w:r><w:t xml:space="preserve"> A note.</w:t></w:r></w:p>` +
	`<w:tbl><w:tblPr/><w:tblGrid><w:gridCol w:w="100"/></w:tblGrid><w:tr><w:tc><w:p/></w:tc></w:tr></w:tbl></w:footnote>` +
	`</w:footnotes>`

func TestCT_Footnotes_RoundTrip(t *testing.T) {
	roundtrip.VerifyBytes[*wml.CT_Footnotes](t, []byte(footnotesInput), ns.Qn("w:footnotes"))
	if err := roundtrip.Fidelity(new(wml.CT_Footnotes), []byte(footnotesInput)); err != nil {
		t.Fatal(err)
	}
}

func TestCT_Endnotes_RoundTrip(t *testing.T) {
	in := strings.ReplaceAll(footnotesInput, "footnote", "endnote")
	roundtrip.VerifyBytes[*wml.CT_Endnotes](t, []byte(in), ns.Qn("w:endnotes"))
	if err := roundtrip.Fidelity(new(wml.CT_Endnotes), []byte(in)); err != nil {
		t.Fatal(err)
	}
}

func decodeInto(t *testing.T, el interface {
	UnmarshalXML(*xml.Decoder, xml.StartElement) error
}, in string) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(in))
	for {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		if se, ok := tok.(xml.StartElement); ok {
			if err := el.UnmarshalXML(dec, se); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
}

func TestCT_Footnotes_Typed(t *testing.T) {
	f := new(wml.CT_Footnotes)
	decodeInto(t, f, footnotesInput)
	if len(f.Notes) != 3 || len(f.Extras) != 0 {
		t.Fatalf("notes %d, extras %d; want 3, 0", len(f.Notes), len(f.Extras))
	}
	sep, note := f.Notes[0], f.Notes[2]
	if sep.Type != wml.NoteTypeSeparator || sep.ID != -1 || sep.IsNormal() || sep.Endnote {
		t.Errorf("separator = %+v", sep)
	}
	if !note.IsNormal() || note.ID != 1 || len(note.Children) != 2 || len(note.ExtraAttrs) != 1 {
		t.Errorf("note = %+v", note)
	}
	if got := wml.BlocksText(note.Children); !strings.HasPrefix(got, " A note.\n") {
		t.Errorf("note text = %q", got)
	}
}

// A root child other than a note is kept, after the notes.
func TestCT_Footnotes_Extras(t *testing.T) {
	in := `<w:footnotes ` + notesWNS + `><w:footnote w:id="1"><w:p/></w:footnote><w:unknown w:a="1"><w:b/></w:unknown></w:footnotes>`
	if err := roundtrip.Fidelity(new(wml.CT_Footnotes), []byte(in)); err != nil {
		t.Fatal(err)
	}
}

// A note without a numeric id cannot be typed: the part is refused, and
// parts keeps it as bytes.
func TestCT_FtnEdn_BadID(t *testing.T) {
	for _, in := range []string{
		`<w:footnote ` + notesWNS + `><w:p/></w:footnote>`,
		`<w:footnote ` + notesWNS + ` w:id="x"><w:p/></w:footnote>`,
		`<w:footnote ` + notesWNS + ` w:id="01"><w:p/></w:footnote>`,
	} {
		n := new(wml.CT_FtnEdn)
		dec := xml.NewDecoder(strings.NewReader(in))
		tok, _ := dec.Token()
		if err := n.UnmarshalXML(dec, tok.(xml.StartElement)); err == nil {
			t.Errorf("%s: no error", in)
		}
	}
}

func TestCT_FtnEdnRef_RoundTrip(t *testing.T) {
	for _, in := range []string{
		`<w:footnoteReference ` + notesWNS + ` w:id="3"/>`,
		`<w:footnoteReference ` + notesWNS + ` w:customMarkFollows="1" w:id="3"/>`,
		`<w:endnoteReference ` + notesWNS + ` w:id="12"/>`,
	} {
		ref := new(wml.CT_FtnEdnRef)
		if err := roundtrip.Fidelity(ref, []byte(in)); err != nil {
			t.Errorf("%s: %v", in, err)
		}
	}
}

// Runs type references they can write back unchanged and keep the rest raw.
func TestCT_R_NoteReferences(t *testing.T) {
	in := `<w:r ` + notesWNS + `><w:footnoteReference w:id="2"/><w:endnoteReference w:id="5"/>` +
		`<w:footnoteReference w:id="+3"/><w:footnoteReference/><w:footnoteReference w:id="4"><w:x/></w:footnoteReference></w:r>`
	r := new(wml.CT_R)
	decodeInto(t, r, in)
	want := []string{"*wml.CT_FtnEdnRef", "*wml.CT_FtnEdnRef", "*wml.RawRunContent", "*wml.RawRunContent", "*wml.RawRunContent"}
	if len(r.Children) != len(want) {
		t.Fatalf("children = %d", len(r.Children))
	}
	for i, c := range r.Children {
		if got := typeName(c); got != want[i] {
			t.Errorf("child %d = %s, want %s", i, got, want[i])
		}
	}
	if ref := r.Children[1].(*wml.CT_FtnEdnRef); !ref.Endnote || ref.ID != 5 {
		t.Errorf("endnote reference = %+v", ref)
	}
	if err := roundtrip.Fidelity(new(wml.CT_R), []byte(in)); err != nil {
		t.Fatal(err)
	}
}

func typeName(v any) string {
	switch v.(type) {
	case *wml.CT_FtnEdnRef:
		return "*wml.CT_FtnEdnRef"
	case *wml.RawRunContent:
		return "*wml.RawRunContent"
	}
	return "other"
}

// Typed references count as references for scans and removal.
func TestNoteRefs_ScanMarksAndRemoval(t *testing.T) {
	in := `<w:p ` + notesWNS + `><w:r><w:t>a</w:t><w:footnoteReference w:id="2"/></w:r>` +
		`<w:r><w:endnoteReference w:id="2"/></w:r></w:p>`
	p := new(wml.CT_P)
	decodeInto(t, p, in)
	scan := new(wml.IDScan)
	wml.ScanBlocks([]wml.BlockElement{p}, scan)
	if !scan.Referenced(wml.MarkFootnoteRef, 2) || !scan.Referenced(wml.MarkEndnoteRef, 2) {
		t.Errorf("scan refs = %+v", scan.Refs)
	}
	refs := wml.Refs(wml.MarksIn(p))
	if !refs[wml.MarkFootnoteRef][2] || !refs[wml.MarkEndnoteRef][2] {
		t.Errorf("marks refs = %+v", refs)
	}
	blocks := []wml.BlockElement{p}
	wml.RemoveAnchors(&blocks, map[wml.MarkKind]map[int64]bool{wml.MarkFootnoteRef: {2: true}})
	scan = new(wml.IDScan)
	wml.ScanBlocks(blocks, scan)
	if scan.Referenced(wml.MarkFootnoteRef, 2) || !scan.Referenced(wml.MarkEndnoteRef, 2) {
		t.Errorf("after removing the footnote reference: %+v", scan.Refs)
	}
	if got := p.Text(); got != "a" {
		t.Errorf("text = %q", got)
	}
}

func TestNewSeparatorNote(t *testing.T) {
	n := wml.NewSeparatorNote(true, wml.NoteTypeContinuationSeparator, 0)
	var buf bytes.Buffer
	enc := xml.NewEncoder(&buf)
	if err := n.MarshalXML(enc, xml.StartElement{}); err != nil {
		t.Fatal(err)
	}
	if err := enc.Flush(); err != nil {
		t.Fatal(err)
	}
	s := buf.String()
	for _, want := range []string{`endnote`, `type="continuationSeparator"`, `id="0"`, `<continuationSeparator`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s in %s", want, s)
		}
	}
	if n.IsNormal() {
		t.Error("a separator is not a normal note")
	}
}

func TestCT_Settings_EnsureNotePr(t *testing.T) {
	in := `<w:settings ` + notesWNS + `><w:zoom w:percent="100"/><w:updateFields/><w:hdrShapeDefaults/><w:compat/><w:rsids/></w:settings>`
	s := new(wml.CT_Settings)
	decodeInto(t, s, in)
	s.EnsureNotePr(true, -1, 0)
	s.EnsureNotePr(false, -1, 0)
	s.EnsureNotePr(false, 7) // already there: unchanged
	var buf bytes.Buffer
	enc := xml.NewEncoder(&buf)
	if err := s.MarshalXML(enc, xml.StartElement{}); err != nil {
		t.Fatal(err)
	}
	if err := enc.Flush(); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	order := []string{"zoom", "updateFields", "hdrShapeDefaults", "footnotePr", "endnotePr", "compat", "rsids"}
	last := -1
	for _, name := range order {
		i := strings.Index(out, name)
		if i < 0 || i < last {
			t.Fatalf("%s out of order in %s", name, out)
		}
		last = i
	}
	if got := s.NotePrIDs(false); len(got) != 2 || got[0] != -1 || got[1] != 0 {
		t.Errorf("footnotePr ids = %v", got)
	}
	if got := s.NotePrIDs(true); len(got) != 2 {
		t.Errorf("endnotePr ids = %v", got)
	}
}
