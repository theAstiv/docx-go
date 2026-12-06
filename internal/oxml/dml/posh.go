package dml

import (
	"encoding/xml"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/registry"
)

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

func init() {
	registry.Register(ns.Qn("wp:positionH"), func() registry.Element { return new(CT_PosH) })
}
