package dml

import (
	"encoding/xml"
	"strconv"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/registry"
)

// CT_Point2D is the wp:simplePos element: the position of an anchored
// drawing in EMU from the page's top-left corner, used only when the
// anchor's simplePos attribute is on. Word writes it as x="0" y="0"
// otherwise.
type CT_Point2D struct {
	X, Y int64
	// ExtraAttrs preserves attributes other than x and y.
	ExtraAttrs []xml.Attr
}

// MarshalXML emits <wp:simplePos>.
func (p *CT_Point2D) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	start.Name = ns.Qn("wp:simplePos")
	start.Attr = append(start.Attr,
		xml.Attr{Name: xml.Name{Local: "x"}, Value: strconv.FormatInt(p.X, 10)},
		xml.Attr{Name: xml.Name{Local: "y"}, Value: strconv.FormatInt(p.Y, 10)},
	)
	start.Attr = append(start.Attr, p.ExtraAttrs...)
	return emptyElement(e, start)
}

// UnmarshalXML reads a wp:simplePos element.
func (p *CT_Point2D) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	p.X, p.Y, p.ExtraAttrs = 0, 0, nil
	for _, a := range start.Attr {
		switch {
		case isNSDecl(a):
		case a.Name.Space == "" && a.Name.Local == "x":
			p.X = attrInt64(a.Value)
		case a.Name.Space == "" && a.Name.Local == "y":
			p.Y = attrInt64(a.Value)
		default:
			p.ExtraAttrs = append(p.ExtraAttrs, a)
		}
	}
	return d.Skip()
}

func init() {
	registry.Register(ns.Qn("wp:simplePos"), func() registry.Element { return new(CT_Point2D) })
}
