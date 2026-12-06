package docx

import (
	"iter"
	"slices"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
	"github.com/theAstiv/docx-go/internal/parts"
)

// Footnote is a proxy for one footnote (w:footnote in word/footnotes.xml).
// Its content is a list of paragraphs, edited like a header's.
type Footnote struct {
	n  *wml.CT_FtnEdn
	st *story
}

// Endnote is a proxy for one endnote (w:endnote in word/endnotes.xml), with
// the same methods as Footnote.
type Endnote struct {
	n  *wml.CT_FtnEdn
	st *story
}

// Built-in styles for notes, applied by AddFootnote and AddEndnote.
const (
	StyleFootnoteText      BuiltinStyle = wml.StyleIDFootnoteText
	StyleFootnoteReference BuiltinStyle = wml.StyleIDFootnoteReference
	StyleEndnoteText       BuiltinStyle = wml.StyleIDEndnoteText
	StyleEndnoteReference  BuiltinStyle = wml.StyleIDEndnoteReference
)

// noteKind returns the parts kind for a footnote (false) or endnote (true).
func noteKind(endnote bool) parts.NoteKind {
	if endnote {
		return parts.Endnotes
	}
	return parts.Footnotes
}

// noteStory returns the story of the footnotes (or endnotes) part.
func noteStory(pkg *parts.Package, endnote bool) *story {
	return &story{pkg: pkg, src: pkg.NotePath(noteKind(endnote))}
}

// noteStyles returns the ids of the styles for a note's reference mark and
// its text, creating them when the document has none (EnsureBuiltin; a
// template's own equivalents are used).
func noteStyles(pkg *parts.Package, endnote bool) (ref, text string) {
	refStyle, textStyle := StyleFootnoteReference, StyleFootnoteText
	if endnote {
		refStyle, textStyle = StyleEndnoteReference, StyleEndnoteText
	}
	ref, text = string(refStyle), string(textStyle)
	if pkg.StyPart == nil {
		return ref, text
	}
	styles := &Styles{st: pkg.StyPart.Styles()}
	if s := styles.EnsureBuiltin(refStyle); s != nil {
		ref = s.ID()
	}
	if s := styles.EnsureBuiltin(textStyle); s != nil {
		text = s.ID()
	}
	return ref, text
}

// AddFootnote adds a footnote holding text and its reference at the end of
// the paragraph, and returns the footnote. The reference is a run styled
// FootnoteReference (superscript); the note's paragraph is styled
// FootnoteText and starts with the footnote's number and a space, as Word
// writes it. "\n" and "\t" in text become a line break and a tab. A
// document without footnotes gets its footnotes part, with the separator
// notes and the settings Word expects.
//
// Footnotes can be referenced from the document body only (tables in it
// included): AddFootnote returns nil, and changes nothing, for a paragraph
// in a header, footer or note, or one no longer in the document. It also
// returns nil when the document's footnotes part cannot be parsed; that
// part is kept as it is.
func (p *Paragraph) AddFootnote(text string) *Footnote {
	n, st := p.addNote(text, false)
	if n == nil {
		return nil
	}
	return &Footnote{n: n, st: st}
}

// AddEndnote adds an endnote holding text and its reference at the end of
// the paragraph, and returns the endnote, as AddFootnote does for
// footnotes. The styles are EndnoteReference and EndnoteText.
func (p *Paragraph) AddEndnote(text string) *Endnote {
	n, st := p.addNote(text, true)
	if n == nil {
		return nil
	}
	return &Endnote{n: n, st: st}
}

func (p *Paragraph) addNote(text string, endnote bool) (*wml.CT_FtnEdn, *story) {
	if p.st == nil || p.st.pkg == nil || p.st.src != p.st.pkg.DocPath() {
		return nil, nil
	}
	if _, _, ok := p.st.locateBlock(p.p, p.hint()); !ok {
		return nil, nil
	}
	pkg := p.st.pkg
	ensure := pkg.EnsureFootnotesPart
	if endnote {
		ensure = pkg.EnsureEndnotesPart
	}
	notes := ensure()
	if notes == nil {
		return nil, nil
	}
	refStyle, textStyle := noteStyles(pkg, endnote)
	// The cached scan, extended below, keeps a loop of AddFootnote calls
	// from rescanning every story per note.
	sc := p.st.scan()
	id := nextNoteID(*notes, settingsNoteIDs(pkg, endnote), sc, endnote)

	ref := new(wml.CT_R)
	ref.RPr = new(wml.CT_RPr)
	ref.RPr.SetStyleID(refStyle)
	ref.Children = []wml.RunContentElement{&wml.CT_FtnEdnRef{Endnote: endnote, ID: id, ExtraAttrs: nil}}
	p.p.Children = append(p.p.Children, ref)

	mark := new(wml.CT_R)
	mark.RPr = new(wml.CT_RPr)
	mark.RPr.SetStyleID(refStyle)
	mark.Children = []wml.RunContentElement{wml.NewNoteRefMark(endnote)}
	para := newNoteParagraph(textStyle)
	para.Children = append(para.Children, mark)
	body := new(wml.CT_R)
	body.Children = runContent(" " + text)
	para.Children = append(para.Children, body)

	n := &wml.CT_FtnEdn{Endnote: endnote, Type: "", ID: id, ExtraAttrs: nil, Children: []wml.BlockElement{para}}
	*notes = append(*notes, n)
	refKind := wml.MarkFootnoteRef
	if endnote {
		refKind = wml.MarkEndnoteRef
	}
	sc.Refs = append(sc.Refs, wml.Mark{Kind: refKind, ID: id, FldCharType: ""})
	return n, noteStory(pkg, endnote)
}

// settingsNoteIDs returns the ids of the special notes (separators) the
// settings' w:footnotePr / w:endnotePr name.
func settingsNoteIDs(pkg *parts.Package, endnote bool) []int64 {
	if pkg.SetPart == nil || pkg.SetPart.CT() == nil {
		return nil
	}
	return pkg.SetPart.CT().NotePrIDs(endnote)
}

// nextNoteID returns an id above every note of the part, every special note
// the settings name (reserved) and every reference of the kind in the
// document: a reference to a note that is missing must not start pointing
// at a new one. It matches what a merge avoids (parts usedNoteIDs).
func nextNoteID(notes []*wml.CT_FtnEdn, reserved []int64, scan *wml.IDScan, endnote bool) int64 {
	kind := wml.MarkFootnoteRef
	if endnote {
		kind = wml.MarkEndnoteRef
	}
	used := make([]int64, 0, len(notes)+len(reserved)+len(scan.Refs))
	for _, n := range notes {
		used = append(used, n.ID)
	}
	used = append(used, reserved...)
	for _, r := range scan.Refs {
		if r.Kind == kind {
			used = append(used, r.ID)
		}
	}
	return wml.NewIDAllocator(used, 1, wml.MaxBookmarkID)()
}

// newNoteParagraph returns an empty paragraph styled style.
func newNoteParagraph(style string) *wml.CT_P {
	p := new(wml.CT_P)
	p.PPr = new(wml.CT_PPr)
	p.PPr.SetStyleID(style)
	return p
}

// runContent returns the run content for text: "\n" becomes a line break
// and "\t" a tab, as in Replace.
func runContent(text string) []wml.RunContentElement {
	var out []wml.RunContentElement
	start := 0
	flush := func(end int) {
		if end > start {
			t := new(wml.CT_Text)
			t.Content, t.Space = text[start:end], "preserve"
			out = append(out, t)
		}
	}
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\n':
			flush(i)
			out = append(out, new(wml.CT_Br))
			start = i + 1
		case '\t':
			flush(i)
			out = append(out, new(wml.CT_Tab))
			start = i + 1
		}
	}
	flush(len(text))
	return out
}

// Footnotes iterates over the document's footnotes in the order of the
// footnotes part (separator notes are not included). The notes can be
// edited; a document whose notes are never asked for keeps its footnotes
// part byte for byte.
func (d *Document) Footnotes() iter.Seq[*Footnote] {
	return func(yield func(*Footnote) bool) {
		for _, n := range editableNotes(d.pkg, false) {
			if !yield(&Footnote{n: n, st: noteStory(d.pkg, false)}) {
				return
			}
		}
	}
}

// Endnotes iterates over the document's endnotes, as Footnotes does.
func (d *Document) Endnotes() iter.Seq[*Endnote] {
	return func(yield func(*Endnote) bool) {
		for _, n := range editableNotes(d.pkg, true) {
			if !yield(&Endnote{n: n, st: noteStory(d.pkg, true)}) {
				return
			}
		}
	}
}

// editableNotes returns a copy of the normal notes of a kind, for an
// iterator; nil when the document has none.
func editableNotes(pkg *parts.Package, endnote bool) []*wml.CT_FtnEdn {
	if pkg == nil || pkg.NoteList(noteKind(endnote)) == nil {
		return nil // do not mark a part with nothing to edit for saving
	}
	notes := pkg.EditNotes(noteKind(endnote))
	if notes == nil {
		return nil
	}
	var out []*wml.CT_FtnEdn
	for _, n := range *notes {
		if n.IsNormal() {
			out = append(out, n)
		}
	}
	return out
}

// ID returns the footnote's id, the w:id its references carry.
func (f *Footnote) ID() int64 { return f.n.ID }

// Paragraphs iterates over the footnote's paragraphs.
func (f *Footnote) Paragraphs() iter.Seq[*Paragraph] { return noteParagraphs(f.n, f.st) }

// AddParagraph appends an empty paragraph, styled FootnoteText, to the
// footnote and returns it.
func (f *Footnote) AddParagraph() *Paragraph { return addNoteParagraph(f.n, f.st) }

// Text returns the plain text of the footnote, laid out as described at
// Body.Text. The footnote's number is not text; the space Word writes after
// it is.
func (f *Footnote) Text() string { return wml.BlocksText(f.n.Children) }

// Remove deletes the footnote and every reference to it. It returns
// ErrNotInDocument when the footnote was already removed. Comments whose
// only reference was in the footnote are deleted too.
func (f *Footnote) Remove() error { return removeNote(f.n, f.st) }

// ID returns the endnote's id, the w:id its references carry.
func (e *Endnote) ID() int64 { return e.n.ID }

// Paragraphs iterates over the endnote's paragraphs.
func (e *Endnote) Paragraphs() iter.Seq[*Paragraph] { return noteParagraphs(e.n, e.st) }

// AddParagraph appends an empty paragraph, styled EndnoteText, to the
// endnote and returns it.
func (e *Endnote) AddParagraph() *Paragraph { return addNoteParagraph(e.n, e.st) }

// Text returns the plain text of the endnote, as Footnote.Text does.
func (e *Endnote) Text() string { return wml.BlocksText(e.n.Children) }

// Remove deletes the endnote and every reference to it, as Footnote.Remove
// does.
func (e *Endnote) Remove() error { return removeNote(e.n, e.st) }

func noteParagraphs(n *wml.CT_FtnEdn, st *story) iter.Seq[*Paragraph] {
	return func(yield func(*Paragraph) bool) {
		for _, child := range slices.Clone(n.Children) {
			p, ok := child.(*wml.CT_P)
			if !ok {
				continue
			}
			if !yield(&Paragraph{p: p, st: st, parent: &n.Children, gen: st.stamp()}) {
				return
			}
		}
	}
}

func addNoteParagraph(n *wml.CT_FtnEdn, st *story) *Paragraph {
	_, style := noteStyles(st.pkg, n.Endnote)
	p := newNoteParagraph(style)
	n.Children = append(n.Children, p)
	return &Paragraph{p: p, st: st, parent: &n.Children, gen: st.stamp()}
}

// removeNote deletes note n from its part and every reference to it from
// the document, then cleans up as a removal does (afterRemoval): comments
// referenced only from the note go too.
func removeNote(n *wml.CT_FtnEdn, st *story) error {
	kind := noteKind(n.Endnote)
	notes := st.pkg.EditedNotes(kind)
	if notes == nil {
		return ErrNotInDocument
	}
	i := slices.Index(*notes, n)
	if i < 0 {
		return ErrNotInDocument
	}
	*notes = slices.Delete(*notes, i, i+1)
	refKind := wml.MarkFootnoteRef
	if n.Endnote {
		refKind = wml.MarkEndnoteRef
	}
	if !slices.ContainsFunc(*notes, func(o *wml.CT_FtnEdn) bool { return o.ID == n.ID }) {
		refs := map[wml.MarkKind]map[int64]bool{refKind: {n.ID: true}}
		for _, root := range st.roots() {
			wml.RemoveAnchors(root, refs)
		}
	}
	var marks []wml.Mark
	for _, b := range n.Children {
		marks = append(marks, wml.MarksIn(b)...)
	}
	st.detach()
	st.afterRemoval(marks)
	return nil
}
