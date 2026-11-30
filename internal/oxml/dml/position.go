package dml

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/raw"
	"github.com/theAstiv/docx-go/internal/oxml/registry"
)

// Position holds what wp:positionH (CT_PosH) and wp:positionV (CT_PosV)
// share: the base the position is measured from and either an alignment
// (wp:align) or an offset in EMU (wp:posOffset).
//
// Align and PosOffset are typed only when the element is the first child
// and holds plain text that reads back unchanged; anything else (a
// wp14:pctPosHOffset, an offset written as "+5", an unknown child) stays
// raw in Extras, so the element is written back as it was read.
type Position struct {
	RelativeFrom string
	// Align is the wp:align text (left, center, right, inside, outside for
	// positionH; top, center, bottom, inside, outside for positionV).
	Align *string
	// PosOffset is the wp:posOffset value in EMU.
	PosOffset *int64
	// ExtraAttrs preserves attributes other than relativeFrom.
	ExtraAttrs []xml.Attr
	// Extras preserves the other children, written after Align/PosOffset.
	Extras []*raw.RawElement
}

// SetAlign sets the position to an alignment, dropping any offset.
func (p *Position) SetAlign(align string) {
	p.Align, p.PosOffset = &align, nil
	p.Extras = dropPositionChoice(p.Extras)
}

// SetOffset sets the position to an offset in EMU, dropping any alignment.
func (p *Position) SetOffset(emu int64) {
	p.Align, p.PosOffset = nil, &emu
	p.Extras = dropPositionChoice(p.Extras)
}

// dropPositionChoice removes raw children that would compete with a typed
// align or offset: the choice holds exactly one of them.
func dropPositionChoice(extras []*raw.RawElement) []*raw.RawElement {
	out := extras[:0]
	for _, re := range extras {
		switch re.QName {
		case ns.Qn("wp:align"), ns.Qn("wp:posOffset"),
			ns.Qn("wp14:pctPosHOffset"), ns.Qn("wp14:pctPosVOffset"):
			continue
		}
		out = append(out, re)
	}
	return out
}

func (p *Position) marshal(e *xml.Encoder, name xml.Name) error {
	start := xml.StartElement{Name: name}
	start.Attr = append(start.Attr, xml.Attr{Name: xml.Name{Local: "relativeFrom"}, Value: p.RelativeFrom})
	start.Attr = append(start.Attr, p.ExtraAttrs...)
	if err := e.EncodeToken(start); err != nil {
		return fmt.Errorf("dml: %s start: %w", name.Local, err)
	}
	switch {
	case p.Align != nil:
		if err := textElement(e, ns.Qn("wp:align"), *p.Align); err != nil {
			return err
		}
	case p.PosOffset != nil:
		if err := textElement(e, ns.Qn("wp:posOffset"), strconv.FormatInt(*p.PosOffset, 10)); err != nil {
			return err
		}
	}
	if err := marshalRaw(e, p.Extras); err != nil {
		return err
	}
	return e.EncodeToken(xml.EndElement{Name: name})
}

func (p *Position) unmarshal(d *xml.Decoder, start xml.StartElement) error {
	p.RelativeFrom, p.Align, p.PosOffset, p.ExtraAttrs, p.Extras = "", nil, nil, nil, nil
	for _, a := range start.Attr {
		switch {
		case isNSDecl(a):
		case a.Name.Space == "" && a.Name.Local == "relativeFrom":
			p.RelativeFrom = a.Value
		default:
			p.ExtraAttrs = append(p.ExtraAttrs, a)
		}
	}
	first := true
	for {
		tok, err := d.Token()
		if err != nil {
			return fmt.Errorf("dml: %s: %w", start.Name.Local, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			re, err := readRaw(d, t)
			if err != nil {
				return err
			}
			if typed := first && p.typeChoice(re); !typed {
				p.Extras = append(p.Extras, re)
			}
			first = false
		case xml.EndElement:
			return nil
		}
	}
}

// typeChoice types re as the align or offset when it holds nothing but text
// that is written back unchanged, and reports whether it did.
func (p *Position) typeChoice(re *raw.RawElement) bool {
	if len(re.Attrs) != 0 {
		return false
	}
	text, ok := plainText(re)
	if !ok {
		return false
	}
	switch re.QName {
	case ns.Qn("wp:align"):
		p.Align = &text
		return true
	case ns.Qn("wp:posOffset"):
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil || strconv.FormatInt(n, 10) != text {
			return false
		}
		p.PosOffset = &n
		return true
	}
	return false
}

// plainText returns the text of an element whose children are all
// character data, and false when it holds anything else.
func plainText(re *raw.RawElement) (string, bool) {
	var b strings.Builder
	for _, c := range re.Children {
		cd, ok := c.(xml.CharData)
		if !ok {
			return "", false
		}
		b.Write(cd)
	}
	return b.String(), true
}

// textElement writes <name>text</name>.
func textElement(e *xml.Encoder, name xml.Name, text string) error {
	if err := e.EncodeToken(xml.StartElement{Name: name}); err != nil {
		return fmt.Errorf("dml: %s start: %w", name.Local, err)
	}
	if err := e.EncodeToken(xml.CharData(text)); err != nil {
		return fmt.Errorf("dml: %s text: %w", name.Local, err)
	}
	if err := e.EncodeToken(xml.EndElement{Name: name}); err != nil {
		return fmt.Errorf("dml: %s end: %w", name.Local, err)
	}
	return nil
}

// CT_PosH is the wp:positionH element: the horizontal position of an
// anchored drawing.
type CT_PosH struct {
	Position
}

// MarshalXML emits <wp:positionH>.
func (p *CT_PosH) MarshalXML(e *xml.Encoder, _ xml.StartElement) error {
	return p.marshal(e, ns.Qn("wp:positionH"))
}

// UnmarshalXML reads a wp:positionH element.
func (p *CT_PosH) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	return p.unmarshal(d, start)
}

// CT_PosV is the wp:positionV element: the vertical position of an anchored
// drawing.
type CT_PosV struct {
	Position
}

// MarshalXML emits <wp:positionV>.
func (p *CT_PosV) MarshalXML(e *xml.Encoder, _ xml.StartElement) error {
	return p.marshal(e, ns.Qn("wp:positionV"))
}

// UnmarshalXML reads a wp:positionV element.
func (p *CT_PosV) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	return p.unmarshal(d, start)
}

func init() {
	registry.Register(ns.Qn("wp:positionH"), func() registry.Element { return new(CT_PosH) })
	registry.Register(ns.Qn("wp:positionV"), func() registry.Element { return new(CT_PosV) })
}
