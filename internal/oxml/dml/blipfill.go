package dml

import (
	"encoding/xml"
	"fmt"
	"strconv"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/raw"
	"github.com/theAstiv/docx-go/internal/oxml/registry"
)

// CT_BlipFillProperties is the pic:blipFill element of a picture.
//
// Blip is the image reference. Rest holds the crop (a:srcRect) and the fill
// mode (a:stretch or a:tile), which follow the blip in the schema sequence.
type CT_BlipFillProperties struct {
	// Attrs preserves dpi, rotWithShape.
	Attrs []xml.Attr
	Blip  *CT_Blip
	Rest  []*raw.RawElement
}

// MarshalXML emits <pic:blipFill>.
func (f *CT_BlipFillProperties) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	start.Name = ns.Qn("pic:blipFill")
	start.Attr = append(start.Attr, f.Attrs...)
	if err := e.EncodeToken(start); err != nil {
		return fmt.Errorf("dml: blipFill start: %w", err)
	}
	if f.Blip != nil {
		if err := f.Blip.MarshalXML(e, xml.StartElement{}); err != nil {
			return err
		}
	}
	if err := marshalRaw(e, f.Rest); err != nil {
		return err
	}
	return e.EncodeToken(xml.EndElement{Name: start.Name})
}

// UnmarshalXML reads a pic:blipFill element.
func (f *CT_BlipFillProperties) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	f.Attrs, f.Blip, f.Rest = nil, nil, nil
	for _, a := range start.Attr {
		if !isNSDecl(a) {
			f.Attrs = append(f.Attrs, a)
		}
	}
	for {
		tok, err := d.Token()
		if err != nil {
			return fmt.Errorf("dml: blipFill: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name == ns.Qn("a:blip") && f.Blip == nil {
				f.Blip = new(CT_Blip)
				if err := f.Blip.UnmarshalXML(d, t); err != nil {
					return err
				}
				continue
			}
			re, err := readRaw(d, t)
			if err != nil {
				return err
			}
			f.Rest = append(f.Rest, re)
		case xml.EndElement:
			return nil
		}
	}
}

// SrcRect returns the crop (a:srcRect) as the share of the image cut from
// each edge, in thousandths of a percent (100000 is the whole image; a
// negative value adds space). ok is false when there is no a:srcRect.
func (f *CT_BlipFillProperties) SrcRect() (l, t, r, b int64, ok bool) {
	for _, re := range f.Rest {
		if re.QName != ns.Qn("a:srcRect") {
			continue
		}
		get := func(local string) int64 {
			s, _ := attrStr(re.Attrs, "", local)
			return attrInt64(s)
		}
		return get("l"), get("t"), get("r"), get("b"), true
	}
	return 0, 0, 0, 0, false
}

// SetSrcRect sets the crop. All zeros removes the a:srcRect; otherwise it
// is written before the fill mode (a:stretch or a:tile), as the schema
// orders it, with zero edges omitted.
func (f *CT_BlipFillProperties) SetSrcRect(l, t, r, b int64) {
	at := -1
	for i, re := range f.Rest {
		if re.QName == ns.Qn("a:srcRect") {
			at = i
			break
		}
	}
	if l == 0 && t == 0 && r == 0 && b == 0 {
		if at >= 0 {
			f.Rest = append(f.Rest[:at], f.Rest[at+1:]...)
		}
		return
	}
	re := new(raw.RawElement)
	re.QName = ns.Qn("a:srcRect")
	for _, e := range []struct {
		local string
		v     int64
	}{{"l", l}, {"t", t}, {"r", r}, {"b", b}} {
		if e.v != 0 {
			re.Attrs = append(re.Attrs, xml.Attr{Name: xml.Name{Local: e.local}, Value: strconv.FormatInt(e.v, 10)})
		}
	}
	if at >= 0 {
		// Keep any extension attributes of the existing element.
		for _, a := range f.Rest[at].Attrs {
			switch {
			case a.Name.Space == "" && (a.Name.Local == "l" || a.Name.Local == "t" || a.Name.Local == "r" || a.Name.Local == "b"):
			default:
				re.Attrs = append(re.Attrs, a)
			}
		}
		f.Rest[at] = re
		return
	}
	// a:srcRect follows the blip and precedes the fill mode.
	f.Rest = append([]*raw.RawElement{re}, f.Rest...)
}

func init() {
	registry.Register(ns.Qn("pic:blipFill"), func() registry.Element { return new(CT_BlipFillProperties) })
}
