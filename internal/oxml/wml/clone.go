package wml

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
)

// Cloneable is any element with paired XML methods: block, inline, row and
// cell elements, and their raw passthrough wrappers.
type Cloneable interface {
	MarshalXML(e *xml.Encoder, start xml.StartElement) error
	UnmarshalXML(d *xml.Decoder, start xml.StartElement) error
}

// Clone returns a deep copy of el, which must be a non-nil pointer.
//
// It marshals el and unmarshals the bytes into a new value of the same
// concrete type. The round-trip rule (every type's Marshal and Unmarshal are
// inverse) makes this exactly as faithful as a save and reopen, including
// for raw content, with no per-type copy code to keep in sync.
func Clone[T Cloneable](el T) (T, error) {
	return CloneWith(el, nil)
}

// CloneFixup lists the changes a copy needs so it can sit in the same
// document as its original, or in another document. Word requires these
// identifiers to be unique, and duplicates are a known cause of its
// "unreadable content" warning; a copy moved to another package must also
// refer to that package's relationships, styles and lists.
//
// The fix-ups run on the copy's token stream, so they reach typed and raw
// content alike: paragraphs inside content controls and text boxes, and
// bookmarks between table rows.
type CloneFixup struct {
	// StripParaIDs removes w14:paraId and w14:textId, and the drawing ids
	// wp14:anchorId and wp14:editId (optional attributes
	// that must be unique when present).
	StripParaIDs bool
	// DropBookmarks removes w:bookmarkStart and w:bookmarkEnd.
	DropBookmarks bool
	// DropCommentAnchors removes w:commentRangeStart, w:commentRangeEnd and
	// w:commentReference; a comment cannot be anchored twice.
	DropCommentAnchors bool
	// DropSectPr removes every w:sectPr: copied content then flows into the
	// section it is placed in, and its header and footer references go with
	// the section breaks.
	DropSectPr bool
	// NextDocPrID, when set, gives every wp:docPr a fresh id.
	NextDocPrID func() int64
	// Revisions, when set, gives every tracked change a fresh annotation id
	// and every move range a fresh name, taken from the allocator it
	// returns; it is called only when a copy holds a tracked change. Within
	// one copy (see StartCopy) an old id or name always maps to the same new
	// one, so range starts and ends, and a move's source and destination,
	// stay paired.
	Revisions func() *RevisionIDs
	// RenumberBookmarks gives every w:bookmarkStart and w:bookmarkEnd a
	// fresh annotation id from the Revisions allocator, which must then be
	// set. Within one copy (see StartCopy) an old id always maps to the same
	// new one, so a bookmark's start and end stay paired.
	RenumberBookmarks bool
	// BookmarkNames renames bookmarks, and the references to them in the
	// copy: internal hyperlinks (w:hyperlink/@w:anchor) and the bookmark a
	// field instruction names (RenameFieldBookmark), in w:instrText and
	// w:fldSimple/@w:instr. Keys are old names folded with
	// FoldBookmarkName; values are the new names. An instruction split
	// across several w:instrText elements of one complex field is read as a
	// whole up to each element, so only a word the field uses as a bookmark
	// name is renamed (not a MERGEFIELD argument that happens to match); a
	// name itself split across elements is not renamed.
	BookmarkNames map[string]string

	// The fields below move a copy into another package (clone_remap.go).
	// Nil means no remapping.

	// RelMap gives the relationship id to write in place of each one the
	// copy refers to (every attribute in the relationships namespace, and
	// VML's o:relid).
	RelMap RelMapFunc
	// StyleMap renames the style ids of w:pStyle, w:rStyle and w:tblStyle,
	// and of w:styleLink and w:numStyleLink in list definitions. Ids it does
	// not hold are kept.
	StyleMap map[string]string
	// NumMap renumbers w:numId. Ids it does not hold are kept.
	NumMap map[int64]int64
	// Prefixes renames namespace prefixes named in markup-compatibility
	// attribute values (mc:Choice/@Requires, mc:Ignorable, ...), for the
	// source prefixes the target root declares under another name
	// (MergeRootNamespaces). Element and attribute names need no renaming:
	// they are namespace URIs here.
	Prefixes map[string]string
	// FootnoteMap and EndnoteMap renumber the w:id of w:footnoteReference
	// and w:endnoteReference, for notes copied into another package under
	// new ids. A reference whose id the map lacks is removed (and counted in
	// DroppedNoteRefs): it would otherwise name some other note of the
	// target. Nil leaves the references of that kind as they are.
	FootnoteMap, EndnoteMap map[int64]int64

	// DroppedComments counts the comment anchors removed so far.
	DroppedComments int
	// NoteRefs counts footnote and endnote references copied so far; each
	// copy shows the same note again, which callers may want to report.
	NoteRefs int
	// DroppedNoteRefs counts the footnote and endnote references removed
	// because FootnoteMap or EndnoteMap lacks their id.
	DroppedNoteRefs int
	// DroppedRels counts the relationship attributes removed because RelMap
	// could not carry them over.
	DroppedRels int

	// revIDs and moveNames map the current copy's old revision ids and move
	// names to their new ones.
	revIDs      map[string]int64
	moveNames   map[string]string
	bookmarkIDs map[string]int64
}

// StartCopy begins a new copy: the elements cloned from now on get revision
// ids, move names and bookmark ids of their own, shared with each other but
// not with the elements of earlier copies. Clone every element of one copy
// (a loop body) between two StartCopy calls.
func (fx *CloneFixup) StartCopy() {
	fx.revIDs, fx.moveNames, fx.bookmarkIDs = nil, nil, nil
}

// bookmarkID returns the copy's new id for an old bookmark id.
func (fx *CloneFixup) bookmarkID(old string) string {
	id, ok := fx.bookmarkIDs[old]
	if !ok {
		id = fx.Revisions().ID()
		if fx.bookmarkIDs == nil {
			fx.bookmarkIDs = map[string]int64{}
		}
		fx.bookmarkIDs[old] = id
	}
	return strconv.FormatInt(id, 10)
}

// fixBookmarks renumbers and renames a bookmark start or end, and renames
// the bookmark an internal hyperlink or a simple field points at.
func (fx *CloneFixup) fixBookmarks(t xml.StartElement) xml.StartElement {
	isMark := t.Name == ns.Qn("w:bookmarkStart") || t.Name == ns.Qn("w:bookmarkEnd")
	renumber := isMark && fx.RenumberBookmarks && fx.Revisions != nil
	if !renumber && len(fx.BookmarkNames) == 0 {
		return t
	}
	for i, a := range t.Attr {
		if a.Name.Space != ns.W && a.Name.Space != "" {
			continue
		}
		switch {
		case renumber && a.Name.Local == "id":
			t.Attr[i].Value = fx.bookmarkID(a.Value)
		case len(fx.BookmarkNames) == 0:
		case t.Name == ns.Qn("w:bookmarkStart") && a.Name.Local == "name",
			t.Name == ns.Qn("w:hyperlink") && a.Name.Local == "anchor":
			if to, ok := fx.BookmarkNames[FoldBookmarkName(a.Value)]; ok {
				t.Attr[i].Value = to
			}
		case t.Name == ns.Qn("w:fldSimple") && a.Name.Local == "instr":
			t.Attr[i].Value = RenameFieldBookmark(a.Value, fx.BookmarkNames)
		}
	}
	return t
}

// revisionID returns the copy's new id for the old one.
func (fx *CloneFixup) revisionID(old string) string {
	id, ok := fx.revIDs[old]
	if !ok {
		id = fx.Revisions().ID()
		if fx.revIDs == nil {
			fx.revIDs = map[string]int64{}
		}
		fx.revIDs[old] = id
	}
	return strconv.FormatInt(id, 10)
}

// moveName returns the copy's new name for a move.
func (fx *CloneFixup) moveName(old string) string {
	name, ok := fx.moveNames[old]
	if !ok {
		name = fx.Revisions().MoveName(old)
		if fx.moveNames == nil {
			fx.moveNames = map[string]string{}
		}
		fx.moveNames[old] = name
	}
	return name
}

// CloneWith is Clone with fix-ups applied to the copy. A nil fx applies none.
func CloneWith[T Cloneable](el T, fx *CloneFixup) (T, error) {
	var zero T
	rv := reflect.ValueOf(el)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return zero, fmt.Errorf("wml: Clone: need a non-nil pointer, got %T", el)
	}

	var buf bytes.Buffer
	enc := xml.NewEncoder(&buf)
	if err := el.MarshalXML(enc, xml.StartElement{}); err != nil {
		return zero, fmt.Errorf("wml: Clone %T: %w", el, err)
	}
	if err := enc.Flush(); err != nil {
		return zero, fmt.Errorf("wml: Clone %T: %w", el, err)
	}
	src := buf.Bytes()
	if fx != nil && len(src) > 0 {
		var err error
		if src, err = fx.apply(src); err != nil {
			return zero, fmt.Errorf("wml: Clone %T: %w", el, err)
		}
	}

	out, ok := reflect.New(rv.Type().Elem()).Interface().(T)
	if !ok {
		return zero, fmt.Errorf("wml: Clone: cannot allocate %T", el)
	}
	if len(src) == 0 {
		// A raw wrapper with no element marshals to nothing; so does its copy.
		return out, nil
	}
	dec := xml.NewDecoder(bytes.NewReader(src))
	for {
		tok, err := dec.Token()
		if err != nil {
			return zero, fmt.Errorf("wml: Clone %T: %w", el, err)
		}
		if start, isStart := tok.(xml.StartElement); isStart {
			if err := out.UnmarshalXML(dec, start); err != nil {
				return zero, fmt.Errorf("wml: Clone %T: %w", el, err)
			}
			return out, nil
		}
	}
}

// apply rewrites one marshalled element per the fix-ups.
func (fx *CloneFixup) apply(src []byte) ([]byte, error) {
	dec := xml.NewDecoder(bytes.NewReader(src))
	var out bytes.Buffer
	enc := xml.NewEncoder(&out)
	skip := 0  // depth inside a dropped element
	instr := 0 // depth inside w:instrText
	// fields is the stack of open complex fields: the instruction text read
	// so far for each, so a bookmark name is renamed only where the whole
	// instruction up to it says it is one (Word splits instructions across
	// w:instrText elements).
	var fields []fieldInstr
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("fix-up: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if skip > 0 || fx.drops(t.Name) {
				skip++
				continue
			}
			if t.Name == ns.Qn("w:footnoteReference") || t.Name == ns.Qn("w:endnoteReference") {
				var keep bool
				if t, keep = fx.noteRef(t); !keep {
					fx.DroppedNoteRefs++
					skip++
					continue
				}
				fx.NoteRefs++
			}
			t = fx.fixStart(t)
			t = fx.fixBookmarks(t)
			if fx.remaps() {
				if t, err = fx.remap(t); err != nil {
					return nil, fmt.Errorf("fix-up: %w", err)
				}
			}
			if t.Name == ns.Qn("w:instrText") {
				instr++
			}
			if t.Name == ns.Qn("w:fldChar") {
				fields = trackField(fields, attrNS(t.Attr, ns.W, "fldCharType"))
			}
			tok = t
		case xml.EndElement:
			if skip > 0 {
				skip--
				continue
			}
			if t.Name == ns.Qn("w:instrText") && instr > 0 {
				instr--
			}
		case xml.CharData:
			if skip > 0 {
				continue
			}
			if instr > 0 && len(fx.BookmarkNames) > 0 {
				piece := string(t)
				if n := len(fields); n > 0 && !fields[n-1].done {
					tok = xml.CharData(renameFieldPiece(fields[n-1].text, piece, fx.BookmarkNames))
					fields[n-1].text += piece
				} else {
					// An instruction outside a complex field (malformed, or
					// a field whose begin is in another element): read alone.
					tok = xml.CharData(RenameFieldBookmark(piece, fx.BookmarkNames))
				}
			}
		default:
			if skip > 0 {
				continue
			}
		}
		if err := enc.EncodeToken(xml.CopyToken(tok)); err != nil {
			return nil, fmt.Errorf("fix-up: %w", err)
		}
	}
	if err := enc.Flush(); err != nil {
		return nil, fmt.Errorf("fix-up: %w", err)
	}
	return out.Bytes(), nil
}

// drops reports whether an element is removed from the copy, counting
// dropped comment anchors.
func (fx *CloneFixup) drops(name xml.Name) bool {
	switch name {
	case ns.Qn("w:bookmarkStart"), ns.Qn("w:bookmarkEnd"):
		return fx.DropBookmarks
	case ns.Qn("w:commentRangeStart"), ns.Qn("w:commentRangeEnd"), ns.Qn("w:commentReference"):
		if fx.DropCommentAnchors {
			if name.Local == "commentReference" {
				fx.DroppedComments++
			}
			return true
		}
	case ns.Qn("w:sectPr"):
		return fx.DropSectPr
	}
	return false
}

// noteRef renumbers a footnote or endnote reference through FootnoteMap or
// EndnoteMap. It reports false when the reference is to be removed: the map
// is set and lacks its id (or the id is not a number).
func (fx *CloneFixup) noteRef(t xml.StartElement) (xml.StartElement, bool) {
	m := fx.FootnoteMap
	if t.Name.Local == "endnoteReference" {
		m = fx.EndnoteMap
	}
	if m == nil {
		return t, true
	}
	attrs := make([]xml.Attr, 0, len(t.Attr))
	found := false
	for _, a := range t.Attr {
		if a.Name.Local == "id" && (a.Name.Space == ns.W || a.Name.Space == "") && !found {
			old, err := strconv.ParseInt(strings.TrimSpace(a.Value), 10, 64)
			id, ok := m[old]
			if err != nil || !ok {
				return t, false
			}
			a.Value, found = strconv.FormatInt(id, 10), true
		}
		attrs = append(attrs, a)
	}
	t.Attr = attrs
	return t, found
}

// fixStart rewrites one start tag: namespace declarations go (the encoder
// re-emits them), paraIds go when asked, wp:docPr gets a fresh id, and so
// do tracked changes and move names when asked.
func (fx *CloneFixup) fixStart(t xml.StartElement) xml.StartElement {
	revision := fx.Revisions != nil && revisionNames[t.Name]
	attrs := make([]xml.Attr, 0, len(t.Attr))
	for _, a := range t.Attr {
		wAttr := a.Name.Space == ns.W || a.Name.Space == ""
		switch {
		case revision && wAttr && a.Name.Local == "id":
			a.Value = fx.revisionID(a.Value)
		case revision && wAttr && a.Name.Local == "name" && isMoveRangeStart(t.Name):
			a.Value = fx.moveName(a.Value)
		case a.Name.Space == "xmlns" || (a.Name.Space == "" && a.Name.Local == "xmlns"):
			continue
		case fx.StripParaIDs && a.Name.Space == ns.W14 && (a.Name.Local == "paraId" || a.Name.Local == "textId"):
			continue
		case fx.StripParaIDs && a.Name.Space == ns.WP14 && (a.Name.Local == "anchorId" || a.Name.Local == "editId"):
			// The drawing counterparts of paraId/textId, on wp:anchor and
			// wp:inline; optional, and unique when present.
			continue
		case fx.NextDocPrID != nil && t.Name == ns.Qn("wp:docPr") && a.Name.Space == "" && a.Name.Local == "id":
			a.Value = strconv.FormatInt(fx.NextDocPrID(), 10)
		}
		attrs = append(attrs, a)
	}
	t.Attr = attrs
	return t
}
