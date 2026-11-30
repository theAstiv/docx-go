package wml

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/raw"
	"github.com/theAstiv/docx-go/internal/oxml/registry"
)

// ── CT_Hdr ────────────────────────────────────────────────────────────────────

// CT_Hdr is the root element of a header part (w:hdr).
// It holds block-level content identical to the document body but without a
// trailing sectPr.
type CT_Hdr struct {
	Attrs    []xml.Attr
	Children []BlockElement
}

// MarshalXML encodes the header root element.
func (h *CT_Hdr) MarshalXML(e *xml.Encoder, _ xml.StartElement) error {
	start := xml.StartElement{Name: ns.Qn("w:hdr"), Attr: h.Attrs}
	if err := e.EncodeToken(start); err != nil {
		return err
	}
	for _, child := range h.Children {
		if err := child.MarshalXML(e, xml.StartElement{}); err != nil {
			return err
		}
	}
	return e.EncodeToken(xml.EndElement{Name: ns.Qn("w:hdr")})
}

// UnmarshalXML reads a w:hdr element.
func (h *CT_Hdr) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	h.Attrs = h.Attrs[:0]
	h.Children = h.Children[:0]
	for _, a := range start.Attr {
		if a.Name.Space == "" && a.Name.Local == "xmlns" {
			continue
		}
		h.Attrs = append(h.Attrs, a)
	}
	for {
		tok, err := d.Token()
		if err != nil {
			return fmt.Errorf("CT_Hdr: %w", err)
		}
		switch t := tok.(type) {
		case xml.EndElement:
			return nil
		case xml.StartElement:
			child, err := unmarshalBlockElement(d, t)
			if err != nil {
				return err
			}
			h.Children = append(h.Children, child)
		}
	}
}

// ── CT_Ftr ────────────────────────────────────────────────────────────────────

// CT_Ftr is the root element of a footer part (w:ftr).
type CT_Ftr struct {
	Attrs    []xml.Attr
	Children []BlockElement
}

// MarshalXML encodes the footer root element.
func (f *CT_Ftr) MarshalXML(e *xml.Encoder, _ xml.StartElement) error {
	start := xml.StartElement{Name: ns.Qn("w:ftr"), Attr: f.Attrs}
	if err := e.EncodeToken(start); err != nil {
		return err
	}
	for _, child := range f.Children {
		if err := child.MarshalXML(e, xml.StartElement{}); err != nil {
			return err
		}
	}
	return e.EncodeToken(xml.EndElement{Name: ns.Qn("w:ftr")})
}

// UnmarshalXML reads a w:ftr element.
func (f *CT_Ftr) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	f.Attrs = f.Attrs[:0]
	f.Children = f.Children[:0]
	for _, a := range start.Attr {
		if a.Name.Space == "" && a.Name.Local == "xmlns" {
			continue
		}
		f.Attrs = append(f.Attrs, a)
	}
	for {
		tok, err := d.Token()
		if err != nil {
			return fmt.Errorf("CT_Ftr: %w", err)
		}
		switch t := tok.(type) {
		case xml.EndElement:
			return nil
		case xml.StartElement:
			child, err := unmarshalBlockElement(d, t)
			if err != nil {
				return err
			}
			f.Children = append(f.Children, child)
		}
	}
}

// unmarshalBlockElement dispatches a StartElement to the correct BlockElement type.
// It is used by both CT_Hdr and CT_Ftr (and mirrors the logic in CT_Body.UnmarshalXML).
func unmarshalBlockElement(d *xml.Decoder, t xml.StartElement) (BlockElement, error) {
	switch t.Name {
	case ns.Qn("w:p"):
		p := new(CT_P)
		if err := p.UnmarshalXML(d, t); err != nil {
			return nil, err
		}
		return p, nil
	case ns.Qn("w:tbl"):
		tbl := new(CT_Tbl)
		if err := tbl.UnmarshalXML(d, t); err != nil {
			return nil, err
		}
		return tbl, nil
	default:
		r := new(raw.RawElement) //nolint:exhaustruct_v5 // zero-value decode target; UnmarshalXML populates all fields
		if err := r.UnmarshalXML(d, t); err != nil {
			return nil, err
		}
		return &RawBlock{E: r}, nil
	}
}

// ── CT_HdrFtrRef ──────────────────────────────────────────────────────────────

// HdrFtrType is the w:type attribute value for a header/footer reference.
type HdrFtrType string

const (
	// HdrFtrDefault is the default (continuous) header/footer type.
	HdrFtrDefault HdrFtrType = "default"
	// HdrFtrFirst is the first-page header/footer type.
	HdrFtrFirst HdrFtrType = "first"
	// HdrFtrEven is the even-page header/footer type.
	HdrFtrEven HdrFtrType = "even"
)

// CT_HdrFtrRef represents a w:headerReference or w:footerReference element.
type CT_HdrFtrRef struct {
	Type  HdrFtrType
	RelID string // r:id
}

// ── CT_SectPr typed accessors ─────────────────────────────────────────────────

// PgSzW returns the page width in twips from w:pgSz @w:w, or nil.
func (s *CT_SectPr) PgSzW() *int64 {
	return rawGetInt64Attr(s.raw, ns.Qn("w:pgSz"), "w")
}

// PgSzH returns the page height in twips from w:pgSz @w:h, or nil.
func (s *CT_SectPr) PgSzH() *int64 {
	return rawGetInt64Attr(s.raw, ns.Qn("w:pgSz"), "h")
}

// SetPgSz sets the w:pgSz element with the given width and height in twips.
func (s *CT_SectPr) SetPgSz(w, h int64) {
	rawSetInt64Attr(&s.raw, ns.Qn("w:pgSz"), ns.Qn("w:w"), &w)
	rawSetInt64Attr(&s.raw, ns.Qn("w:pgSz"), ns.Qn("w:h"), &h)
}

// PgMarTop returns the top margin in twips, or nil.
func (s *CT_SectPr) PgMarTop() *int64 {
	return rawGetInt64Attr(s.raw, ns.Qn("w:pgMar"), "top")
}

// PgMarBottom returns the bottom margin in twips, or nil.
func (s *CT_SectPr) PgMarBottom() *int64 {
	return rawGetInt64Attr(s.raw, ns.Qn("w:pgMar"), "bottom")
}

// PgMarLeft returns the left margin in twips, or nil.
func (s *CT_SectPr) PgMarLeft() *int64 {
	return rawGetInt64Attr(s.raw, ns.Qn("w:pgMar"), "left")
}

// PgMarRight returns the right margin in twips, or nil.
func (s *CT_SectPr) PgMarRight() *int64 {
	return rawGetInt64Attr(s.raw, ns.Qn("w:pgMar"), "right")
}

// PgMarGutter returns the gutter (binding) margin in twips, or nil.
func (s *CT_SectPr) PgMarGutter() *int64 {
	return rawGetInt64Attr(s.raw, ns.Qn("w:pgMar"), "gutter")
}

// maxTextColumns is the most text columns Word lets a section have.
const maxTextColumns = 45

// TextColumns describes the section's text columns (w:cols): their number
// (1 when absent, at most maxTextColumns), the space between equal columns
// (720 twips when not given), and, for unequal columns, each w:col's width
// (nil otherwise).
func (s *CT_SectPr) TextColumns() (num int, space int64, widths []int64) {
	num, space = 1, 720
	for _, re := range s.raw {
		if re.QName != ns.Qn("w:cols") {
			continue
		}
		if p := parseInt64Ptr(attrNS(re.Attrs, ns.W, "num")); p != nil {
			// Word allows at most 45 text columns; clamp a larger count
			// (only a broken or hostile document has one).
			switch v := *p; {
			case v >= maxTextColumns:
				num = maxTextColumns
			// The int32 range check is implied by the case above, but it is
			// the bound CodeQL's integer-conversion query recognises.
			case v > 1 && v <= math.MaxInt32 && v >= math.MinInt32:
				num = int(int32(v))
			}
		}
		if v := parseInt64Ptr(attrNS(re.Attrs, ns.W, "space")); v != nil && *v >= 0 {
			space = *v
		}
		for _, c := range rawKids(re) {
			if c.QName == ns.Qn("w:col") {
				if w := parseInt64Ptr(attrNS(c.Attrs, ns.W, "w")); w != nil {
					widths = append(widths, *w)
				}
			}
		}
	}
	return num, space, widths
}

// SetPgMargins sets all margins on w:pgMar in twips.
//
// The schema requires w:header, w:footer and w:gutter on w:pgMar as well;
// any of them missing is filled from DefaultSectPr.
func (s *CT_SectPr) SetPgMargins(top, right, bottom, left int64) {
	defMar := rawFindChild(DefaultSectPr().raw, ns.Qn("w:pgMar"))
	for _, local := range []string{"header", "footer", "gutter"} {
		if rawGetInt64Attr(s.raw, ns.Qn("w:pgMar"), local) == nil {
			rawSetAttrOnElement(&s.raw, ns.Qn("w:pgMar"), ns.Qn("w:"+local), wAttr(defMar.Attrs, local))
		}
	}
	rawSetInt64Attr(&s.raw, ns.Qn("w:pgMar"), ns.Qn("w:top"), &top)
	rawSetInt64Attr(&s.raw, ns.Qn("w:pgMar"), ns.Qn("w:right"), &right)
	rawSetInt64Attr(&s.raw, ns.Qn("w:pgMar"), ns.Qn("w:bottom"), &bottom)
	rawSetInt64Attr(&s.raw, ns.Qn("w:pgMar"), ns.Qn("w:left"), &left)
}

// TitlePg returns true if the first-page header/footer is enabled (w:titlePg).
func (s *CT_SectPr) TitlePg() bool {
	b := rawGetOnOff(s.raw, ns.Qn("w:titlePg"))
	return b != nil && *b
}

// SetTitlePg enables or disables the first-page header/footer (w:titlePg).
func (s *CT_SectPr) SetTitlePg(enable bool) {
	if enable {
		t := true
		rawSetOnOff(&s.raw, ns.Qn("w:titlePg"), &t)
	} else {
		rawRemoveChild(&s.raw, ns.Qn("w:titlePg"))
	}
}

// HeaderRefs returns all w:headerReference elements in this sectPr.
func (s *CT_SectPr) HeaderRefs() []CT_HdrFtrRef {
	return hdrFtrRefs(s.raw, ns.Qn("w:headerReference"))
}

// FooterRefs returns all w:footerReference elements in this sectPr.
func (s *CT_SectPr) FooterRefs() []CT_HdrFtrRef {
	return hdrFtrRefs(s.raw, ns.Qn("w:footerReference"))
}

// AddHeaderRef appends a w:headerReference element.
func (s *CT_SectPr) AddHeaderRef(typ HdrFtrType, relID string) {
	s.insertHdrFtrRef(buildHdrFtrRef(ns.Qn("w:headerReference"), typ, relID))
}

// AddFooterRef appends a w:footerReference element.
func (s *CT_SectPr) AddFooterRef(typ HdrFtrType, relID string) {
	s.insertHdrFtrRef(buildHdrFtrRef(ns.Qn("w:footerReference"), typ, relID))
}

// insertHdrFtrRef places ref after the section's existing header/footer
// references, or first when there are none. The schema requires the
// references to lead w:sectPr, ahead of w:pgSz, w:pgMar and everything else.
func (s *CT_SectPr) insertHdrFtrRef(ref *raw.RawElement) {
	at := 0
	for i, c := range s.raw {
		if c.QName == ns.Qn("w:headerReference") || c.QName == ns.Qn("w:footerReference") {
			at = i + 1
		}
	}
	s.raw = append(s.raw, nil)
	copy(s.raw[at+1:], s.raw[at:])
	s.raw[at] = ref
}

// RemoveHeaderRef removes any existing w:headerReference with the given type.
func (s *CT_SectPr) RemoveHeaderRef(typ HdrFtrType) {
	removeHdrFtrRef(&s.raw, ns.Qn("w:headerReference"), typ)
}

// RemoveFooterRef removes any existing w:footerReference with the given type.
func (s *CT_SectPr) RemoveFooterRef(typ HdrFtrType) {
	removeHdrFtrRef(&s.raw, ns.Qn("w:footerReference"), typ)
}

// SetHdrFtrRef makes relID the section's only header reference of type typ
// (footer reference when footer is set): every reference of that kind and
// type goes (one without w:type counts as the default type), and the new one
// is placed with the other references, ahead of the rest of the section
// properties.
func (s *CT_SectPr) SetHdrFtrRef(footer bool, typ HdrFtrType, relID string) {
	s.RemoveHdrFtrRefs(footer, typ)
	name := ns.Qn("w:headerReference")
	if footer {
		name = ns.Qn("w:footerReference")
	}
	s.insertHdrFtrRef(buildHdrFtrRef(name, typ, relID))
}

// RemoveHdrFtrRefs removes every header reference of type typ (footer
// reference when footer is set); one without w:type counts as the default
// type.
func (s *CT_SectPr) RemoveHdrFtrRefs(footer bool, typ HdrFtrType) {
	name := ns.Qn("w:headerReference")
	if footer {
		name = ns.Qn("w:footerReference")
	}
	s.raw = slices.DeleteFunc(s.raw, func(c *raw.RawElement) bool {
		return c.QName == name && refType(c) == typ
	})
}

// HdrFtrRefIDs returns the relationship ids (r:id) of the header and footer
// references blocks hold at any depth: in the section breaks of top-level
// paragraphs, and in raw content too. Each id is listed once, in the order
// found. It reads the marshalled token stream, the one CloneFixup rewrites.
func HdrFtrRefIDs(blocks []BlockElement) (headers, footers []string, err error) {
	seen := map[[2]string]bool{}
	for _, b := range blocks {
		var buf bytes.Buffer
		enc := xml.NewEncoder(&buf)
		if err := b.MarshalXML(enc, xml.StartElement{}); err != nil {
			return nil, nil, fmt.Errorf("wml: header references: %w", err)
		}
		if err := enc.Flush(); err != nil {
			return nil, nil, fmt.Errorf("wml: header references: %w", err)
		}
		dec := xml.NewDecoder(bytes.NewReader(buf.Bytes()))
		for {
			tok, err := dec.Token()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, nil, fmt.Errorf("wml: header references: %w", err)
			}
			se, ok := tok.(xml.StartElement)
			if !ok || (se.Name != ns.Qn("w:headerReference") && se.Name != ns.Qn("w:footerReference")) {
				continue
			}
			id := attrNS(se.Attr, ns.R, "id")
			k := [2]string{se.Name.Local, id}
			if id == "" || seen[k] {
				continue
			}
			seen[k] = true
			if se.Name.Local == "headerReference" {
				headers = append(headers, id)
			} else {
				footers = append(footers, id)
			}
		}
	}
	return headers, footers, nil
}

// StartType returns how the section starts (w:type/@w:val): "nextPage"
// when it says nothing, as the schema defines.
func (s *CT_SectPr) StartType() string {
	if t := rawFindChild(s.raw, ns.Qn("w:type")); t != nil {
		if v := attrNS(t.Attrs, ns.W, "val"); v != "" {
			return v
		}
	}
	return "nextPage"
}

// refType returns the w:type of a header or footer reference; a reference
// without one is of the default type.
func refType(r *raw.RawElement) HdrFtrType {
	if v := attrNS(r.Attrs, ns.W, "type"); v != "" {
		return HdrFtrType(v)
	}
	return HdrFtrDefault
}

// RemoveRevision removes the section's tracked property change
// (w:sectPrChange), whose id belongs to the document it came from: a copy of
// the section properties placed elsewhere must not carry it.
func (s *CT_SectPr) RemoveRevision() {
	rawRemoveAll(&s.raw, ns.Qn("w:sectPrChange"))
}

// RemovePageNumberRestart removes w:pgNumType/@w:start, so the section's
// page numbers continue from the section before it instead of restarting.
func (s *CT_SectPr) RemovePageNumberRestart() {
	pg := rawFindChild(s.raw, ns.Qn("w:pgNumType"))
	if pg == nil {
		return
	}
	kept := pg.Attrs[:0]
	for _, a := range pg.Attrs {
		if a.Name.Local == "start" && (a.Name.Space == ns.W || a.Name.Space == "") {
			continue
		}
		kept = append(kept, a)
	}
	pg.Attrs = kept
}

// hdrFtrRefs extracts all header/footer references of the given element QName.
func hdrFtrRefs(children []*raw.RawElement, qname xml.Name) []CT_HdrFtrRef {
	var out []CT_HdrFtrRef
	for _, r := range children {
		if r.QName != qname {
			continue
		}
		ref := CT_HdrFtrRef{ //nolint:exhaustruct_v5 // Type and RelID populated below; missing fields are zero
			Type:  HdrFtrDefault,
			RelID: "",
		}
		for _, a := range r.Attrs {
			switch a.Name.Local {
			case "type":
				ref.Type = HdrFtrType(a.Value)
			case "id":
				ref.RelID = a.Value
			}
		}
		out = append(out, ref)
	}
	return out
}

// buildHdrFtrRef creates a raw element for a header or footer reference.
func buildHdrFtrRef(qname xml.Name, typ HdrFtrType, relID string) *raw.RawElement {
	el := new(raw.RawElement) //nolint:exhaustruct_v5 // populated immediately below
	el.QName = qname
	el.Attrs = []xml.Attr{
		{Name: ns.Qn("w:type"), Value: string(typ)},
		{Name: xml.Name{Space: "http://schemas.openxmlformats.org/officeDocument/2006/relationships", Local: "id"}, Value: relID},
	}
	return el
}

// removeHdrFtrRef removes the first reference of the given type from the raw slice.
func removeHdrFtrRef(children *[]*raw.RawElement, qname xml.Name, typ HdrFtrType) {
	for i, r := range *children {
		if r.QName != qname {
			continue
		}
		for _, a := range r.Attrs {
			if a.Name.Local == "type" && HdrFtrType(a.Value) == typ {
				*children = append((*children)[:i], (*children)[i+1:]...)
				return
			}
		}
	}
}

func init() {
	registry.Register(ns.Qn("w:hdr"), func() registry.Element { return new(CT_Hdr) })
	registry.Register(ns.Qn("w:ftr"), func() registry.Element { return new(CT_Ftr) })
}
