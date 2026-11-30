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
// document.
//
// Footnotes and endnotes are typed parts, parsed on first use (see
// notesState). Comments stay bytes: this package scans them for ids and
// removes whole comments, but does not model their content.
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
	if i := notesIndex(kind); i >= 0 && p.notes[i] != nil {
		return p.notes[i].path // a part created by EnsureFootnotesPart has no bytes until Save
	}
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
// (drawing ids, bookmarks, data bindings, references) to scan: the typed
// notes through wml.ScanBlocks, the parts kept as bytes (comments, and a
// notes part that does not parse) as a token stream. A part that is not
// well-formed contributes what was read before the error.
func (p *Package) ScanNotes(scan *wml.IDScan) {
	for _, kind := range []NoteKind{Footnotes, Endnotes} {
		for _, n := range p.NoteList(kind) {
			wml.ScanBlocks(n.Children, scan)
		}
	}
	p.ScanUnparsed(scan)
}

// ScanUnparsed adds the ids held in the parts kept as bytes (the comments
// part, and a footnotes or endnotes part that does not parse) to scan,
// annotation ids and move names included (wml.ScanPart). Typed notes are
// not scanned: callers that see them as stories scan them there.
func (p *Package) ScanUnparsed(scan *wml.IDScan) {
	for _, kind := range noteKinds {
		if path := p.unparsedPath(kind); path != "" {
			_ = wml.ScanPart(p.pkg.Part(path), scan) // partial results are kept
		}
	}
}

// unparsedPath returns the path of the part of the given kind when it is
// kept as bytes (comments always, notes when they do not parse), else "".
func (p *Package) unparsedPath(kind NoteKind) string {
	if kind != Comments {
		if st := p.loadNotes(kind); st == nil || !st.broken {
			return ""
		}
	}
	return p.NotePath(kind)
}

// RemoveNotes deletes the notes (or comments) of the given kind whose w:id
// is in ids from their part, and returns the typed notes it removed.
// Separator notes and continuation notices are never removed.
//
// Typed notes are removed from the tree, and the part is written on Save.
// The comments part, and a notes part kept as bytes because it does not
// parse, are edited in place: only the bytes of the removed elements change.
// Nothing happens when the part is missing or not well-formed: a note left
// without a reference is harmless, a broken part is not.
//
// A removed comment also loses its entries in the Word 2012+ comment parts
// (see removeCommentExtras).
func (p *Package) RemoveNotes(kind NoteKind, ids map[int64]bool) []*wml.CT_FtnEdn {
	if len(ids) == 0 {
		return nil
	}
	if kind != Comments {
		if p.NoteList(kind) != nil {
			return p.removeTypedNotes(kind, ids)
		}
	}
	path := p.NotePath(kind)
	if path == "" {
		return nil
	}
	p.spliceNotes(kind, path, ids)
	return nil
}

// spliceNotes cuts the notes or comments whose id is in ids out of the
// bytes of the part at path.
func (p *Package) spliceNotes(kind NoteKind, path string, ids map[int64]bool) {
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
