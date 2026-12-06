package wml

import (
	"encoding/xml"
	"fmt"
	"strconv"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/raw"
	"github.com/theAstiv/docx-go/internal/oxml/registry"
)

// Note types (w:type, ST_FtnEdn). A normal note has no w:type.
const (
	NoteTypeNormal                = "normal"
	NoteTypeSeparator             = "separator"
	NoteTypeContinuationSeparator = "continuationSeparator"
	NoteTypeContinuationNotice    = "continuationNotice"
)

// CT_FtnEdn is one w:footnote or w:endnote: its type (separator notes and
// continuation notices keep theirs; "" is a normal note), its id and its
// block content. One Go type serves both, as one schema type does; Endnote
// records which element it is. ExtraAttrs holds the other attributes as
// written.
type CT_FtnEdn struct {
	Endnote    bool
	Type       string
	ID         int64
	ExtraAttrs []xml.Attr
	Children   []BlockElement
}

func noteName(endnote bool) xml.Name {
	if endnote {
		return ns.Qn("w:endnote")
	}
	return ns.Qn("w:footnote")
}

// IsNormal reports whether the note is a normal note, one the text
// references, rather than a separator or continuation notice.
func (n *CT_FtnEdn) IsNormal() bool {
	return n.Type == "" || n.Type == NoteTypeNormal
}

// MarshalXML emits the note element.
func (n *CT_FtnEdn) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	start.Name = noteName(n.Endnote)
	if n.Type != "" {
		start.Attr = append(start.Attr, xml.Attr{Name: ns.Qn("w:type"), Value: n.Type})
	}
	start.Attr = append(start.Attr, xml.Attr{Name: ns.Qn("w:id"), Value: strconv.FormatInt(n.ID, 10)})
	start.Attr = append(start.Attr, n.ExtraAttrs...)
	if err := e.EncodeToken(start); err != nil {
		return fmt.Errorf("wml: CT_FtnEdn: %w", err)
	}
	for _, c := range n.Children {
		if err := c.MarshalXML(e, xml.StartElement{}); err != nil {
			return err
		}
	}
	if err := e.EncodeToken(xml.EndElement{Name: start.Name}); err != nil {
		return fmt.Errorf("wml: CT_FtnEdn: %w", err)
	}
	return nil
}

// UnmarshalXML reads a note element. A note without a numeric w:id is an
// error.
func (n *CT_FtnEdn) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	n.Endnote = start.Name.Local == "endnote"
	n.Type, n.ID, n.ExtraAttrs, n.Children = "", 0, nil, nil
	found := false
	for _, a := range elementAttrs(start) {
		if a.Name.Space == ns.W || a.Name.Space == "" {
			switch a.Name.Local {
			case "type":
				n.Type = a.Value
				continue
			case "id":
				if found {
					break
				}
				v, err := strconv.ParseInt(a.Value, 10, 64)
				if err != nil || strconv.FormatInt(v, 10) != a.Value {
					return fmt.Errorf("wml: CT_FtnEdn: invalid w:id %q", a.Value)
				}
				n.ID, found = v, true
				continue
			}
		}
		n.ExtraAttrs = append(n.ExtraAttrs, a)
	}
	if !found {
		return fmt.Errorf("wml: CT_FtnEdn: %s without w:id", start.Name.Local)
	}
	for {
		tok, err := d.Token()
		if err != nil {
			return fmt.Errorf("wml: CT_FtnEdn: %w", err)
		}
		switch t := tok.(type) {
		case xml.EndElement:
			return nil
		case xml.StartElement:
			child, err := unmarshalBlockElement(d, t)
			if err != nil {
				return err
			}
			n.Children = append(n.Children, child)
		}
	}
}

// NewSeparatorNote returns the separator (typ NoteTypeSeparator) or
// continuation separator (NoteTypeContinuationSeparator) note Word puts in
// every notes part: one paragraph, without spacing, holding the line.
func NewSeparatorNote(endnote bool, typ string, id int64) *CT_FtnEdn {
	line := new(raw.RawElement)
	line.QName = ns.Qn("w:" + typ)
	r := new(CT_R)
	r.Children = []RunContentElement{&RawRunContent{E: line}}
	p := new(CT_P)
	p.PPr = new(CT_PPr)
	p.PPr.SetSpacingAfter(i64(0))
	p.PPr.SetSpacingLine(i64(240))
	p.PPr.SetSpacingLineRule("auto")
	p.Children = []InlineElement{r}
	return &CT_FtnEdn{Endnote: endnote, Type: typ, ID: id, ExtraAttrs: nil, Children: []BlockElement{p}}
}

func init() {
	registry.Register(ns.Qn("w:footnote"), func() registry.Element {
		return &CT_FtnEdn{Endnote: false, Type: "", ID: 0, ExtraAttrs: nil, Children: nil}
	})
	registry.Register(ns.Qn("w:endnote"), func() registry.Element {
		return &CT_FtnEdn{Endnote: true, Type: "", ID: 0, ExtraAttrs: nil, Children: nil}
	})
}
