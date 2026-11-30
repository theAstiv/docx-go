package dml_test

import (
	"encoding/xml"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/dml"
	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/roundtrip"
)

const anchorDecls = nsDecls + ` xmlns:wp14="` + ns.WP14 + `" xmlns:mc="` + ns.MC + `"`

// wordAnchor is a floating picture in the shape Word 2016 writes it.
const wordAnchor = `<wp:anchor distT="0" distB="0" distL="114300" distR="114300" simplePos="0" relativeHeight="251658240" behindDoc="0" locked="0" layoutInCell="1" allowOverlap="1" wp14:anchorId="384C858A" wp14:editId="6AABDDB1"` + anchorDecls + `>` +
	`<wp:simplePos x="0" y="0"/>` +
	`<wp:positionH relativeFrom="column"><wp:posOffset>1882747</wp:posOffset></wp:positionH>` +
	`<wp:positionV relativeFrom="paragraph"><wp:align>top</wp:align></wp:positionV>` +
	`<wp:extent cx="1677725" cy="1677725"/><wp:effectExtent l="0" t="0" r="0" b="0"/>` +
	`<wp:wrapSquare wrapText="bothSides"/>` +
	`<wp:docPr id="1" name="Picture 1" descr="logo"/>` +
	`<wp:cNvGraphicFramePr><a:graphicFrameLocks noChangeAspect="1"/></wp:cNvGraphicFramePr>` +
	`<a:graphic><a:graphicData uri="` + dml.PictureURI + `"><pic:pic><pic:nvPicPr><pic:cNvPr id="0" name="x.png"/><pic:cNvPicPr/></pic:nvPicPr>` +
	`<pic:blipFill><a:blip r:embed="rId5"/><a:srcRect l="1000"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>` +
	`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="1677725" cy="1677725"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic></a:graphicData></a:graphic>` +
	`<wp14:sizeRelH relativeFrom="page"><wp14:pctWidth>0</wp14:pctWidth></wp14:sizeRelH>` +
	`<wp14:sizeRelV relativeFrom="page"><wp14:pctHeight>0</wp14:pctHeight></wp14:sizeRelV>` +
	`</wp:anchor>`

func unmarshalAnchor(t *testing.T, src string) *dml.CT_Anchor {
	t.Helper()
	a := new(dml.CT_Anchor)
	if err := xml.Unmarshal([]byte(src), a); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestCT_Anchor_WordSample(t *testing.T) {
	roundtrip.VerifyBytes[*dml.CT_Anchor](t, []byte(wordAnchor), ns.Qn("wp:anchor"))
	if err := roundtrip.Fidelity(new(dml.CT_Anchor), []byte(wordAnchor)); err != nil {
		t.Fatal(err)
	}
	a := unmarshalAnchor(t, wordAnchor)
	if a.PositionH == nil || a.PositionH.RelativeFrom != "column" || a.PositionH.PosOffset == nil || *a.PositionH.PosOffset != 1882747 {
		t.Errorf("positionH = %+v", a.PositionH)
	}
	if a.PositionV == nil || a.PositionV.Align == nil || *a.PositionV.Align != "top" {
		t.Errorf("positionV = %+v", a.PositionV)
	}
	if a.WrapKind() != "wrapSquare" {
		t.Errorf("WrapKind = %q", a.WrapKind())
	}
	if h, ok := a.RelativeHeight(); !ok || h != 251658240 {
		t.Errorf("RelativeHeight = %d, %v", h, ok)
	}
	if a.BehindDoc() || !a.LayoutInCell() || !a.AllowOverlap() || a.Locked() {
		t.Errorf("flags: behind %v cell %v overlap %v locked %v", a.BehindDoc(), a.LayoutInCell(), a.AllowOverlap(), a.Locked())
	}
	if top, bottom, left, right := a.Dist(); top != 0 || bottom != 0 || left != 114300 || right != 114300 {
		t.Errorf("Dist = %d %d %d %d", top, bottom, left, right)
	}
	if a.Picture().EmbedRID() != "rId5" {
		t.Errorf("EmbedRID = %q", a.Picture().EmbedRID())
	}
	if l, _, _, _, ok := a.Picture().BlipFill.SrcRect(); !ok || l != 1000 {
		t.Errorf("SrcRect l = %d, %v", l, ok)
	}
	if len(a.Extras) != 2 || a.Extras[0].After != dml.AnchorSlotGraphic {
		t.Errorf("wp14 size extensions: %+v", a.Extras)
	}
}

// TestCT_Anchor_UnusualInputKeepsOrder covers anchors that are not in the
// shape Word writes: children out of schema order, duplicated, unknown,
// positions wrapped in mc:AlternateContent and offsets that would not read
// back unchanged. Each must be written back as it was read.
func TestCT_Anchor_UnusualInputKeepsOrder(t *testing.T) {
	for name, body := range map[string]string{
		"alternate content positions": `<wp:simplePos x="0" y="0"/>` +
			`<mc:AlternateContent><mc:Choice Requires="wp14"><wp:positionH relativeFrom="margin"><wp14:pctPosHOffset>7700</wp14:pctPosHOffset></wp:positionH></mc:Choice>` +
			`<mc:Fallback><wp:positionH relativeFrom="page"><wp:posOffset>1355725</wp:posOffset></wp:positionH></mc:Fallback></mc:AlternateContent>` +
			`<wp:positionV relativeFrom="page"><wp:posOffset>5</wp:posOffset></wp:positionV><wp:extent cx="1" cy="1"/><wp:wrapNone/><wp:docPr id="3" name="n"/>`,
		"unknown child first": `<wp:future/><wp:simplePos x="0" y="0"/><wp:extent cx="1" cy="1"/>`,
		"out of order":        `<wp:extent cx="1" cy="1"/><wp:simplePos x="0" y="0"/><wp:docPr id="1" name="a"/><wp:wrapSquare wrapText="left"/>`,
		"duplicate":           `<wp:simplePos x="0" y="0"/><wp:simplePos x="5" y="5"/><wp:docPr id="1" name="a"/><wp:docPr id="2" name="b"/>`,
		"odd offsets":         `<wp:positionH relativeFrom="page"><wp:posOffset>+5</wp:posOffset></wp:positionH><wp:positionV relativeFrom="page"><wp:posOffset> 7 </wp:posOffset></wp:positionV>`,
		"offset with extras":  `<wp:positionH relativeFrom="page"><wp:posOffset>5</wp:posOffset><wp:future/></wp:positionH>`,
		"extra before choice": `<wp:positionH relativeFrom="page" x="1"><wp:future/><wp:align>left</wp:align></wp:positionH>`,
		"tight wrap polygon": `<wp:wrapTight wrapText="bothSides"><wp:wrapPolygon edited="1"><wp:start x="0" y="0"/><wp:lineTo x="0" y="21600"/>` +
			`<wp:lineTo x="21600" y="0"/></wp:wrapPolygon></wp:wrapTight>`,
		"empty": ``,
	} {
		t.Run(name, func(t *testing.T) {
			src := `<wp:anchor behindDoc="true" foo="bar"` + anchorDecls + `>` + body + `</wp:anchor>`
			if err := roundtrip.Fidelity(new(dml.CT_Anchor), []byte(src)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCT_Anchor_OddOffsetStaysRaw(t *testing.T) {
	a := unmarshalAnchor(t, `<wp:anchor`+anchorDecls+`><wp:positionH relativeFrom="page"><wp:posOffset>+5</wp:posOffset></wp:positionH></wp:anchor>`)
	if a.PositionH.PosOffset != nil || len(a.PositionH.Extras) != 1 {
		t.Errorf("an offset that does not read back unchanged must stay raw: %+v", a.PositionH)
	}
	a.PositionH.SetOffset(9)
	if *a.PositionH.PosOffset != 9 || len(a.PositionH.Extras) != 0 {
		t.Errorf("SetOffset must replace the raw offset: %+v", a.PositionH)
	}
	a.PositionH.SetAlign("center")
	out, err := xml.Marshal(a)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), ">center</align>") || strings.Contains(string(out), "posOffset") {
		t.Errorf("SetAlign output: %s", out)
	}
}

func TestCT_Anchor_AttrSetters(t *testing.T) {
	a := unmarshalAnchor(t, wordAnchor)
	a.SetBehindDoc(true)
	a.SetLayoutInCell(false)
	a.SetAllowOverlap(false)
	a.SetLocked(true)
	a.SetRelativeHeight(7)
	a.SetDist(1, 2, 3, 4)
	if !a.BehindDoc() || a.LayoutInCell() || a.AllowOverlap() || !a.Locked() {
		t.Error("flag setters did not take")
	}
	if h, _ := a.RelativeHeight(); h != 7 {
		t.Errorf("RelativeHeight = %d", h)
	}
	if top, bottom, left, right := a.Dist(); top != 1 || bottom != 2 || left != 3 || right != 4 {
		t.Errorf("Dist = %d %d %d %d", top, bottom, left, right)
	}
	// Setters update in place: the attribute order is unchanged.
	if a.Attrs[0].Name.Local != "distT" || a.Attrs[6].Name.Local != "behindDoc" || a.Attrs[6].Value != "1" {
		t.Errorf("attributes reordered: %v", a.Attrs)
	}
	a.SetExtentEMU(10, 20)
	if cx, cy, ok := a.Picture().SpPr.ExtentEMU(); !ok || cx != 10 || cy != 20 {
		t.Errorf("transform not kept in step: %d %d %v", cx, cy, ok)
	}
}

func TestCT_Anchor_ZeroValueAndHelpers(t *testing.T) {
	var a dml.CT_Anchor
	if a.WrapKind() != "" || a.Picture() != nil || a.BehindDoc() {
		t.Error("zero anchor should report nothing")
	}
	if _, ok := a.RelativeHeight(); ok {
		t.Error("absent relativeHeight reported")
	}
	for _, el := range []interface {
		MarshalXML(*xml.Encoder, xml.StartElement) error
	}{new(dml.CT_Anchor), new(dml.CT_PosH), new(dml.CT_PosV), new(dml.CT_Point2D)} {
		if _, err := xml.Marshal(el); err != nil {
			t.Errorf("%T: %v", el, err)
		}
	}
	roundtrip.Verify[*dml.CT_Point2D](t, &dml.CT_Point2D{X: 3, Y: -4}, ns.Qn("wp:simplePos"))
	off := int64(-12)
	roundtrip.Verify[*dml.CT_PosH](t, &dml.CT_PosH{Position: dml.Position{RelativeFrom: "page", PosOffset: &off}}, ns.Qn("wp:positionH"))
	align := "bottom"
	roundtrip.Verify[*dml.CT_PosV](t, &dml.CT_PosV{Position: dml.Position{RelativeFrom: "margin", Align: &align}}, ns.Qn("wp:positionV"))
}

func TestCT_BlipFill_SrcRect(t *testing.T) {
	var f dml.CT_BlipFillProperties
	if err := xml.Unmarshal([]byte(`<pic:blipFill`+nsDecls+`><a:blip r:embed="rId1"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>`), &f); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, ok := f.SrcRect(); ok {
		t.Fatal("no srcRect expected")
	}
	f.SetSrcRect(10000, 0, 0, 25000)
	if f.Rest[0].QName != ns.Qn("a:srcRect") || f.Rest[1].QName != ns.Qn("a:stretch") {
		t.Fatalf("srcRect must precede the fill mode: %v, %v", f.Rest[0].QName, f.Rest[1].QName)
	}
	if l, tp, r, b, ok := f.SrcRect(); !ok || l != 10000 || tp != 0 || r != 0 || b != 25000 {
		t.Errorf("SrcRect = %d %d %d %d %v", l, tp, r, b, ok)
	}
	f.SetSrcRect(1, 2, 3, 4)
	if len(f.Rest) != 2 {
		t.Errorf("SetSrcRect added a second srcRect: %d", len(f.Rest))
	}
	f.SetSrcRect(0, 0, 0, 0)
	if _, _, _, _, ok := f.SrcRect(); ok || len(f.Rest) != 1 {
		t.Error("all zeros should remove the srcRect")
	}
}
