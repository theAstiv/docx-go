package wml

import (
	"encoding/xml"
	"fmt"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/raw"
	"github.com/theAstiv/docx-go/internal/oxml/registry"
)

// CT_Footnotes is the root element of a footnotes part (w:footnotes).
// Attrs keeps the root's namespace declarations for nsfix, as CT_Document's
// do. Children other than w:footnote (the schema allows none) are kept in
// Extras and written after the notes.
type CT_Footnotes struct {
	Attrs  []xml.Attr
	Notes  []*CT_FtnEdn
	Extras []*raw.RawElement
}

// MarshalXML encodes w:footnotes.
func (f *CT_Footnotes) MarshalXML(e *xml.Encoder, _ xml.StartElement) error {
	return marshalNotesRoot(e, ns.Qn("w:footnotes"), f.Attrs, f.Notes, f.Extras)
}

// UnmarshalXML reads w:footnotes.
func (f *CT_Footnotes) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	var err error
	f.Attrs, f.Notes, f.Extras, err = unmarshalNotesRoot(d, start, false)
	return err
}

// marshalNotesRoot encodes a footnotes or endnotes root (CT_Footnotes,
// CT_Endnotes).
func marshalNotesRoot(e *xml.Encoder, name xml.Name, attrs []xml.Attr, notes []*CT_FtnEdn, extras []*raw.RawElement) error {
	start := xml.StartElement{Name: name, Attr: attrs}
	if err := e.EncodeToken(start); err != nil {
		return fmt.Errorf("wml: %s: %w", name.Local, err)
	}
	for _, n := range notes {
		if err := n.MarshalXML(e, xml.StartElement{}); err != nil {
			return err
		}
	}
	if err := rawMarshalChildren(e, extras); err != nil {
		return err
	}
	if err := e.EncodeToken(xml.EndElement{Name: name}); err != nil {
		return fmt.Errorf("wml: %s: %w", name.Local, err)
	}
	return nil
}

// unmarshalNotesRoot reads a footnotes or endnotes root (CT_Footnotes,
// CT_Endnotes).
func unmarshalNotesRoot(d *xml.Decoder, start xml.StartElement, endnote bool) ([]xml.Attr, []*CT_FtnEdn, []*raw.RawElement, error) {
	var attrs []xml.Attr
	for _, a := range start.Attr {
		// The encoder emits the default namespace itself; keep the prefixed
		// declarations, which nsfix rebuilds the root from.
		if a.Name.Space == "" && a.Name.Local == "xmlns" {
			continue
		}
		attrs = append(attrs, a)
	}
	child := noteName(endnote)
	var notes []*CT_FtnEdn
	var extras []*raw.RawElement
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, nil, nil, fmt.Errorf("wml: %s: %w", start.Name.Local, err)
		}
		switch t := tok.(type) {
		case xml.EndElement:
			return attrs, notes, extras, nil
		case xml.StartElement:
			if t.Name == child {
				n := new(CT_FtnEdn)
				if err := n.UnmarshalXML(d, t); err != nil {
					return nil, nil, nil, err
				}
				notes = append(notes, n)
				continue
			}
			re := new(raw.RawElement)
			if err := re.UnmarshalXML(d, t); err != nil {
				return nil, nil, nil, err
			}
			extras = append(extras, re)
		}
	}
}

func init() {
	registry.Register(ns.Qn("w:footnotes"), func() registry.Element { return new(CT_Footnotes) })
}
