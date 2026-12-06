package wml

import (
	"encoding/xml"
	"fmt"
	"strconv"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/raw"
	"github.com/theAstiv/docx-go/internal/oxml/registry"
)

// CT_FtnEdnRef is a w:footnoteReference or w:endnoteReference: run content
// marking where a note is referenced. One Go type serves both, as one schema
// type does; Endnote records which element it is. ExtraAttrs holds the
// attributes other than w:id (w:customMarkFollows) as written.
type CT_FtnEdnRef struct {
	Endnote    bool
	ID         int64
	ExtraAttrs []xml.Attr
}

func (*CT_FtnEdnRef) isRunContent() {}

// kind returns the reference's mark kind.
func (r *CT_FtnEdnRef) kind() MarkKind {
	if r.Endnote {
		return MarkEndnoteRef
	}
	return MarkFootnoteRef
}

func noteRefName(endnote bool) xml.Name {
	if endnote {
		return ns.Qn("w:endnoteReference")
	}
	return ns.Qn("w:footnoteReference")
}

// MarshalXML emits the reference element.
func (r *CT_FtnEdnRef) MarshalXML(e *xml.Encoder, start xml.StartElement) error {
	start.Name = noteRefName(r.Endnote)
	start.Attr = append(start.Attr, xml.Attr{Name: ns.Qn("w:id"), Value: strconv.FormatInt(r.ID, 10)})
	start.Attr = append(start.Attr, r.ExtraAttrs...)
	if err := e.EncodeToken(start); err != nil {
		return fmt.Errorf("wml: CT_FtnEdnRef: %w", err)
	}
	if err := e.EncodeToken(xml.EndElement{Name: start.Name}); err != nil {
		return fmt.Errorf("wml: CT_FtnEdnRef: %w", err)
	}
	return nil
}

// UnmarshalXML reads a reference element. A reference without a numeric
// w:id, or with content, is an error; CT_R keeps such an element raw
// instead (refFromRaw).
func (r *CT_FtnEdnRef) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	re := new(raw.RawElement)
	if err := re.UnmarshalXML(d, start); err != nil {
		return fmt.Errorf("wml: CT_FtnEdnRef: %w", err)
	}
	ref := refFromRaw(re)
	if ref == nil {
		return fmt.Errorf("wml: CT_FtnEdnRef: %s without a numeric w:id, or with content", start.Name.Local)
	}
	*r = *ref
	return nil
}

// refFromRaw returns the typed reference for a w:footnoteReference or
// w:endnoteReference read as a raw element, or nil when it cannot be typed
// without loss: another element, a missing or non-numeric w:id, or any
// content.
func refFromRaw(re *raw.RawElement) *CT_FtnEdnRef {
	if re == nil || len(re.Children) > 0 {
		return nil
	}
	var endnote bool
	switch re.QName {
	case ns.Qn("w:footnoteReference"):
	case ns.Qn("w:endnoteReference"):
		endnote = true
	default:
		return nil
	}
	ref := &CT_FtnEdnRef{Endnote: endnote, ID: 0, ExtraAttrs: nil}
	found := false
	for _, a := range re.Attrs {
		if isNSDecl(a) {
			continue
		}
		if a.Name.Local == "id" && (a.Name.Space == ns.W || a.Name.Space == "") && !found {
			n, err := strconv.ParseInt(a.Value, 10, 64)
			if err != nil || strconv.FormatInt(n, 10) != a.Value {
				return nil // keep the source spelling: raw
			}
			ref.ID, found = n, true
			continue
		}
		ref.ExtraAttrs = append(ref.ExtraAttrs, a)
	}
	if !found {
		return nil
	}
	return ref
}

// NewNoteRefMark returns the w:footnoteRef (or w:endnoteRef) run content
// that shows a note's number inside the note itself.
func NewNoteRefMark(endnote bool) RunContentElement {
	re := new(raw.RawElement)
	re.QName = ns.Qn("w:footnoteRef")
	if endnote {
		re.QName = ns.Qn("w:endnoteRef")
	}
	return &RawRunContent{E: re}
}

func init() {
	registry.Register(ns.Qn("w:footnoteReference"), func() registry.Element { return &CT_FtnEdnRef{Endnote: false, ID: 0, ExtraAttrs: nil} })
	registry.Register(ns.Qn("w:endnoteReference"), func() registry.Element { return &CT_FtnEdnRef{Endnote: true, ID: 0, ExtraAttrs: nil} })
}
