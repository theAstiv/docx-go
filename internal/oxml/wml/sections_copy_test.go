package wml_test

import (
	"bytes"
	"encoding/xml"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// FootnoteMap and EndnoteMap renumber typed references and raw ones (inside
// a tracked insertion) alike; a reference the map lacks is removed and
// counted; a nil map leaves its kind alone.
func TestCloneFixup_NoteMaps(t *testing.T) {
	blocks := remapBody(t, `<w:p><w:r><w:footnoteReference w:id="1"/></w:r>`+
		`<w:ins w:id="9" w:author="a" w:date="2020-01-01T00:00:00Z"><w:r><w:footnoteReference w:id="2"/></w:r></w:ins>`+
		`<w:r><w:footnoteReference w:id="3"/><w:endnoteReference w:id="1"/></w:r></w:p>`)
	fx := &wml.CloneFixup{FootnoteMap: map[int64]int64{1: 10, 2: 20}}
	cp, err := wml.CloneWith(blocks[0], fx)
	if err != nil {
		t.Fatal(err)
	}
	out := string(marshalOne(t, cp))
	for _, want := range []string{`id="10"`, `id="20"`, `endnoteReference`} {
		if !strings.Contains(out, want) {
			t.Errorf("copy lacks %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, `id="3"`) || strings.Count(out, "<footnoteReference") != 2 {
		t.Errorf("the reference to footnote 3 was kept:\n%s", out)
	}
	if fx.DroppedNoteRefs != 1 || fx.NoteRefs != 3 {
		t.Errorf("DroppedNoteRefs %d, NoteRefs %d; want 1, 3", fx.DroppedNoteRefs, fx.NoteRefs)
	}
	// An empty (non-nil) map drops every reference of its kind.
	fx = &wml.CloneFixup{EndnoteMap: map[int64]int64{}}
	cp, err = wml.CloneWith(blocks[0], fx)
	if err != nil {
		t.Fatal(err)
	}
	if out := string(marshalOne(t, cp)); strings.Contains(out, "endnoteReference") || strings.Count(out, "<footnoteReference") != 3 {
		t.Errorf("empty endnote map:\n%s", out)
	}
}

// DropSectPr removes a paragraph's section break, header references and
// all.
func TestCloneFixup_DropSectPr(t *testing.T) {
	blocks := remapBody(t, `<w:p><w:pPr><w:jc w:val="center"/><w:sectPr><w:headerReference w:type="default" r:id="rId1"/>`+
		`<w:pgSz w:w="1" w:h="1"/></w:sectPr></w:pPr><w:r><w:t>x</w:t></w:r></w:p>`)
	fx := &wml.CloneFixup{DropSectPr: true, RelMap: func(string) (string, bool, error) {
		t.Error("RelMap called for a dropped section break")
		return "", false, nil
	}}
	cp, err := wml.CloneWith(blocks[0], fx)
	if err != nil {
		t.Fatal(err)
	}
	p := cp.(*wml.CT_P)
	if p.PPr == nil || p.PPr.SectPr != nil || p.PPr.Alignment() != "center" {
		t.Errorf("copy: %s", marshalOne(t, cp))
	}
}

func sectPr(t *testing.T, inner string) *wml.CT_SectPr {
	t.Helper()
	s := new(wml.CT_SectPr)
	if err := xml.Unmarshal([]byte(`<w:sectPr `+remapNS+`>`+inner+`</w:sectPr>`), s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSectPr_SetHdrFtrRef(t *testing.T) {
	s := sectPr(t, `<w:headerReference r:id="rId1"/><w:headerReference w:type="first" r:id="rId2"/>`+
		`<w:footerReference w:type="default" r:id="rId3"/><w:pgSz w:w="1" w:h="1"/>`)
	s.SetHdrFtrRef(false, wml.HdrFtrDefault, "rId9") // replaces the one without w:type
	s.SetHdrFtrRef(true, wml.HdrFtrEven, "rId8")
	var got []string
	for _, r := range s.HeaderRefs() {
		got = append(got, "h:"+string(r.Type)+"="+r.RelID)
	}
	for _, r := range s.FooterRefs() {
		got = append(got, "f:"+string(r.Type)+"="+r.RelID)
	}
	if strings.Join(got, " ") != "h:first=rId2 h:default=rId9 f:default=rId3 f:even=rId8" {
		t.Errorf("references %v", got)
	}
	s.RemoveHdrFtrRefs(false, wml.HdrFtrFirst)
	if len(s.HeaderRefs()) != 1 {
		t.Errorf("first header reference not removed: %v", s.HeaderRefs())
	}
	// The references stay ahead of pgSz.
	out := marshalOne(t, s)
	if bytes.Index(out, []byte("footerReference")) > bytes.Index(out, []byte("pgSz")) {
		t.Errorf("references after pgSz:\n%s", out)
	}
}

func TestSectPr_RestartRevisionStartType(t *testing.T) {
	s := sectPr(t, `<w:type w:val="continuous"/><w:pgNumType w:fmt="lowerRoman" w:start="3"/>`+
		`<w:sectPrChange w:id="5" w:author="a"><w:sectPr/></w:sectPrChange>`)
	if got := s.StartType(); got != "continuous" {
		t.Errorf("StartType = %q", got)
	}
	s.RemovePageNumberRestart()
	s.RemoveRevision()
	out := string(marshalOne(t, s))
	if strings.Contains(out, "start=") || !strings.Contains(out, "lowerRoman") || strings.Contains(out, "sectPrChange") {
		t.Errorf("after removing the restart and the revision:\n%s", out)
	}
	if got := sectPr(t, ``).StartType(); got != "nextPage" {
		t.Errorf("default StartType = %q", got)
	}
}

func TestHdrFtrRefIDs(t *testing.T) {
	blocks := remapBody(t, `<w:p><w:pPr><w:sectPr><w:headerReference w:type="default" r:id="rId1"/>`+
		`<w:footerReference w:type="default" r:id="rId2"/></w:sectPr></w:pPr></w:p>`+
		`<w:sdt><w:sdtContent><w:p><w:pPr><w:sectPr><w:headerReference w:type="first" r:id="rId3"/>`+
		`<w:headerReference w:type="even" r:id="rId1"/></w:sectPr></w:pPr></w:p></w:sdtContent></w:sdt>`)
	h, f, err := wml.HdrFtrRefIDs(blocks)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(h, ",") != "rId1,rId3" || strings.Join(f, ",") != "rId2" {
		t.Errorf("headers %v, footers %v", h, f)
	}
}
