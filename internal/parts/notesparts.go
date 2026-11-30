package parts

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"slices"

	"github.com/theAstiv/docx-go/internal/nsfix"
	"github.com/theAstiv/docx-go/internal/opc"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

const (
	// ContentTypeFootnotes is the MIME type for word/footnotes.xml.
	ContentTypeFootnotes = "application/vnd.openxmlformats-officedocument.wordprocessingml.footnotes+xml"
	// ContentTypeEndnotes is the MIME type for word/endnotes.xml.
	ContentTypeEndnotes = "application/vnd.openxmlformats-officedocument.wordprocessingml.endnotes+xml"
)

// The separator notes a new notes part starts with, by id, as Word writes
// them: the separator line and the continuation separator line.
const (
	sepNoteID     = -1
	contSepNoteID = 0
)

// notesState is a parsed footnotes or endnotes part.
//
// Like the core properties (C7), notes parts are parsed on first use and
// written back only when something asked to edit them (EditNotes,
// EnsureFootnotesPart, RemoveNotes) and their content changed (saveNotes):
// a document whose notes are only read, only scanned for ids, or handed out
// but left as they were keeps the parts byte-identical. A part that does
// not parse (or whose root is not w:footnotes / w:endnotes) is kept as bytes,
// as all notes were before v0.6.0: it is scanned and edited at the byte level
// and never written over.
type notesState struct {
	path   string
	root   noteRoot          // nil when broken
	notes  *[]*wml.CT_FtnEdn // the root's notes; nil when broken
	broken bool
	dirty  bool
}

// noteRoot is the root element of a notes part (wml.CT_Footnotes or
// wml.CT_Endnotes).
type noteRoot interface {
	MarshalXML(e *xml.Encoder, start xml.StartElement) error
}

// rootAttrs returns the attributes of the part's root element (its
// namespace declarations), or nil when the part is broken.
func (st *notesState) rootAttrs() *[]xml.Attr {
	switch r := st.root.(type) {
	case *wml.CT_Footnotes:
		return &r.Attrs
	case *wml.CT_Endnotes:
		return &r.Attrs
	}
	return nil
}

// notesIndex returns the slot of kind in Package.notes, or -1 for comments.
func notesIndex(kind NoteKind) int {
	switch kind {
	case Footnotes:
		return 0
	case Endnotes:
		return 1
	}
	return -1
}

// role names the typed role of a notes part of kind (roles.go).
func (k NoteKind) role() string {
	if k == Endnotes {
		return "endnotes"
	}
	return "footnotes"
}

// contentType returns the content type of a notes part of kind.
func (k NoteKind) contentType() string {
	if k == Endnotes {
		return ContentTypeEndnotes
	}
	return ContentTypeFootnotes
}

// loadNotes returns the state of the notes part of kind, parsing it on
// first use; nil when the package has none (or kind is Comments).
func (p *Package) loadNotes(kind NoteKind) *notesState {
	i := notesIndex(kind)
	if i < 0 {
		return nil
	}
	if st := p.notes[i]; st != nil {
		return st
	}
	path := p.NotePath(kind)
	if path == "" {
		return nil
	}
	st := &notesState{path: path, root: nil, notes: nil, broken: false, dirty: false}
	if root, notes, err := parseNotes(p.pkg.Part(path), kind == Endnotes); err != nil {
		st.broken = true
	} else {
		st.root, st.notes = root, notes
	}
	p.notes[i] = st
	return st
}

// parseNotes parses a footnotes (or endnotes) part.
func parseNotes(data []byte, endnote bool) (noteRoot, *[]*wml.CT_FtnEdn, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	start, err := opc.RootElement(dec)
	if err != nil {
		return nil, nil, fmt.Errorf("parts: notes: %w", err)
	}
	if endnote {
		if err := checkRoot(start, "endnotes"); err != nil {
			return nil, nil, fmt.Errorf("parts: endnotes: %w", err)
		}
		ct := new(wml.CT_Endnotes)
		if err := ct.UnmarshalXML(dec, start); err != nil {
			return nil, nil, fmt.Errorf("parts: endnotes: %w", err)
		}
		return ct, &ct.Notes, nil
	}
	if err := checkRoot(start, "footnotes"); err != nil {
		return nil, nil, fmt.Errorf("parts: footnotes: %w", err)
	}
	ct := new(wml.CT_Footnotes)
	if err := ct.UnmarshalXML(dec, start); err != nil {
		return nil, nil, fmt.Errorf("parts: footnotes: %w", err)
	}
	return ct, &ct.Notes, nil
}

// NoteList returns the notes of the footnotes (or endnotes) part for
// reading, separator notes included, or nil when there is no such part or
// it does not parse. Changes made through the result are not saved unless
// the part is also asked for with EditNotes.
func (p *Package) NoteList(kind NoteKind) []*wml.CT_FtnEdn {
	if st := p.loadNotes(kind); st != nil && !st.broken {
		return *st.notes
	}
	return nil
}

// EditNotes returns the notes of the footnotes (or endnotes) part for
// modification and marks the part to be written on Save. It returns nil
// when there is no such part or it does not parse.
func (p *Package) EditNotes(kind NoteKind) *[]*wml.CT_FtnEdn {
	st := p.loadNotes(kind)
	if st == nil || st.broken {
		return nil
	}
	st.dirty = true
	return st.notes
}

// EditedNotes returns the notes of the parts of kind that EditNotes (or a
// creator) handed out, nil when the part is not being edited. It parses
// nothing: only an edited part can hold content callers hold proxies for.
func (p *Package) EditedNotes(kind NoteKind) *[]*wml.CT_FtnEdn {
	i := notesIndex(kind)
	if i < 0 {
		return nil
	}
	if st := p.notes[i]; st != nil && st.dirty && !st.broken {
		return st.notes
	}
	return nil
}

// EnsureFootnotesPart returns the footnotes for modification, creating the
// part when the package has none: a footnotes part holding the separator
// and continuation separator notes (ids -1 and 0), its content-type
// override, the main document's relationship to it, and w:footnotePr in the
// settings naming the two notes, as Word writes them. It returns nil when
// the package has a footnotes part that does not parse: that part is kept
// as it is, and a second one would leave its notes without a relationship.
func (p *Package) EnsureFootnotesPart() *[]*wml.CT_FtnEdn {
	return p.ensureNotes(Footnotes)
}

// EnsureEndnotesPart is EnsureFootnotesPart for endnotes.
func (p *Package) EnsureEndnotesPart() *[]*wml.CT_FtnEdn {
	return p.ensureNotes(Endnotes)
}

func (p *Package) ensureNotes(kind NoteKind) *[]*wml.CT_FtnEdn {
	if st := p.loadNotes(kind); st != nil {
		if st.broken {
			return nil
		}
		st.dirty = true
		return st.notes
	}
	endnote := kind == Endnotes
	st := &notesState{path: "", root: nil, notes: nil, broken: false, dirty: true}
	seps := []*wml.CT_FtnEdn{
		wml.NewSeparatorNote(endnote, wml.NoteTypeSeparator, sepNoteID),
		wml.NewSeparatorNote(endnote, wml.NoteTypeContinuationSeparator, contSepNoteID),
	}
	base := "footnotes.xml"
	if endnote {
		base = "endnotes.xml"
		ct := new(wml.CT_Endnotes)
		ct.Notes = seps
		st.root, st.notes = ct, &ct.Notes
	} else {
		ct := new(wml.CT_Footnotes)
		ct.Notes = seps
		st.root, st.notes = ct, &ct.Notes
	}
	st.path = p.attach(kind.relType(), base, kind.contentType())
	p.notes[notesIndex(kind)] = st
	p.EnsureSettingsPart().CT().EnsureNotePr(endnote, sepNoteID, contSepNoteID)
	return st.notes
}

// removeTypedNotes removes the normal notes of kind whose id is in ids and
// returns them; the part is marked for saving only when one was removed.
func (p *Package) removeTypedNotes(kind NoteKind, ids map[int64]bool) []*wml.CT_FtnEdn {
	gone := func(n *wml.CT_FtnEdn) bool { return n.IsNormal() && ids[n.ID] }
	if !slices.ContainsFunc(p.NoteList(kind), gone) {
		return nil
	}
	notes := p.EditNotes(kind)
	var removed []*wml.CT_FtnEdn
	*notes = slices.DeleteFunc(*notes, func(n *wml.CT_FtnEdn) bool {
		if gone(n) {
			removed = append(removed, n)
			return true
		}
		return false
	})
	return removed
}

// notesPaths returns the paths of the notes parts parsed or created so far,
// which taken must see before they are saved.
func (p *Package) notesPaths() []string {
	var out []string
	for _, st := range p.notes {
		if st != nil && st.path != "" {
			out = append(out, st.path)
		}
	}
	return out
}

// saveNotes writes the edited notes parts into the package bytes. A part
// whose content did not change (it marshals as its stored bytes do) keeps
// its bytes: handing out notes for editing, or templating a document with
// no tags in its notes, must not rewrite them.
func (p *Package) saveNotes() error {
	for i, st := range p.notes {
		if st == nil || st.broken || !st.dirty {
			continue
		}
		data, err := marshalNotes(st.root)
		if err != nil {
			return fmt.Errorf("parts: save: marshal %q: %w", st.path, err)
		}
		if orig := p.pkg.Part(st.path); orig != nil {
			if root, _, err := parseNotes(orig, i == notesIndex(Endnotes)); err == nil {
				if was, err := marshalNotes(root); err == nil && bytes.Equal(was, data) {
					continue
				}
			}
		}
		p.pkg.SetPart(st.path, data)
	}
	return nil
}

func marshalNotes(root noteRoot) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	if err := root.MarshalXML(enc, xml.StartElement{}); err != nil {
		return nil, fmt.Errorf("parts: notes: marshal: %w", err)
	}
	if err := enc.Flush(); err != nil {
		return nil, fmt.Errorf("parts: notes: flush: %w", err)
	}
	fixed, err := nsfix.Fix(buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("parts: notes: nsfix: %w", err)
	}
	return fixed, nil
}
