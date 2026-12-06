package dml

import (
	"encoding/xml"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/registry"
)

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
	registry.Register(ns.Qn("wp:positionV"), func() registry.Element { return new(CT_PosV) })
}
