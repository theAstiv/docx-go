package parts

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// Merging a whole document body into another (document append and insert,
// P3c.11e): the steps copysections.go lists, run in order, with the ids the
// copy must not share with the target worked out first.

// MergeOptions are the settings of Package.Merge.
type MergeOptions struct {
	// Styles chooses what happens to a source style the target has too
	// (KeepTarget, the default, or RenameSource).
	Styles StyleConflict
	// Sections chooses what happens to the source's sections and whether
	// the copy starts on a new page.
	Sections SectionOptions
}

// MergeResult reports what a merge could not carry over as it was.
type MergeResult struct {
	// EvenOddIgnored: see SectionPlan.EvenOddIgnored.
	EvenOddIgnored bool
	// DroppedNoteRefs counts the footnote and endnote references removed
	// because their note could not be copied.
	DroppedNoteRefs int
	// DroppedComments counts the comments whose anchors were removed:
	// comments are not copied.
	DroppedComments int
	// DroppedRels counts the references to relationships the source lacks
	// (or that name no part), removed from the copy.
	DroppedRels int
	// MissingStyles lists, sorted, the style ids the copied content refers
	// to that the source does not define (StylePlan.Missing).
	MissingStyles []string
	// RenamedBookmarks lists the source bookmarks whose name the target
	// already used (ignoring case), with the name each has in the copy, in
	// the order found.
	RenamedBookmarks []BookmarkRename
}

// BookmarkRename is one bookmark a merge renamed.
type BookmarkRename struct {
	Old, New string
}

// maxBookmarkName is Word's limit on a bookmark name, in characters.
const maxBookmarkName = 40

// Merge copies src's body content into p's body before block index at
// (len of the body appends), with everything it uses: styles (StylePlan),
// lists (NumberingPlan), images, charts and other related parts (Copier),
// footnotes and endnotes, and under KeepSource the source's sections with
// their headers and footers (SectionPlan). src may be p itself: the content
// is read before anything changes.
//
// The copy gets ids of its own: wp:docPr ids above the target's, fresh
// annotation ids for its bookmarks and tracked changes, no w14:paraId /
// w14:textId, and bookmark names the target does not use (ignoring case,
// across the body, headers, footers, notes and comments): a clashing name
// gets a "_N" suffix (within Word's 40-character limit), and the internal
// links and REF, PAGEREF, NOTEREF and HYPERLINK \l fields of the copy that
// point at it follow (wml.CloneFixup.BookmarkNames). Comments are not
// copied.
//
// Merge is atomic: on error p is restored to its state before the call.
// The root namespace merge is written last. Callers that cache ids or hold
// proxies must drop those caches (IDCache, StructGen) after a success.
func (p *Package) Merge(src *Package, at int, opts MergeOptions) (*MergeResult, error) {
	if src == nil || src.DocPart == nil || src.DocPart.Body() == nil {
		return nil, errors.New("parts: merge: the source has no body")
	}
	if p.DocPart == nil || p.DocPart.Body() == nil {
		return nil, errors.New("parts: merge: the target has no body")
	}
	if n := len(p.DocPart.Body().Children); at < 0 || at > n {
		return nil, fmt.Errorf("parts: merge: index %d outside the body (%d blocks)", at, n)
	}
	snap, err := p.Snapshot()
	if err != nil {
		return nil, fmt.Errorf("parts: merge: %w", err)
	}
	res, err := p.merge(src, at, opts)
	if err != nil {
		// The Copier and its plans die with merge: they describe parts the
		// restore removed.
		p.Restore(snap)
		return nil, fmt.Errorf("parts: merge: %w", err)
	}
	return res, nil
}

func (p *Package) merge(src *Package, at int, opts MergeOptions) (*MergeResult, error) {
	c := NewCopier(p, src)
	srcBody := src.DocPart.Body()
	blocks := slices.Clone(srcBody.Children)

	// 1–2: plan sections, styles and lists.
	pl, err := c.PlanSections(blocks, srcBody.SectPr, opts.Sections)
	if err != nil {
		return nil, err
	}
	var refs wml.StyleRefs
	if err := refs.ScanBlocks(blocks); err != nil {
		return nil, fmt.Errorf("style references: %w", err)
	}
	for _, el := range pl.Content() {
		if err := refs.Scan(el); err != nil {
			return nil, fmt.Errorf("style references: %w", err)
		}
	}
	sp, err := c.PlanStyles(&refs, opts.Styles)
	if err != nil {
		return nil, err
	}
	np := c.PlanNumbering(sp.NumIDs)

	// The ids the copy must avoid, from the target as it is before any
	// change (the source too, when it is the target).
	ids, err := p.mergeIDs()
	if err != nil {
		return nil, err
	}
	nextDocPr := ids.scan.DocPrAllocator()
	renames, renamed := bookmarkRenames(ids.scan.Bookmarks, pl.sourceBookmarks(blocks))

	// 3: styles and lists.
	if err := c.ApplyStyles(sp, np.NumMap()); err != nil {
		return nil, err
	}
	if !np.Empty() {
		if err := np.Apply(NumberingCopyOptions{StyleMap: sp.Map, NextDocPrID: nextDocPr}); err != nil {
			return nil, err
		}
	}

	// 4: notes, headers and footers.
	m := p.MergeRootNamespaces(src)
	fx := &wml.CloneFixup{
		StripParaIDs:       true,
		DropBookmarks:      false,
		DropCommentAnchors: true,
		DropSectPr:         false,
		NextDocPrID:        nextDocPr,
		Revisions:          func() *wml.RevisionIDs { return ids.annotations },
		RenumberBookmarks:  true,
		BookmarkNames:      renames,
		RelMap:             nil,
		StyleMap:           sp.Map,
		NumMap:             np.NumMap(),
		Prefixes:           nil,
		FootnoteMap:        nil,
		EndnoteMap:         nil,
		DroppedComments:    0,
		NoteRefs:           0,
		DroppedNoteRefs:    0,
		DroppedRels:        0,
	}
	if err := c.ApplySections(pl, fx); err != nil {
		return nil, err
	}

	// 5: the body content.
	fx.RelMap, fx.Prefixes = c.RelMap(src.DocPath(), p.DocPath()), m.Prefixes
	clones := make([]wml.BlockElement, 0, len(blocks))
	for _, b := range blocks {
		cp, err := wml.CloneWith(b, fx)
		if err != nil {
			return nil, err
		}
		clones = append(clones, cp)
	}

	// 6: place it, then the root declarations.
	if err := pl.Place(at, clones); err != nil {
		return nil, err
	}
	m.Apply()
	return &MergeResult{
		EvenOddIgnored:   pl.EvenOddIgnored,
		DroppedNoteRefs:  fx.DroppedNoteRefs,
		DroppedComments:  fx.DroppedComments,
		DroppedRels:      fx.DroppedRels,
		MissingStyles:    sp.Missing,
		RenamedBookmarks: renamed,
	}, nil
}

// mergeIDs is what a merge's copy must not reuse.
type mergeIDs struct {
	// scan holds the wp:docPr ids and bookmarks of every story.
	scan *wml.IDScan
	// annotations hands out annotation ids (bookmarks, tracked changes)
	// above every one the target holds.
	annotations *wml.RevisionIDs
}

// mergeIDs scans every story of p: the body, each header and footer part,
// the footnotes and endnotes, and the parts kept as bytes (comments).
func (p *Package) mergeIDs() (*mergeIDs, error) {
	scan, ann := new(wml.IDScan), new(wml.IDScan)
	var stories [][]wml.BlockElement
	if body := p.DocPart.Body(); body != nil {
		stories = append(stories, body.Children)
	}
	for _, h := range p.UniqueHeaders() {
		stories = append(stories, h.Part.CT().Children)
	}
	for _, f := range p.UniqueFooters() {
		stories = append(stories, f.Part.CT().Children)
	}
	for _, s := range stories {
		wml.ScanBlocks(s, scan)
		if err := wml.ScanAnnotations(s, ann); err != nil {
			return nil, err
		}
	}
	for _, kind := range []NoteKind{Footnotes, Endnotes} {
		for _, n := range p.NoteList(kind) {
			if err := wml.ScanAnnotations(n.Children, ann); err != nil {
				return nil, err
			}
		}
	}
	p.ScanNotes(scan)   // typed notes, and the parts kept as bytes
	p.ScanUnparsed(ann) // annotation ids of the parts kept as bytes
	return &mergeIDs{scan: scan, annotations: wml.NewRevisionIDs(ann)}, nil
}

// sourceBookmarks returns the bookmarks the copy brings along: in the body
// blocks, and in the header, footer and note content the plan copies.
func (pl *SectionPlan) sourceBookmarks(blocks []wml.BlockElement) []wml.BookmarkRef {
	var scan wml.IDScan
	wml.ScanBlocks(blocks, &scan)
	if pl.opts.Mode == KeepSource {
		for _, hp := range pl.hf {
			wml.ScanBlocks(hp.kids, &scan)
		}
	}
	for _, notes := range pl.notes {
		for _, n := range notes {
			wml.ScanBlocks(n.Children, &scan)
		}
	}
	return scan.Bookmarks
}

// bookmarkRenames gives each source bookmark whose name a target bookmark
// uses (ignoring case) a new name, "name_N" with the lowest N ≥ 2 that no
// target or source bookmark uses, cut to fit Word's 40-character limit. It
// returns the map for wml.CloneFixup.BookmarkNames (nil when nothing
// clashes) and the renames in the order found.
func bookmarkRenames(target, source []wml.BookmarkRef) (map[string]string, []BookmarkRename) {
	taken := map[string]bool{}
	for _, b := range target {
		taken[wml.FoldBookmarkName(b.Name)] = true
	}
	clash := map[string]bool{}
	for _, b := range source {
		if f := wml.FoldBookmarkName(b.Name); b.Name != "" && taken[f] {
			clash[f] = true
		}
	}
	if len(clash) == 0 {
		return nil, nil
	}
	for _, b := range source {
		taken[wml.FoldBookmarkName(b.Name)] = true
	}
	renames := map[string]string{}
	var out []BookmarkRename
	for _, b := range source {
		f := wml.FoldBookmarkName(b.Name)
		if !clash[f] {
			continue
		}
		if _, done := renames[f]; done {
			continue
		}
		for n := 2; ; n++ {
			sfx := "_" + strconv.Itoa(n)
			base := b.Name
			if keep := maxBookmarkName - utf8.RuneCountInString(sfx); utf8.RuneCountInString(base) > keep {
				base = string([]rune(base)[:max(keep, 0)])
			}
			name := base + sfx
			if fn := wml.FoldBookmarkName(name); !taken[fn] {
				taken[fn] = true
				renames[f] = name
				out = append(out, BookmarkRename{Old: b.Name, New: name})
				break
			}
		}
	}
	return renames, out
}
