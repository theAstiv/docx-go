package dml

import (
	"encoding/xml"
	"fmt"
	"strconv"

	"github.com/theAstiv/docx-go/internal/oxml/common"
	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/raw"
	"github.com/theAstiv/docx-go/internal/oxml/registry"
)

// Schema slots of wp:anchor's children (CT_Anchor's xs:sequence). AnchorExtra
// records the slot a raw child followed.
const (
	// AnchorSlotStart places an extra before wp:simplePos.
	AnchorSlotStart = -1
	// AnchorSlotSimplePos is wp:simplePos.
	AnchorSlotSimplePos = 0
	// AnchorSlotPositionH is wp:positionH.
	AnchorSlotPositionH = 1
	// AnchorSlotPositionV is wp:positionV.
	AnchorSlotPositionV = 2
	// AnchorSlotExtent is wp:extent.
	AnchorSlotExtent = 3
	// AnchorSlotEffectExtent is wp:effectExtent.
	AnchorSlotEffectExtent = 4
	// AnchorSlotWrap is the wrap choice (wp:wrapNone, wrapSquare, wrapTight,
	// wrapThrough, wrapTopAndBottom).
	AnchorSlotWrap = 5
	// AnchorSlotDocPr is wp:docPr.
	AnchorSlotDocPr = 6
	// AnchorSlotCNvGraphicFramePr is wp:cNvGraphicFramePr.
	AnchorSlotCNvGraphicFramePr = 7
	// AnchorSlotGraphic is a:graphic.
	AnchorSlotGraphic = 8
)

// wrapNames are the elements of the anchor's wrap choice.
var wrapNames = map[xml.Name]bool{
	ns.Qn("wp:wrapNone"):         true,
	ns.Qn("wp:wrapSquare"):       true,
	ns.Qn("wp:wrapTight"):        true,
	ns.Qn("wp:wrapThrough"):      true,
	ns.Qn("wp:wrapTopAndBottom"): true,
}

// AnchorExtra is a child of wp:anchor that is not modelled, with the schema
// slot it followed (AnchorSlotStart when it came first). Word 2010 writes
// wp14:sizeRelH / wp14:sizeRelV after a:graphic, and mc:AlternateContent in
// place of wp:positionH / wp:positionV when a position is relative
// (wp14:pctPosHOffset).
type AnchorExtra struct {
	After int
	E     *raw.RawElement
}

// CT_Anchor is the wp:anchor element: a floating drawing, positioned
// relative to the page, margin, column or paragraph, with text wrapped
// around it.
//
// The schema children are typed, except the effect extent, the wrap choice
// and cNvGraphicFramePr, which stay raw (wrap polygons are not modelled).
// A child is typed only when it comes in schema order and has not been seen
// before; anything else is kept in Extras with the slot it followed, so a
// drawing is written back with its children in the order they were read.
//
// Attrs keeps every attribute in source order and spelling (distT, distB,
// distL, distR, simplePos, relativeHeight, behindDoc, locked, layoutInCell,
// hidden, allowOverlap, wp14:anchorId, ...); the accessors below read and
// write the schema ones.
type CT_Anchor struct {
	Attrs             []xml.Attr
	SimplePos         *CT_Point2D
	PositionH         *CT_PosH
	PositionV         *CT_PosV
	Extent            *CT_PositiveSize2D
	EffectExtent      *raw.RawElement
	Wrap              *raw.RawElement
	DocPr             *CT_NonVisualDrawingProps
	CNvGraphicFramePr *raw.RawElement
	Graphic           *CT_GraphicalObject
	Extras            []AnchorExtra
}

// MarshalXML emits <wp:anchor> with its children in schema order and each
// extra after the slot it followed.
func (a *CT_Anchor) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	start.Name = ns.Qn("wp:anchor")
	start.Attr = append(start.Attr, a.Attrs...)
	if err := e.EncodeToken(start); err != nil {
		return fmt.Errorf("dml: anchor start: %w", err)
	}
	if err := a.marshalExtras(e, AnchorSlotStart); err != nil {
		return err
	}
	for slot := AnchorSlotSimplePos; slot <= AnchorSlotGraphic; slot++ {
		if err := a.marshalSlot(e, slot); err != nil {
			return err
		}
		if err := a.marshalExtras(e, slot); err != nil {
			return err
		}
	}
	// Extras recorded after a slot beyond the last one still go out.
	for _, x := range a.Extras {
		if x.After > AnchorSlotGraphic || x.After < AnchorSlotStart {
			if err := x.E.MarshalXML(e, xml.StartElement{}); err != nil {
				return fmt.Errorf("dml: anchor extra: %w", err)
			}
		}
	}
	return e.EncodeToken(xml.EndElement{Name: start.Name})
}

func (a *CT_Anchor) marshalExtras(e *xml.Encoder, slot int) error {
	for _, x := range a.Extras {
		if x.After != slot || x.E == nil {
			continue
		}
		if err := x.E.MarshalXML(e, xml.StartElement{}); err != nil {
			return fmt.Errorf("dml: anchor extra: %w", err)
		}
	}
	return nil
}

func (a *CT_Anchor) marshalSlot(e *xml.Encoder, slot int) error {
	var el interface {
		MarshalXML(*xml.Encoder, xml.StartElement) error
	}
	switch slot {
	case AnchorSlotSimplePos:
		if a.SimplePos != nil {
			el = a.SimplePos
		}
	case AnchorSlotPositionH:
		if a.PositionH != nil {
			el = a.PositionH
		}
	case AnchorSlotPositionV:
		if a.PositionV != nil {
			el = a.PositionV
		}
	case AnchorSlotExtent:
		if a.Extent != nil {
			el = a.Extent
		}
	case AnchorSlotEffectExtent:
		if a.EffectExtent != nil {
			el = a.EffectExtent
		}
	case AnchorSlotWrap:
		if a.Wrap != nil {
			el = a.Wrap
		}
	case AnchorSlotDocPr:
		if a.DocPr != nil {
			el = a.DocPr
		}
	case AnchorSlotCNvGraphicFramePr:
		if a.CNvGraphicFramePr != nil {
			el = a.CNvGraphicFramePr
		}
	case AnchorSlotGraphic:
		if a.Graphic != nil {
			el = a.Graphic
		}
	}
	if el == nil {
		return nil
	}
	if err := el.MarshalXML(e, xml.StartElement{}); err != nil {
		return fmt.Errorf("dml: anchor child %d: %w", slot, err)
	}
	return nil
}

// UnmarshalXML reads a wp:anchor element.
func (a *CT_Anchor) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	a.Attrs, a.SimplePos, a.PositionH, a.PositionV, a.Extent = nil, nil, nil, nil, nil
	a.EffectExtent, a.Wrap, a.DocPr, a.CNvGraphicFramePr, a.Graphic, a.Extras = nil, nil, nil, nil, nil, nil
	for _, at := range start.Attr {
		if !isNSDecl(at) {
			a.Attrs = append(a.Attrs, at)
		}
	}
	last := AnchorSlotStart
	for {
		tok, err := d.Token()
		if err != nil {
			return fmt.Errorf("dml: anchor: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			slot := anchorSlot(t.Name)
			if slot > last {
				if err := a.readSlot(d, t, slot); err != nil {
					return err
				}
				last = slot
				continue
			}
			re, err := readRaw(d, t)
			if err != nil {
				return err
			}
			a.Extras = append(a.Extras, AnchorExtra{After: last, E: re})
		case xml.EndElement:
			return nil
		}
	}
}

// anchorSlot returns the schema slot of a child name, or AnchorSlotStart
// for a name that has none.
func anchorSlot(n xml.Name) int {
	switch n {
	case ns.Qn("wp:simplePos"):
		return AnchorSlotSimplePos
	case ns.Qn("wp:positionH"):
		return AnchorSlotPositionH
	case ns.Qn("wp:positionV"):
		return AnchorSlotPositionV
	case ns.Qn("wp:extent"):
		return AnchorSlotExtent
	case ns.Qn("wp:effectExtent"):
		return AnchorSlotEffectExtent
	case ns.Qn("wp:docPr"):
		return AnchorSlotDocPr
	case ns.Qn("wp:cNvGraphicFramePr"):
		return AnchorSlotCNvGraphicFramePr
	case ns.Qn("a:graphic"):
		return AnchorSlotGraphic
	}
	if wrapNames[n] {
		return AnchorSlotWrap
	}
	return AnchorSlotStart
}

func (a *CT_Anchor) readSlot(d *xml.Decoder, t xml.StartElement, slot int) error {
	var err error
	switch slot {
	case AnchorSlotSimplePos:
		a.SimplePos = new(CT_Point2D)
		err = a.SimplePos.UnmarshalXML(d, t)
	case AnchorSlotPositionH:
		a.PositionH = new(CT_PosH)
		err = a.PositionH.UnmarshalXML(d, t)
	case AnchorSlotPositionV:
		a.PositionV = new(CT_PosV)
		err = a.PositionV.UnmarshalXML(d, t)
	case AnchorSlotExtent:
		a.Extent = new(CT_PositiveSize2D)
		err = a.Extent.UnmarshalXML(d, t)
	case AnchorSlotEffectExtent:
		a.EffectExtent, err = readRaw(d, t)
	case AnchorSlotWrap:
		a.Wrap, err = readRaw(d, t)
	case AnchorSlotDocPr:
		a.DocPr = new(CT_NonVisualDrawingProps)
		err = a.DocPr.UnmarshalXML(d, t)
	case AnchorSlotCNvGraphicFramePr:
		a.CNvGraphicFramePr, err = readRaw(d, t)
	case AnchorSlotGraphic:
		a.Graphic = new(CT_GraphicalObject)
		err = a.Graphic.UnmarshalXML(d, t)
	}
	return err
}

// Picture returns the anchor's pic:pic payload, or nil (a text box, shape
// or chart).
func (a *CT_Anchor) Picture() *CT_Picture { return a.Graphic.Picture() }

// SetExtentEMU sets the displayed size in EMU, keeping the picture's own
// transform in step as CT_Inline.SetExtentEMU does.
func (a *CT_Anchor) SetExtentEMU(cx, cy int64) {
	if a.Extent == nil {
		a.Extent = new(CT_PositiveSize2D)
	}
	a.Extent.Cx, a.Extent.Cy = cx, cy
	if pic := a.Picture(); pic != nil && pic.SpPr != nil {
		pic.SpPr.SetExtentEMU(cx, cy)
	}
}

// WrapKind returns the local name of the wrap element (wrapSquare,
// wrapNone, ...), or "" when the anchor has none in its schema slot.
func (a *CT_Anchor) WrapKind() string {
	if a.Wrap == nil {
		return ""
	}
	return a.Wrap.QName.Local
}

// attr returns the value of the unqualified attribute named local.
func (a *CT_Anchor) attr(local string) (string, bool) {
	return attrStr(a.Attrs, "", local)
}

// SetAttr sets an unqualified attribute in place, appending it when absent.
func (a *CT_Anchor) SetAttr(local, value string) { setAttr(&a.Attrs, local, value) }

// boolAttr reads an xsd:boolean attribute; ok is false when it is absent or
// unreadable.
func (a *CT_Anchor) boolAttr(local string) (v, ok bool) {
	s, present := a.attr(local)
	if !present {
		return false, false
	}
	return common.ParseOnOff(s)
}

func boolText(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// BehindDoc reports the behindDoc attribute: the drawing sits behind the
// text.
func (a *CT_Anchor) BehindDoc() bool { v, _ := a.boolAttr("behindDoc"); return v }

// SetBehindDoc sets the behindDoc attribute.
func (a *CT_Anchor) SetBehindDoc(b bool) { a.SetAttr("behindDoc", boolText(b)) }

// LayoutInCell reports the layoutInCell attribute: a drawing anchored in a
// table cell is laid out inside the cell.
func (a *CT_Anchor) LayoutInCell() bool { v, _ := a.boolAttr("layoutInCell"); return v }

// SetLayoutInCell sets the layoutInCell attribute.
func (a *CT_Anchor) SetLayoutInCell(b bool) { a.SetAttr("layoutInCell", boolText(b)) }

// AllowOverlap reports the allowOverlap attribute.
func (a *CT_Anchor) AllowOverlap() bool { v, _ := a.boolAttr("allowOverlap"); return v }

// SetAllowOverlap sets the allowOverlap attribute.
func (a *CT_Anchor) SetAllowOverlap(b bool) { a.SetAttr("allowOverlap", boolText(b)) }

// Locked reports the locked attribute (the anchor may not move).
func (a *CT_Anchor) Locked() bool { v, _ := a.boolAttr("locked"); return v }

// SetLocked sets the locked attribute.
func (a *CT_Anchor) SetLocked(b bool) { a.SetAttr("locked", boolText(b)) }

// RelativeHeight returns the relativeHeight attribute (the z-order among
// anchored drawings; higher is in front); ok is false when it is absent or
// not a number.
func (a *CT_Anchor) RelativeHeight() (int64, bool) {
	s, present := a.attr("relativeHeight")
	if !present {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// SetRelativeHeight sets the relativeHeight attribute.
func (a *CT_Anchor) SetRelativeHeight(n int64) {
	a.SetAttr("relativeHeight", strconv.FormatInt(n, 10))
}

// Dist returns the distT, distB, distL and distR attributes: the space
// between the drawing and the text wrapped around it, in EMU.
func (a *CT_Anchor) Dist() (top, bottom, left, right int64) {
	get := func(local string) int64 {
		s, _ := a.attr(local)
		return attrInt64(s)
	}
	return get("distT"), get("distB"), get("distL"), get("distR")
}

// SetDist sets the distT, distB, distL and distR attributes.
func (a *CT_Anchor) SetDist(top, bottom, left, right int64) {
	a.SetAttr("distT", strconv.FormatInt(top, 10))
	a.SetAttr("distB", strconv.FormatInt(bottom, 10))
	a.SetAttr("distL", strconv.FormatInt(left, 10))
	a.SetAttr("distR", strconv.FormatInt(right, 10))
}

func init() {
	registry.Register(ns.Qn("wp:anchor"), func() registry.Element { return new(CT_Anchor) })
}
