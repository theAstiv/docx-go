package parts

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/theAstiv/docx-go/internal/opc"
	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// NoteKind names one of the parts that hold notes or comments for the main
// document. This package keeps them as bytes: it scans them for ids and
// removes whole notes, but does not model their content.
type NoteKind int

// Note kinds.
const (
	Footnotes NoteKind = iota
	Endnotes
	Comments
)

// noteKinds lists every NoteKind, in story order.
var noteKinds = []NoteKind{Footnotes, Endnotes, Comments}

// relType returns the relationship type the main document names the part by.
func (k NoteKind) relType() string {
	switch k {
	case Endnotes:
		return opc.RelTypeEndnotes
	case Comments:
		return opc.RelTypeComments
	}
	return opc.RelTypeFootnotes
}

// child returns the name of the part's note elements (the root's children).
func (k NoteKind) child() xml.Name {
	switch k {
	case Endnotes:
		return ns.Qn("w:endnote")
	case Comments:
		return ns.Qn("w:comment")
	}
	return ns.Qn("w:footnote")
}

// NotePath returns the stored path of the part of the given kind that the
// main document's relationships name, or "" when there is none.
func (p *Package) NotePath(kind NoteKind) string {
	return p.docRelPath(kind.relType())
}

// docRelPath returns the stored path of the first part of type relType
// that the main document's relationships name, or "" when there is none.
func (p *Package) docRelPath(relType string) string {
	if p.docPath == "" {
		return ""
	}
	for _, r := range p.pkg.Rels(p.docPath).ByType(relType) {
		if name, ok := p.findTarget(p.docPath, r); ok {
			return name
		}
	}
	return ""
}

// ScanNotes adds the ids held in the footnotes, endnotes and comments parts
// (drawing ids, bookmarks, data bindings, references) to scan. A part that
// is not well-formed contributes what was read before the error.
func (p *Package) ScanNotes(scan *wml.IDScan) {
	for _, kind := range noteKinds {
		if path := p.NotePath(kind); path != "" {
			_ = wml.ScanPart(p.pkg.Part(path), scan) // partial results are kept
		}
	}
}

// RemoveNotes deletes the notes (or comments) of the given kind whose w:id
// is in ids from their part. Only the bytes of the removed elements change;
// the rest of the part is kept as it was. It does nothing when the part is
// missing or not well-formed: a note left without a reference is harmless,
// a broken part is not.
//
// A removed comment also loses its entries in the Word 2012+ comment parts
// (see removeCommentExtras).
func (p *Package) RemoveNotes(kind NoteKind, ids map[int64]bool) {
	if len(ids) == 0 {
		return
	}
	path := p.NotePath(kind)
	if path == "" {
		return
	}
	data := p.pkg.Part(path)
	child := kind.child()
	cuts, err := rootChildEdits(data, func(t xml.StartElement) (bool, xml.Name) {
		id, ok := noteID(t.Attr)
		return ok && t.Name == child && ids[id], xml.Name{}
	})
	if err != nil || len(cuts) == 0 {
		return
	}
	var gone map[string]bool
	if kind == Comments {
		if gone, err = commentParaIDs(data, ids); err != nil {
			return
		}
	}
	p.pkg.SetPart(path, splice(data, cuts))
	if len(gone) > 0 {
		p.removeCommentExtras(gone)
	}
}

// rootChildEdits returns the byte ranges [start, end) to cut from data,
// in order. For each child of the root element, edit reports whether to
// cut the whole child (drop), or else which attribute of its start tag to
// cut (attr; the zero Name for none). An attribute is cut only when the
// start tag holds exactly one attribute with that local name.
func rootChildEdits(data []byte, edit func(xml.StartElement) (drop bool, attr xml.Name)) ([][2]int, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	var cuts [][2]int
	depth := 0
	for {
		start := d.InputOffset()
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return cuts, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if depth != 1 {
				depth++
				continue
			}
			drop, attr := edit(t)
			if drop {
				if err := d.Skip(); err != nil {
					return nil, err
				}
			}
			end := d.InputOffset()
			if start < 0 || end < start || end > int64(len(data)) {
				return nil, errors.New("element offsets outside the part")
			}
			if drop {
				cuts = append(cuts, [2]int{int(start), int(end)})
				continue
			}
			if attr.Local != "" {
				if c, ok := attrSpan(data[start:end], t, attr); ok {
					cuts = append(cuts, [2]int{int(start) + c[0], int(start) + c[1]})
				}
			}
			depth++
		case xml.EndElement:
			depth--
		}
	}
}

// attrSpan returns the range of attribute attr, with the white space before
// it, in tag (the bytes of start element t). It reports false unless t has
// exactly one attribute named attr and tag exactly one attribute with that
// local name, so a prefix it cannot resolve never makes it cut the wrong
// attribute.
func attrSpan(tag []byte, t xml.StartElement, attr xml.Name) ([2]int, bool) {
	same, local := 0, 0
	for _, a := range t.Attr {
		if a.Name.Local == attr.Local {
			local++
			if a.Name.Space == attr.Space {
				same++
			}
		}
	}
	if same != 1 || local != 1 {
		return [2]int{}, false
	}
	re := regexp.MustCompile(`\s+(?:[A-Za-z_][-.\w]*:)?` + regexp.QuoteMeta(attr.Local) + `\s*=\s*(?:"[^"]*"|'[^']*')`)
	m := re.FindAllIndex(tag, 2)
	if len(m) != 1 {
		return [2]int{}, false
	}
	return [2]int{m[0][0], m[0][1]}, true
}

// splice returns data without the byte ranges in cuts (ordered, disjoint).
func splice(data []byte, cuts [][2]int) []byte {
	out := make([]byte, 0, len(data))
	last := 0
	for _, c := range cuts {
		out = append(out, data[last:c[0]]...)
		last = c[1]
	}
	return append(out, data[last:]...)
}

// noteID returns a note's w:id and whether it has a numeric one.
func noteID(attrs []xml.Attr) (int64, bool) {
	for _, a := range attrs {
		if a.Name.Local == "id" && (a.Name.Space == ns.W || a.Name.Space == "") {
			n, err := strconv.ParseInt(strings.TrimSpace(a.Value), 10, 64)
			return n, err == nil
		}
	}
	return 0, false
}
