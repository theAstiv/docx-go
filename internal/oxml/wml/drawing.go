package wml

import (
	"encoding/xml"
	"fmt"
	"strconv"

	"github.com/theAstiv/docx-go/internal/oxml/dml"
	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/raw"
	"github.com/theAstiv/docx-go/internal/oxml/registry"
)

// CT_Drawing is the w:drawing run child: a DrawingML object.
//
// Inline drawings (wp:inline) and floating ones (wp:anchor) are typed, so
// callers can read and edit the size, alt text, image reference and, for an
// anchor, its position and wrapping. The drawing holds one of the two; a
// second one, or anything else, is preserved raw in Rest.
type CT_Drawing struct {
	Inline *dml.CT_Inline
	Anchor *dml.CT_Anchor
	Rest   []*raw.RawElement
}

func (*CT_Drawing) isRunContent() {}

// MarshalXML emits <w:drawing>.
func (d *CT_Drawing) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	start.Name = ns.Qn("w:drawing")
	if err := e.EncodeToken(start); err != nil {
		return fmt.Errorf("wml: CT_Drawing start: %w", err)
	}
	if d.Inline != nil {
		if err := d.Inline.MarshalXML(e, xml.StartElement{}); err != nil {
			return fmt.Errorf("wml: CT_Drawing inline: %w", err)
		}
	}
	if d.Anchor != nil {
		if err := d.Anchor.MarshalXML(e, xml.StartElement{}); err != nil {
			return fmt.Errorf("wml: CT_Drawing anchor: %w", err)
		}
	}
	if err := rawMarshalChildren(e, d.Rest); err != nil {
		return err
	}
	return e.EncodeToken(xml.EndElement{Name: start.Name})
}

// UnmarshalXML reads a w:drawing element. Only its first child is typed,
// so the children are written back in the order they were read.
func (d *CT_Drawing) UnmarshalXML(dec *xml.Decoder, _ xml.StartElement) error {
	d.Inline, d.Anchor, d.Rest = nil, nil, nil
	for {
		tok, err := dec.Token()
		if err != nil {
			return fmt.Errorf("wml: CT_Drawing: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			first := d.Inline == nil && d.Anchor == nil && len(d.Rest) == 0
			if t.Name == ns.Qn("wp:inline") && first {
				d.Inline = new(dml.CT_Inline)
				if err := d.Inline.UnmarshalXML(dec, t); err != nil {
					return fmt.Errorf("wml: CT_Drawing: %w", err)
				}
				continue
			}
			if t.Name == ns.Qn("wp:anchor") && first {
				d.Anchor = new(dml.CT_Anchor)
				if err := d.Anchor.UnmarshalXML(dec, t); err != nil {
					return fmt.Errorf("wml: CT_Drawing: %w", err)
				}
				continue
			}
			re := new(raw.RawElement)
			if err := re.UnmarshalXML(dec, t); err != nil {
				return fmt.Errorf("wml: CT_Drawing: %w", err)
			}
			d.Rest = append(d.Rest, re)
		case xml.EndElement:
			return nil
		}
	}
}

// IsInline reports whether the drawing is a modelled inline picture frame.
func (d *CT_Drawing) IsInline() bool { return d.Inline != nil }

// IsAnchor reports whether the drawing is a modelled floating frame
// (wp:anchor).
func (d *CT_Drawing) IsAnchor() bool { return d.Anchor != nil }

// Graphic returns the a:graphic of the modelled inline or anchored frame,
// or nil. Text boxes, shapes and charts live in its graphic data's Rest.
func (d *CT_Drawing) Graphic() *dml.CT_GraphicalObject {
	switch {
	case d.Inline != nil:
		return d.Inline.Graphic
	case d.Anchor != nil:
		return d.Anchor.Graphic
	}
	return nil
}

// Picture returns the pic:pic of the modelled frame, or nil.
func (d *CT_Drawing) Picture() *dml.CT_Picture { return d.Graphic().Picture() }

// docPr returns the wp:docPr of the modelled frame, or nil.
func (d *CT_Drawing) docPr() *dml.CT_NonVisualDrawingProps {
	switch {
	case d.Inline != nil:
		return d.Inline.DocPr
	case d.Anchor != nil:
		return d.Anchor.DocPr
	}
	return nil
}

// extent returns the wp:extent of the modelled frame, or nil.
func (d *CT_Drawing) extent() *dml.CT_PositiveSize2D {
	switch {
	case d.Inline != nil:
		return d.Inline.Extent
	case d.Anchor != nil:
		return d.Anchor.Extent
	}
	return nil
}

// ExtentEMU returns the displayed size in EMU; ok is false for drawings that
// are not modelled inline or anchored frames.
func (d *CT_Drawing) ExtentEMU() (cx, cy int64, ok bool) {
	ext := d.extent()
	if ext == nil {
		return 0, 0, false
	}
	return ext.Cx, ext.Cy, true
}

// SetExtentEMU sets the displayed size of an inline or anchored drawing,
// keeping the picture's own transform in step. It does nothing for other
// drawings.
func (d *CT_Drawing) SetExtentEMU(cx, cy int64) {
	switch {
	case d.Inline != nil:
		d.Inline.SetExtentEMU(cx, cy)
	case d.Anchor != nil:
		d.Anchor.SetExtentEMU(cx, cy)
	}
}

// DocPrID returns the wp:docPr id of the drawing, looking inside a raw
// wp:anchor when the drawing is not modelled.
func (d *CT_Drawing) DocPrID() (int64, bool) {
	if p := d.docPr(); p != nil {
		return p.ID, true
	}
	for _, anchor := range d.Rest {
		for _, k := range rawKids(anchor) {
			if k.QName == ns.Qn("wp:docPr") {
				if n := parseInt64Ptr(attrLocal(k.Attrs, "id")); n != nil {
					return *n, true
				}
			}
		}
	}
	return 0, false
}

// attrLocal returns the value of the unqualified attribute named local.
func attrLocal(attrs []xml.Attr, local string) string {
	for _, a := range attrs {
		if a.Name.Space == "" && a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// DocPrIDs returns the wp:docPr ids of every drawing in the run, including
// ones inside raw content such as mc:AlternateContent, so id allocation never
// collides with a drawing this package does not model.
func (r *CT_R) DocPrIDs() []int64 {
	s := new(IDScan)
	scanRun(r, s)
	return s.DocPr
}

// Name returns the wp:docPr name of a modelled drawing, or "".
func (d *CT_Drawing) Name() string {
	p := d.docPr()
	if p == nil {
		return ""
	}
	return p.Name
}

// AltText returns the wp:docPr description of a modelled drawing, or "".
func (d *CT_Drawing) AltText() string {
	p := d.docPr()
	if p == nil || p.Descr == nil {
		return ""
	}
	return *p.Descr
}

// SetAltText sets wp:docPr/@descr. An empty string is written as descr=""
// (marking the image decorative), not removed.
func (d *CT_Drawing) SetAltText(s string) {
	if p := d.docPr(); p != nil {
		p.Descr = &s
	}
}

// Title returns the wp:docPr title of a modelled drawing, or "".
func (d *CT_Drawing) Title() string {
	p := d.docPr()
	if p == nil || p.Title == nil {
		return ""
	}
	return *p.Title
}

// SetTitle sets wp:docPr/@title. An empty string removes the attribute.
func (d *CT_Drawing) SetTitle(s string) {
	p := d.docPr()
	if p == nil {
		return
	}
	if s == "" {
		p.Title = nil
		return
	}
	p.Title = &s
}

// EmbedRID returns the relationship ID of the embedded image, or "".
func (d *CT_Drawing) EmbedRID() string {
	return d.Picture().EmbedRID()
}

// SVGEmbedRID returns the relationship ID of the picture's SVG image (the
// asvg:svgBlip extension of its a:blip), or "" when it has none.
func (d *CT_Drawing) SVGEmbedRID() string {
	pic := d.Picture()
	if pic == nil || pic.BlipFill == nil || pic.BlipFill.Blip == nil {
		return ""
	}
	for _, lst := range pic.BlipFill.Blip.Children {
		if lst.QName != ns.Qn("a:extLst") {
			continue
		}
		for _, ext := range rawKids(lst) {
			if ext.QName != ns.Qn("a:ext") || attrLocal(ext.Attrs, "uri") != SVGBlipExtURI {
				continue
			}
			for _, k := range rawKids(ext) {
				if k.QName == ns.Qn("asvg:svgBlip") {
					for _, a := range k.Attrs {
						if a.Name == ns.Qn("r:embed") {
							return a.Value
						}
					}
				}
			}
		}
	}
	return ""
}

// Crop returns the picture's crop: the share cut from the left, top, right
// and bottom edges, in thousandths of a percent. It is all zeros for an
// uncropped picture or a drawing that is not a modelled picture.
func (d *CT_Drawing) Crop() (l, t, r, b int64) {
	pic := d.Picture()
	if pic == nil || pic.BlipFill == nil {
		return 0, 0, 0, 0
	}
	l, t, r, b, _ = pic.BlipFill.SrcRect()
	return l, t, r, b
}

// SetCrop sets the picture's crop (see Crop); all zeros removes it. It does
// nothing for a drawing that is not a modelled picture.
func (d *CT_Drawing) SetCrop(l, t, r, b int64) {
	pic := d.Picture()
	if pic == nil || pic.BlipFill == nil {
		return
	}
	pic.BlipFill.SetSrcRect(l, t, r, b)
}

// InlinePictureSpec describes a new inline picture for NewInlinePicture.
type InlinePictureSpec struct {
	// RID is the image relationship ID the picture embeds.
	RID string
	// FileName names the picture (pic:cNvPr/@name), usually the media file name.
	FileName string
	// CX and CY are the displayed size in EMU.
	CX, CY int64
	// DocPrID is the document-unique drawing id.
	DocPrID int64
	// AltText is written as wp:docPr/@descr (empty marks the image decorative).
	AltText string
	// Title is written as wp:docPr/@title when non-empty.
	Title string
	// SVGRID, when set, is the relationship ID of an SVG image that Office
	// 2016 and later show in place of the RID image (its PNG fallback),
	// written as an asvg:svgBlip extension of the a:blip.
	SVGRID string
}

// SVGBlipExtURI is the a:ext/@uri of the asvg:svgBlip extension.
const SVGBlipExtURI = "{96DAC541-7B7A-43D3-8B79-37D633B846F1}"

// AnchorPosition is one axis of a new anchor's position: the base it is
// measured from (wp:positionH/V/@relativeFrom) and an alignment, or an
// offset in EMU when Align is empty.
type AnchorPosition struct {
	RelativeFrom string
	Align        string
	Offset       int64
}

// Wrap kinds for AnchorSpec.Wrap: the local name of the wrap element.
const (
	WrapKindNone         = "wrapNone"
	WrapKindSquare       = "wrapSquare"
	WrapKindTight        = "wrapTight"
	WrapKindTopAndBottom = "wrapTopAndBottom"
)

// AnchorSpec describes the floating frame of a new anchored picture.
type AnchorSpec struct {
	H, V AnchorPosition
	// Wrap is one of the WrapKind constants.
	Wrap string
	// BehindDoc puts the picture behind the text.
	BehindDoc bool
	// DistT, DistB, DistL and DistR are the space between the picture and
	// the wrapped text, in EMU.
	DistT, DistB, DistL, DistR int64
	// LayoutInCell lays a picture anchored in a table cell out inside it.
	LayoutInCell bool
	// AllowOverlap lets the picture overlap other floating objects.
	AllowOverlap bool
	// RelativeHeight is the z-order among floating objects (higher is in
	// front); it should be above every other in the document.
	RelativeHeight int64
}

// dmlEl builds a raw DrawingML element: element name from a prefixed name,
// unqualified attributes from alternating key, value arguments.
func dmlEl(name string, kv ...string) *raw.RawElement {
	re := new(raw.RawElement)
	re.QName = ns.Qn(name)
	for i := 0; i+1 < len(kv); i += 2 {
		re.Attrs = append(re.Attrs, xml.Attr{Name: xml.Name{Local: kv[i]}, Value: kv[i+1]})
	}
	return re
}

func dmlParent(name string, kids ...*raw.RawElement) *raw.RawElement {
	re := dmlEl(name)
	for _, k := range kids {
		re.Children = append(re.Children, k)
	}
	return re
}

// NewInlinePicture builds a w:drawing holding a picture in the form Word
// writes for an inserted inline image.
func NewInlinePicture(spec InlinePictureSpec) *CT_Drawing {
	graphic, docPr := newPictureGraphic(spec)

	in := new(dml.CT_Inline)
	in.Attrs = []xml.Attr{
		{Name: xml.Name{Local: "distT"}, Value: "0"},
		{Name: xml.Name{Local: "distB"}, Value: "0"},
		{Name: xml.Name{Local: "distL"}, Value: "0"},
		{Name: xml.Name{Local: "distR"}, Value: "0"},
	}
	in.Extent = new(dml.CT_PositiveSize2D)
	in.Extent.Cx, in.Extent.Cy = spec.CX, spec.CY
	in.EffectExtent = dmlEl("wp:effectExtent", "l", "0", "t", "0", "r", "0", "b", "0")
	in.DocPr = docPr
	in.CNvGraphicFramePr = dmlParent("wp:cNvGraphicFramePr",
		dmlEl("a:graphicFrameLocks", "noChangeAspect", "1"))
	in.Graphic = graphic

	d := new(CT_Drawing)
	d.Inline = in
	return d
}

// NewAnchoredPicture builds a w:drawing holding a floating picture in the
// form Word writes for an image whose layout is changed from "In line with
// text".
func NewAnchoredPicture(spec InlinePictureSpec, as AnchorSpec) *CT_Drawing {
	graphic, docPr := newPictureGraphic(spec)
	itoa := func(n int64) string { return strconv.FormatInt(n, 10) }
	boolText := func(b bool) string {
		if b {
			return "1"
		}
		return "0"
	}
	attr := func(local, value string) xml.Attr {
		return xml.Attr{Name: xml.Name{Local: local}, Value: value}
	}

	a := new(dml.CT_Anchor)
	a.Attrs = []xml.Attr{
		attr("distT", itoa(as.DistT)),
		attr("distB", itoa(as.DistB)),
		attr("distL", itoa(as.DistL)),
		attr("distR", itoa(as.DistR)),
		attr("simplePos", "0"),
		attr("relativeHeight", itoa(as.RelativeHeight)),
		attr("behindDoc", boolText(as.BehindDoc)),
		attr("locked", "0"),
		attr("layoutInCell", boolText(as.LayoutInCell)),
		attr("allowOverlap", boolText(as.AllowOverlap)),
	}
	a.SimplePos = new(dml.CT_Point2D)
	a.PositionH = new(dml.CT_PosH)
	setAnchorPosition(&a.PositionH.Position, as.H)
	a.PositionV = new(dml.CT_PosV)
	setAnchorPosition(&a.PositionV.Position, as.V)
	a.Extent = new(dml.CT_PositiveSize2D)
	a.Extent.Cx, a.Extent.Cy = spec.CX, spec.CY
	a.EffectExtent = dmlEl("wp:effectExtent", "l", "0", "t", "0", "r", "0", "b", "0")
	a.Wrap = newWrap(as.Wrap)
	a.DocPr = docPr
	a.CNvGraphicFramePr = dmlParent("wp:cNvGraphicFramePr",
		dmlEl("a:graphicFrameLocks", "noChangeAspect", "1"))
	a.Graphic = graphic

	d := new(CT_Drawing)
	d.Anchor = a
	return d
}

func setAnchorPosition(p *dml.Position, ap AnchorPosition) {
	p.RelativeFrom = ap.RelativeFrom
	if ap.Align != "" {
		p.SetAlign(ap.Align)
		return
	}
	p.SetOffset(ap.Offset)
}

// newWrap builds the wrap element of a kind. A tight wrap needs a wrap
// polygon; it gets the picture's bounding rectangle (in the 21600-unit
// square Word uses), which wraps like a square wrap until edited in Word.
func newWrap(kind string) *raw.RawElement {
	switch kind {
	case WrapKindNone, WrapKindTopAndBottom:
		return dmlEl("wp:" + kind)
	case WrapKindTight:
		poly := dmlParent("wp:wrapPolygon",
			dmlEl("wp:start", "x", "0", "y", "0"),
			dmlEl("wp:lineTo", "x", "0", "y", "21600"),
			dmlEl("wp:lineTo", "x", "21600", "y", "21600"),
			dmlEl("wp:lineTo", "x", "21600", "y", "0"),
			dmlEl("wp:lineTo", "x", "0", "y", "0"))
		poly.Attrs = append(poly.Attrs, xml.Attr{Name: xml.Name{Local: "edited"}, Value: "0"})
		w := dmlParent("wp:wrapTight", poly)
		w.Attrs = append(w.Attrs, xml.Attr{Name: xml.Name{Local: "wrapText"}, Value: "bothSides"})
		return w
	}
	return dmlEl("wp:wrapSquare", "wrapText", "bothSides")
}

// newPictureGraphic builds the a:graphic and wp:docPr shared by inline and
// anchored pictures.
func newPictureGraphic(spec InlinePictureSpec) (*dml.CT_GraphicalObject, *dml.CT_NonVisualDrawingProps) {
	cx, cy := fmt.Sprint(spec.CX), fmt.Sprint(spec.CY)

	pic := new(dml.CT_Picture)
	pic.NvPicPr = dmlParent("pic:nvPicPr",
		dmlEl("pic:cNvPr", "id", "0", "name", spec.FileName),
		dmlEl("pic:cNvPicPr"))
	pic.BlipFill = new(dml.CT_BlipFillProperties)
	pic.BlipFill.Blip = new(dml.CT_Blip)
	pic.BlipFill.Blip.Embed = spec.RID
	if spec.SVGRID != "" {
		svg := dmlEl("asvg:svgBlip")
		svg.Attrs = append(svg.Attrs, xml.Attr{Name: ns.Qn("r:embed"), Value: spec.SVGRID})
		ext := dmlParent("a:ext", svg)
		ext.Attrs = append(ext.Attrs, xml.Attr{Name: xml.Name{Local: "uri"}, Value: SVGBlipExtURI})
		pic.BlipFill.Blip.Children = append(pic.BlipFill.Blip.Children, dmlParent("a:extLst", ext))
	}
	pic.BlipFill.Rest = []*raw.RawElement{
		dmlParent("a:stretch", dmlEl("a:fillRect")),
	}
	// a:prstGeom/@prst is required by the schema.
	geom := dmlEl("a:prstGeom", "prst", "rect")
	geom.Children = append(geom.Children, dmlEl("a:avLst"))
	pic.SpPr = new(dml.CT_ShapeProperties)
	pic.SpPr.Children = []*raw.RawElement{
		dmlParent("a:xfrm",
			dmlEl("a:off", "x", "0", "y", "0"),
			dmlEl("a:ext", "cx", cx, "cy", cy)),
		geom,
	}
	// The pic prefix is declared on pic:pic in Word's output; the encoder adds
	// the declaration itself.

	gd := new(dml.CT_GraphicalObjectData)
	gd.Uri = dml.PictureURI
	gd.Pic = pic
	graphic := new(dml.CT_GraphicalObject)
	graphic.GraphicData = gd

	docPr := new(dml.CT_NonVisualDrawingProps)
	docPr.ID = spec.DocPrID
	docPr.Name = fmt.Sprintf("Picture %d", spec.DocPrID)
	alt := spec.AltText
	docPr.Descr = &alt
	if spec.Title != "" {
		title := spec.Title
		docPr.Title = &title
	}
	return graphic, docPr
}

func init() {
	registry.Register(ns.Qn("w:drawing"), func() registry.Element { return new(CT_Drawing) })
}
