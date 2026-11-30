package wml_test

import (
	"encoding/xml"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/roundtrip"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

func newSpec() wml.InlinePictureSpec {
	return wml.InlinePictureSpec{
		RID: "rId5", FileName: "image1.png", CX: 952500, CY: 476250,
		DocPrID: 3, AltText: "diagram", Title: "",
	}
}

func TestNewInlinePicture_RoundTripAndAccessors(t *testing.T) {
	d := wml.NewInlinePicture(newSpec())
	roundtrip.Verify[*wml.CT_Drawing](t, d, ns.Qn("w:drawing"))

	if !d.IsInline() {
		t.Fatal("IsInline = false")
	}
	if cx, cy, ok := d.ExtentEMU(); !ok || cx != 952500 || cy != 476250 {
		t.Errorf("ExtentEMU = %d, %d, %v", cx, cy, ok)
	}
	if id, ok := d.DocPrID(); !ok || id != 3 {
		t.Errorf("DocPrID = %d, %v", id, ok)
	}
	if d.EmbedRID() != "rId5" || d.AltText() != "diagram" || d.Title() != "" {
		t.Errorf("rid/alt/title = %q/%q/%q", d.EmbedRID(), d.AltText(), d.Title())
	}
	d.SetTitle("T")
	d.SetAltText("")
	if d.Title() != "T" || d.AltText() != "" {
		t.Errorf("after set: title %q alt %q", d.Title(), d.AltText())
	}
	d.SetTitle("")
	if d.Title() != "" {
		t.Error("SetTitle(\"\") should remove the title")
	}
}

// TestNewInlinePicture_SchemaRequiredAttributes pins the attributes that the
// schema requires and that a hand-built tree can silently omit. A missing
// a:prstGeom/@prst was a real defect: Word may repair such a file.
func TestNewInlinePicture_SchemaRequiredAttributes(t *testing.T) {
	out, err := xml.Marshal(wml.NewInlinePicture(newSpec()))
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, want := range []string{
		`prst="rect"`,                // a:prstGeom
		`cx="952500"`, `cy="476250"`, // wp:extent and a:ext
		`name="Picture 3"`, // wp:docPr
		`id="3"`,           // wp:docPr
		`noChangeAspect="1"`,
		`uri="http://schemas.openxmlformats.org/drawingml/2006/picture"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	// The geometry element must carry prst on the element itself.
	i := strings.Index(got, "<prstGeom")
	if i < 0 || !strings.Contains(got[i:strings.Index(got[i:], ">")+i], `prst="rect"`) {
		t.Errorf("a:prstGeom lacks prst: %s", got)
	}
}

func TestCT_Drawing_AnchorTypedAndDocPrIDFound(t *testing.T) {
	src := `<w:drawing xmlns:w="` + ns.W + `" xmlns:wp="` + ns.WP + `">` +
		`<wp:anchor distT="0" simplePos="0"><wp:simplePos x="0" y="0"/>` +
		`<wp:docPr id="12" name="Floating"/></wp:anchor></w:drawing>`
	roundtrip.VerifyBytes[*wml.CT_Drawing](t, []byte(src), ns.Qn("w:drawing"))
	if err := roundtrip.Fidelity(new(wml.CT_Drawing), []byte(src)); err != nil {
		t.Fatal(err)
	}

	var d wml.CT_Drawing
	if err := xml.Unmarshal([]byte(src), &d); err != nil {
		t.Fatal(err)
	}
	if d.IsInline() || !d.IsAnchor() {
		t.Error("anchor must be typed as an anchor, not inline")
	}
	if id, ok := d.DocPrID(); !ok || id != 12 {
		t.Errorf("DocPrID from anchor = %d, %v", id, ok)
	}
	if _, _, ok := d.ExtentEMU(); ok {
		t.Error("ExtentEMU should be unavailable for an anchor without wp:extent")
	}
	d.SetAltText("x")
	if d.AltText() != "x" {
		t.Errorf("alt text on an anchor = %q", d.AltText())
	}
}

func TestCT_Drawing_SecondFrameStaysRaw(t *testing.T) {
	src := `<w:drawing xmlns:w="` + ns.W + `" xmlns:wp="` + ns.WP + `">` +
		`<wp:anchor><wp:docPr id="1" name="a"/></wp:anchor>` +
		`<wp:inline><wp:docPr id="2" name="b"/></wp:inline></w:drawing>`
	if err := roundtrip.Fidelity(new(wml.CT_Drawing), []byte(src)); err != nil {
		t.Fatal(err)
	}
	var d wml.CT_Drawing
	if err := xml.Unmarshal([]byte(src), &d); err != nil {
		t.Fatal(err)
	}
	if !d.IsAnchor() || d.IsInline() || len(d.Rest) != 1 {
		t.Errorf("anchor %v inline %v rest %d", d.IsAnchor(), d.IsInline(), len(d.Rest))
	}
}

func TestCT_R_DocPrIDs_IncludesRawAlternateContent(t *testing.T) {
	src := `<w:r xmlns:w="` + ns.W + `" xmlns:wp="` + ns.WP + `" xmlns:mc="` + ns.MC + `">` +
		`<mc:AlternateContent><mc:Choice Requires="wps"><w:drawing><wp:inline>` +
		`<wp:docPr id="40" name="Shape"/></wp:inline></w:drawing></mc:Choice></mc:AlternateContent></w:r>`
	var r wml.CT_R
	if err := xml.Unmarshal([]byte(src), &r); err != nil {
		t.Fatal(err)
	}
	ids := r.DocPrIDs()
	if len(ids) != 1 || ids[0] != 40 {
		t.Errorf("DocPrIDs = %v, want [40] (found inside mc:AlternateContent)", ids)
	}
}

func TestCT_R_WithDrawing_RoundTripThroughRun(t *testing.T) {
	r := new(wml.CT_R)
	r.Children = append(r.Children, wml.NewInlinePicture(newSpec()))
	roundtrip.Verify[*wml.CT_R](t, r, ns.Qn("w:r"))
	out, err := xml.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "drawing") || !strings.Contains(string(out), "inline") {
		t.Errorf("drawing missing from run: %s", out)
	}
	if r.Text() != "" {
		t.Errorf("a drawing contributes no text, got %q", r.Text())
	}
}

func TestNewAnchoredPicture_RoundTripAndAccessors(t *testing.T) {
	spec := newSpec()
	spec.SVGRID = "rId6"
	as := wml.AnchorSpec{
		H:    wml.AnchorPosition{RelativeFrom: "page", Align: "center", Offset: 0},
		V:    wml.AnchorPosition{RelativeFrom: "paragraph", Align: "", Offset: -5},
		Wrap: wml.WrapKindTight, BehindDoc: true,
		DistT: 1, DistB: 2, DistL: 3, DistR: 4,
		LayoutInCell: true, AllowOverlap: false, RelativeHeight: 9,
	}
	d := wml.NewAnchoredPicture(spec, as)
	roundtrip.Verify[*wml.CT_Drawing](t, d, ns.Qn("w:drawing"))
	if !d.IsAnchor() || d.IsInline() {
		t.Fatal("not an anchor")
	}
	a := d.Anchor
	if *a.PositionH.Align != "center" || *a.PositionV.PosOffset != -5 || a.WrapKind() != "wrapTight" {
		t.Errorf("position/wrap: %+v %+v %q", a.PositionH, a.PositionV, a.WrapKind())
	}
	if h, _ := a.RelativeHeight(); h != 9 || !a.BehindDoc() || !a.LayoutInCell() || a.AllowOverlap() {
		t.Errorf("attributes: %v", a.Attrs)
	}
	if d.EmbedRID() != "rId5" || d.SVGEmbedRID() != "rId6" || d.AltText() != "diagram" {
		t.Errorf("EmbedRID %q SVG %q alt %q", d.EmbedRID(), d.SVGEmbedRID(), d.AltText())
	}
	if cx, cy, ok := d.ExtentEMU(); !ok || cx != 952500 || cy != 476250 {
		t.Errorf("ExtentEMU = %d %d %v", cx, cy, ok)
	}
	d.SetCrop(1, 2, 3, 4)
	if l, tp, r, b := d.Crop(); l != 1 || tp != 2 || r != 3 || b != 4 {
		t.Errorf("Crop = %d %d %d %d", l, tp, r, b)
	}
	if wml.NewInlinePicture(newSpec()).SVGEmbedRID() != "" {
		t.Error("a picture without an SVG reports one")
	}
}

// The id scan reads relativeHeight from typed anchors and from anchors kept
// raw (inside a content control), and looks into a typed anchor's text box.
func TestIDScan_AnchorsAndRelativeHeight(t *testing.T) {
	anchor := func(h, docPr string, inner string) string {
		return `<w:r><w:drawing><wp:anchor relativeHeight="` + h + `"><wp:simplePos x="0" y="0"/>` +
			`<wp:docPr id="` + docPr + `" name="d"/><a:graphic><a:graphicData uri="x">` + inner +
			`</a:graphicData></a:graphic></wp:anchor></w:drawing></w:r>`
	}
	txbx := `<wps:wsp xmlns:wps="` + ns.WPS + `"><wps:txbx><w:txbxContent><w:p><w:bookmarkStart w:id="4" w:name="inBox"/>` +
		anchor("300", "12", "") + `</w:p></w:txbxContent></wps:txbx></wps:wsp>`
	src := `<w:body xmlns:w="` + ns.W + `" xmlns:wp="` + ns.WP + `" xmlns:a="` + ns.A + `">` +
		`<w:p>` + anchor("100", "10", txbx) + `</w:p>` +
		`<w:sdt><w:sdtContent><w:p>` + anchor("200", "11", "") + `</w:p></w:sdtContent></w:sdt></w:body>`
	var b wml.CT_Body
	if err := xml.Unmarshal([]byte(src), &b); err != nil {
		t.Fatal(err)
	}
	s := new(wml.IDScan)
	wml.ScanBlocks(b.Children, s)
	if len(s.RelativeHeights) != 3 || len(s.DocPr) != 3 || len(s.Bookmarks) != 1 {
		t.Fatalf("heights %v docPr %v bookmarks %v", s.RelativeHeights, s.DocPr, s.Bookmarks)
	}
	if got := s.NextRelativeHeight(); got != wml.FirstRelativeHeight {
		t.Errorf("NextRelativeHeight = %d, want the first Word height above small ones", got)
	}
	s.RelativeHeights = append(s.RelativeHeights, wml.FirstRelativeHeight+7)
	if got := s.NextRelativeHeight(); got != wml.FirstRelativeHeight+8 {
		t.Errorf("NextRelativeHeight = %d", got)
	}
	s.RelativeHeights = append(s.RelativeHeights, wml.MaxRelativeHeight, 1<<40)
	if got := s.NextRelativeHeight(); got != wml.MaxRelativeHeight {
		t.Errorf("NextRelativeHeight at the top = %d", got)
	}
}
