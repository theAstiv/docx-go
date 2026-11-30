package docx

import (
	"errors"
	"fmt"
	"iter"
	"unicode"
	"unicode/utf8"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// maxBookmarkNameLen is Word's limit on bookmark name length, in characters.
const maxBookmarkNameLen = 40

// Errors returned by Paragraph.AddBookmark. Test with errors.Is.
var (
	// ErrInvalidBookmarkName reports a name Word would reject: it must start
	// with a letter, contain only letters, digits and underscores, and be at
	// most 40 characters long.
	ErrInvalidBookmarkName = errors.New("docx: invalid bookmark name")
	// ErrReservedBookmarkName reports a name starting with an underscore.
	// Those are reserved for bookmarks Word generates itself (such as _Toc…).
	ErrReservedBookmarkName = errors.New("docx: reserved bookmark name")
	// ErrDuplicateBookmark reports a name already used by another bookmark
	// anywhere in the document, ignoring case (Word treats "Intro" and
	// "intro" as one bookmark).
	ErrDuplicateBookmark = errors.New("docx: duplicate bookmark name")
)

// Bookmark is a proxy for a w:bookmarkStart element.
type Bookmark struct {
	bs *wml.CT_BookmarkStart
}

// Name returns the bookmark name.
func (b *Bookmark) Name() string { return b.bs.Name }

// validateBookmarkName checks a name for creation. Reading existing bookmarks
// is never validated, so documents with Word-generated names stay usable.
func validateBookmarkName(name string) error {
	if name == "" {
		return fmt.Errorf("%w: empty name", ErrInvalidBookmarkName)
	}
	if name[0] == '_' {
		return fmt.Errorf("%w: %q", ErrReservedBookmarkName, name)
	}
	if utf8.RuneCountInString(name) > maxBookmarkNameLen {
		return fmt.Errorf("%w: %q is longer than %d characters", ErrInvalidBookmarkName, name, maxBookmarkNameLen)
	}
	for i, r := range name {
		switch {
		case unicode.IsLetter(r):
		case i > 0 && (unicode.IsDigit(r) || r == '_'):
		default:
			return fmt.Errorf("%w: %q has an illegal character %q", ErrInvalidBookmarkName, name, r)
		}
	}
	return nil
}

// bookmarkStarts collects every bookmark in the package, in story order.
//
// Bookmarks inside raw content (content controls, tracked changes, smart
// tags, block-level bookmarks) have no typed element; they are returned as
// detached read-only copies carrying the id and name, which is all that
// duplicate checks, id allocation and Document.Bookmarks need.
func (s *story) bookmarkStarts() []*wml.CT_BookmarkStart {
	refs := s.scan().Bookmarks
	out := make([]*wml.CT_BookmarkStart, 0, len(refs))
	for _, ref := range refs {
		if ref.Start != nil {
			out = append(out, ref.Start)
			continue
		}
		bs := new(wml.CT_BookmarkStart)
		bs.ID = ref.ID
		bs.Name = ref.Name
		out = append(out, bs)
	}
	return out
}

// hasBookmarkName reports whether any bookmark in the (cached) scan has name,
// ignoring case: Word compares bookmark names case-insensitively, so "Intro"
// and "intro" are the same bookmark to it.
func (s *story) hasBookmarkName(name string) bool {
	key := wml.FoldBookmarkName(name)
	for _, ref := range s.scan().Bookmarks {
		if wml.FoldBookmarkName(ref.Name) == key {
			return true
		}
	}
	return false
}

// nextBookmarkID returns an id one above the largest in use, or 0 when the
// document has no bookmarks; a free lower id when that would pass
// wml.MaxBookmarkID. w:id must be unique across all stories.
func (s *story) nextBookmarkID() int64 {
	starts := s.bookmarkStarts()
	used := make([]int64, len(starts))
	for i, b := range starts {
		used[i] = b.ID
	}
	return wml.NewIDAllocator(used, 0, wml.MaxBookmarkID)()
}

// AddBookmark wraps the whole paragraph in a bookmark with the given name.
//
// The name must satisfy Word's rules (see ErrInvalidBookmarkName), must not
// start with an underscore (ErrReservedBookmarkName) and must be unique in the
// document, ignoring case (ErrDuplicateBookmark). The name is stored as
// written. Bookmarks spanning several paragraphs are not supported yet.
func (p *Paragraph) AddBookmark(name string) (*Bookmark, error) {
	if err := validateBookmarkName(name); err != nil {
		return nil, err
	}
	if p.st.hasBookmarkName(name) {
		// The cache can be stale after content was removed; confirm on a
		// fresh scan before refusing.
		p.st.invalidateIDs()
		if p.st.hasBookmarkName(name) {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateBookmark, name)
		}
	}
	id := p.st.nextBookmarkID()

	bs := new(wml.CT_BookmarkStart)
	bs.ID = id
	bs.Name = name
	be := new(wml.CT_BookmarkEnd)
	be.ID = id

	children := make([]wml.InlineElement, 0, len(p.p.Children)+2)
	children = append(children, bs)
	children = append(children, p.p.Children...)
	children = append(children, be)
	p.p.Children = children
	p.st.noteBookmark(bs)
	return &Bookmark{bs: bs}, nil
}

// Bookmark returns the bookmark with the given name, or nil. Names compare
// case-insensitively, as in Word: the bookmark with exactly this name is
// returned if there is one, else the first whose name differs only in case.
func (d *Document) Bookmark(name string) *Bookmark {
	key := wml.FoldBookmarkName(name)
	var folded *wml.CT_BookmarkStart
	for _, b := range docStory(d.pkg).bookmarkStarts() {
		if b.Name == name {
			return &Bookmark{bs: b}
		}
		if folded == nil && wml.FoldBookmarkName(b.Name) == key {
			folded = b
		}
	}
	if folded != nil {
		return &Bookmark{bs: folded}
	}
	return nil
}

// Bookmarks iterates over every bookmark in the document (body, headers,
// footers, footnotes, endnotes and comments), including Word-generated ones
// such as _Toc… and _GoBack.
func (d *Document) Bookmarks() iter.Seq[*Bookmark] {
	return func(yield func(*Bookmark) bool) {
		for _, b := range docStory(d.pkg).bookmarkStarts() {
			if !yield(&Bookmark{bs: b}) {
				return
			}
		}
	}
}
