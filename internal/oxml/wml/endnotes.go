package wml

import (
	"encoding/xml"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/raw"
	"github.com/theAstiv/docx-go/internal/oxml/registry"
)

// CT_Endnotes is the root element of an endnotes part (w:endnotes), laid
// out as CT_Footnotes.
type CT_Endnotes struct {
	Attrs  []xml.Attr
	Notes  []*CT_FtnEdn
	Extras []*raw.RawElement
}

// MarshalXML encodes w:endnotes.
func (f *CT_Endnotes) MarshalXML(e *xml.Encoder, _ xml.StartElement) error {
	return marshalNotesRoot(e, ns.Qn("w:endnotes"), f.Attrs, f.Notes, f.Extras)
}

// UnmarshalXML reads w:endnotes.
func (f *CT_Endnotes) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	var err error
	f.Attrs, f.Notes, f.Extras, err = unmarshalNotesRoot(d, start, true)
	return err
}

func init() {
	registry.Register(ns.Qn("w:endnotes"), func() registry.Element { return new(CT_Endnotes) })
}
