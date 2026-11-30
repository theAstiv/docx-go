package wml

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/raw"
	"github.com/theAstiv/docx-go/internal/oxml/registry"
)

// Footnotes and endnotes: the w:footnotes / w:endnotes part roots, the notes
// they hold (CT_FtnEdn) and the references to them in the text
// (CT_FtnEdnRef). One Go type serves both kinds of each, as one schema type
// does; the Endnote field records which element it is.

// Note types (w:type, ST_FtnEdn). A normal note has no w:type.
const (
	NoteTypeNormal                = "normal"
	NoteTypeSeparator             = "separator"
	NoteTypeContinuationSeparator = "continuationSeparator"
	NoteTypeContinuationNotice    = "continuationNotice"
)

// ── CT_FtnEdnRef ─────────────────────────────────────────────────────────────

// CT_FtnEdnRef is a w:footnoteReference or w:endnoteReference: run content
// marking where a note is referenced. ExtraAttrs holds the attributes other
// than w:id (w:customMarkFollows) as written.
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

// ── CT_FtnEdn ───────────────────────────────────────────────────────────────

// CT_FtnEdn is one w:footnote or w:endnote: its type (separator notes and
// continuation notices keep theirs; "" is a normal note), its id and its
// block content. ExtraAttrs holds the other attributes as written.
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

// ── CT_Footnotes / CT_Endnotes ──────────────────────────────────────────────

// CT_Footnotes is the root element of a footnotes part (w:footnotes).
// Attrs keeps the root's namespace declarations for nsfix, as CT_Document's
// do. Children other than w:footnote (the schema allows none) are kept in
// Extras and written after the notes.
type CT_Footnotes struct {
	Attrs  []xml.Attr
	Notes  []*CT_FtnEdn
	Extras []*raw.RawElement
}

// CT_Endnotes is the root element of an endnotes part (w:endnotes), laid
// out as CT_Footnotes.
type CT_Endnotes struct {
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

// ── w:footnotePr / w:endnotePr in settings ──────────────────────────────────

// EnsureNotePr makes sure the settings hold w:footnotePr (w:endnotePr when
// endnote is set). A new one lists the separator notes by id (sepIDs), as
// Word writes it, and goes in its xs:sequence position: after
// w:hdrShapeDefaults (and w:footnotePr), before w:compat and the rest. An
// existing one is left as it is.
func (s *CT_Settings) EnsureNotePr(endnote bool, sepIDs ...int64) {
	name, child := ns.Qn("w:footnotePr"), ns.Qn("w:footnote")
	before := map[xml.Name]bool{ns.Qn("w:hdrShapeDefaults"): true}
	if endnote {
		name, child = ns.Qn("w:endnotePr"), ns.Qn("w:endnote")
		before[ns.Qn("w:footnotePr")] = true
	}
	if rawFindChild(s.raw, name) != nil {
		return
	}
	re := new(raw.RawElement)
	re.QName = name
	for _, id := range sepIDs {
		k := new(raw.RawElement)
		k.QName = child
		k.Attrs = []xml.Attr{{Name: ns.Qn("w:id"), Value: strconv.FormatInt(id, 10)}}
		re.Children = append(re.Children, k)
	}
	for i, c := range s.raw {
		if settingsAfterUpdateFields[c.QName] && !before[c.QName] {
			s.raw = append(s.raw, nil)
			copy(s.raw[i+1:], s.raw[i:])
			s.raw[i] = re
			return
		}
	}
	s.raw = append(s.raw, re)
}

// NotePrIDs returns the ids w:footnotePr (w:endnotePr) in the settings
// lists, the special notes; nil when it lists none.
func (s *CT_Settings) NotePrIDs(endnote bool) []int64 {
	name, child := ns.Qn("w:footnotePr"), ns.Qn("w:footnote")
	if endnote {
		name, child = ns.Qn("w:endnotePr"), ns.Qn("w:endnote")
	}
	pr := rawFindChild(s.raw, name)
	if pr == nil {
		return nil
	}
	var out []int64
	for _, k := range rawKids(pr) {
		if k.QName == child {
			if v := parseInt64Ptr(strings.TrimSpace(attrNS(k.Attrs, ns.W, "id"))); v != nil {
				out = append(out, *v)
			}
		}
	}
	return out
}

func init() {
	registry.Register(ns.Qn("w:footnotes"), func() registry.Element { return new(CT_Footnotes) })
	registry.Register(ns.Qn("w:endnotes"), func() registry.Element { return new(CT_Endnotes) })
	registry.Register(ns.Qn("w:footnote"), func() registry.Element {
		return &CT_FtnEdn{Endnote: false, Type: "", ID: 0, ExtraAttrs: nil, Children: nil}
	})
	registry.Register(ns.Qn("w:endnote"), func() registry.Element {
		return &CT_FtnEdn{Endnote: true, Type: "", ID: 0, ExtraAttrs: nil, Children: nil}
	})
	registry.Register(ns.Qn("w:footnoteReference"), func() registry.Element { return &CT_FtnEdnRef{Endnote: false, ID: 0, ExtraAttrs: nil} })
	registry.Register(ns.Qn("w:endnoteReference"), func() registry.Element { return &CT_FtnEdnRef{Endnote: true, ID: 0, ExtraAttrs: nil} })
}
