package parts

import (
	"encoding/xml"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// Copying the section properties, headers, footers and notes of appended
// content (document append, P3c.11d).
//
// A merge calls, in this order (11e):
//
//  1. pl := c.PlanSections(srcBlocks, srcBody.SectPr, opts)
//  2. scan srcBlocks and every element of pl.Content() into one
//     wml.StyleRefs, then c.PlanStyles(refs, …) and c.PlanNumbering(…), as
//     for the body alone (the copied headers, footers and notes use styles
//     and lists too);
//  3. c.ApplyStyles(sp, np.NumMap()), c.ApplyNumbering(np, sp.Map);
//  4. fx := the merge's fix-up (StyleMap, NumMap, NextDocPrID, StripParaIDs,
//     bookmark handling, Revisions, ...), then c.ApplySections(pl, fx): it
//     copies the notes and the header and footer parts, and sets fx's note
//     maps, DropSectPr and DropCommentAnchors;
//  5. fx.RelMap = c.RelMap(src.DocPath(), dst.DocPath()), fx.Prefixes = the
//     root merge's, and clone srcBlocks with fx;
//  6. pl.Place(at, clones): the only step that edits the target's document
//     tree; then RootMerge.Apply.
//
// Steps 1–5 change only what Package.Snapshot covers; a failure there is
// undone with Restore. Place cannot fail once its checks pass.

// SectionMode chooses what happens to the section properties of appended
// content.
type SectionMode int

const (
	// UseTarget drops the source's section breaks: the appended content flows
	// into the target section it is placed in and takes its page size,
	// margins, columns, headers and footers. No header or footer part is
	// copied.
	UseTarget SectionMode = iota
	// KeepSource keeps the source's sections: its section breaks are copied,
	// its final section properties end the appended content, and the header
	// and footer parts they name are copied. The target's sections keep
	// their own properties and headers (see SectionPlan.Place).
	KeepSource
)

// SectionOptions are the settings of a section copy.
type SectionOptions struct {
	// Mode chooses UseTarget (the default) or KeepSource.
	Mode SectionMode
	// PageBreakBefore starts the appended content on a new page: its first
	// paragraph gets w:pageBreakBefore, or, when it starts with a table or
	// other block, a paragraph holding a page break is put before it. Nothing
	// is added where the content starts a new page anyway: at the start of
	// the document, at the start of a target section (UseTarget), or after a
	// section break that starts a new page (KeepSource).
	PageBreakBefore bool
}

// ErrSectionPlan is returned (wrapped) when a SectionPlan is applied or
// placed out of order, twice, or with another Copier.
var ErrSectionPlan = errors.New("parts: section plan used out of order")

// SectionPlan is a section, header, footer and notes copy worked out by
// Copier.PlanSections, carried out by Copier.ApplySections and SectionPlan.Place.
type SectionPlan struct {
	// EvenOddIgnored reports that the source shows its own headers on even
	// pages (w:evenAndOddHeaders in its settings) and the target does not:
	// under KeepSource the even-page headers are copied with their sections,
	// but the target's setting wins (turning it on would give every target
	// section without an even-page header a blank one), so even pages of the
	// appended sections show their default header. Callers report it.
	EvenOddIgnored bool

	c     *Copier
	opts  SectionOptions
	final *wml.CT_SectPr

	// hf lists the source header and footer parts the kept sections name;
	// dangling lists the references to parts the source lacks.
	hf       []*hfPart
	dangling []hfRef
	// notes holds the source notes the copy refers to, by notesIndex.
	notes [2][]*wml.CT_FtnEdn
	// copied holds their copies in the target, by notesIndex; set by
	// ApplySections.
	copied [2][]*wml.CT_FtnEdn

	// Set by ApplySections.
	finalCopy       *wml.CT_SectPr
	evenFromDefault bool
	state           int
}

const (
	planMade = iota
	planApplied
	planPlaced
)

// hfPart is one source header or footer part to copy.
type hfPart struct {
	footer bool
	path   string
	relIDs []string      // the source relationship ids that name it
	root   wml.Cloneable // the w:hdr or w:ftr, for Content
	attrs  []xml.Attr    // its root's attributes (namespace declarations)
	kids   []wml.BlockElement
}

type hfRef struct {
	footer bool
	id     string
}

// PlanSections works out the section copy of blocks (the source body content
// to append) and final (the source body's final section properties; nil
// when it has none): under KeepSource, the header and footer parts the
// section breaks in blocks and final name; in both modes, the footnotes and
// endnotes blocks (and those headers and footers) refer to. Nothing changes
// in either package.
func (c *Copier) PlanSections(blocks []wml.BlockElement, final *wml.CT_SectPr, opts SectionOptions) (*SectionPlan, error) {
	if opts.Mode != UseTarget && opts.Mode != KeepSource {
		return nil, fmt.Errorf("parts: plan sections: unknown section mode %d", opts.Mode)
	}
	pl := &SectionPlan{
		EvenOddIgnored: false,
		c:              c, opts: opts, final: final,
		hf: nil, dangling: nil, notes: [2][]*wml.CT_FtnEdn{}, copied: [2][]*wml.CT_FtnEdn{},
		finalCopy: nil, evenFromDefault: false, state: planMade,
	}
	var scan wml.IDScan
	wml.ScanBlocks(blocks, &scan)
	if opts.Mode == KeepSource {
		hdrs, ftrs, err := wml.HdrFtrRefIDs(blocks)
		if err != nil {
			return nil, fmt.Errorf("parts: plan sections: %w", err)
		}
		if final != nil {
			for _, r := range final.HeaderRefs() {
				if r.RelID != "" && !slices.Contains(hdrs, r.RelID) {
					hdrs = append(hdrs, r.RelID)
				}
			}
			for _, r := range final.FooterRefs() {
				if r.RelID != "" && !slices.Contains(ftrs, r.RelID) {
					ftrs = append(ftrs, r.RelID)
				}
			}
		}
		pl.resolveHdrFtr(hdrs, ftrs)
		for _, hp := range pl.hf {
			wml.ScanBlocks(hp.kids, &scan)
		}
	}
	for _, kind := range []NoteKind{Footnotes, Endnotes} {
		mk := wml.MarkFootnoteRef
		if kind == Endnotes {
			mk = wml.MarkEndnoteRef
		}
		byID := map[int64]*wml.CT_FtnEdn{}
		for _, n := range c.src.NoteList(kind) {
			if n.IsNormal() {
				if _, dup := byID[n.ID]; !dup {
					byID[n.ID] = n
				}
			}
		}
		seen := map[int64]bool{}
		for _, r := range scan.Refs {
			if r.Kind != mk || seen[r.ID] {
				continue
			}
			seen[r.ID] = true
			if n := byID[r.ID]; n != nil {
				pl.notes[notesIndex(kind)] = append(pl.notes[notesIndex(kind)], n)
			}
		}
	}
	return pl, nil
}

// resolveHdrFtr finds the source parts the header and footer relationship
// ids name, one hfPart per part however many ids name it.
func (pl *SectionPlan) resolveHdrFtr(hdrs, ftrs []string) {
	src := pl.c.src
	byPath := map[string]*hfPart{}
	add := func(footer bool, id, path string, root wml.Cloneable, attrs []xml.Attr, kids []wml.BlockElement) {
		key := hfKeyOf(footer, path)
		hp := byPath[key]
		if hp == nil {
			hp = &hfPart{footer: footer, path: path, relIDs: nil, root: root, attrs: attrs, kids: kids}
			byPath[key] = hp
			pl.hf = append(pl.hf, hp)
		}
		hp.relIDs = append(hp.relIDs, id)
	}
	for _, id := range hdrs {
		e := src.HeaderByRelID(id)
		if e == nil || e.Part == nil || e.Part.ct == nil {
			pl.dangling = append(pl.dangling, hfRef{footer: false, id: id})
			continue
		}
		ct := e.Part.ct
		add(false, id, e.path, ct, ct.Attrs, ct.Children)
	}
	for _, id := range ftrs {
		e := src.FooterByRelID(id)
		if e == nil || e.Part == nil || e.Part.ct == nil {
			pl.dangling = append(pl.dangling, hfRef{footer: true, id: id})
			continue
		}
		ct := e.Part.ct
		add(true, id, e.path, ct, ct.Attrs, ct.Children)
	}
}

func hfKeyOf(footer bool, path string) string {
	if footer {
		return "f:" + strings.ToLower(path)
	}
	return "h:" + strings.ToLower(path)
}

// Content returns the source elements the copy brings along besides the
// body blocks: the header and footer roots (w:hdr, w:ftr) and the notes.
// Their style and list references must be planned with the body's
// (wml.StyleRefs.Scan each one).
func (pl *SectionPlan) Content() []wml.Cloneable {
	var out []wml.Cloneable
	for _, hp := range pl.hf {
		out = append(out, hp.root)
	}
	for _, notes := range pl.notes {
		for _, n := range notes {
			out = append(out, n)
		}
	}
	return out
}

// ApplySections copies what pl planned into the target, cloning with fx (the
// merge's fix-up: style and list maps, drawing ids, paraIds, bookmarks,
// tracked changes), and prepares fx for cloning the body content:
//
//   - Footnotes and endnotes the content refers to are added to the target's
//     notes parts (created, with their separator notes, when missing) under
//     new ids: free in the target, never a separator's (-1, 0 or any id the
//     settings' w:footnotePr / w:endnotePr list), and never an id a
//     reference anywhere in the target uses (body, headers, footers, notes,
//     and parts kept as bytes). fx.FootnoteMap and fx.EndnoteMap get the id
//     maps; a reference to a note that could not be copied (the source notes
//     part does not parse, the note is missing, or the target's notes part
//     does not parse) is removed from the copy and counted in
//     fx.DroppedNoteRefs. The source notes root's namespace declarations are
//     merged into the target's.
//   - Under KeepSource, each header and footer part the source sections name
//     is copied once (per Copier) into a new part of the target (a free
//     headerN.xml / footerN.xml beside the main document, its content-type
//     override, and a relationship from the main document), with its own
//     relationships (images, links) copied through RelMap and its content
//     cloned with fx. Copier.MapRel records each source relationship id, so
//     the section breaks cloned with RelMap point at the copies. A reference
//     to a part the source lacks points at an empty header (footer) part.
//     The source's final section properties are cloned for Place.
//   - fx.DropCommentAnchors is set (comments are not copied: their anchors
//     are dropped and counted in fx.DroppedComments), and fx.DropSectPr is
//     set under UseTarget.
//
// fx.RelMap and fx.Prefixes are left as they were. Everything ApplySections
// changes in the target is covered by Package.Snapshot.
func (c *Copier) ApplySections(pl *SectionPlan, fx *wml.CloneFixup) error {
	if pl.c != c || pl.state != planMade {
		return fmt.Errorf("%w: apply", ErrSectionPlan)
	}
	if fx == nil {
		return errors.New("parts: apply sections: no fix-up")
	}
	relMap, prefixes := fx.RelMap, fx.Prefixes
	defer func() { fx.RelMap, fx.Prefixes = relMap, prefixes }()
	fx.DropCommentAnchors = true
	fx.DropSectPr = pl.opts.Mode == UseTarget

	if err := c.copyNotes(pl, fx); err != nil {
		return err
	}
	if pl.opts.Mode == KeepSource {
		if err := c.copyHdrFtr(pl, fx); err != nil {
			return err
		}
		base := pl.final
		if base == nil {
			base = wml.DefaultSectPr()
		}
		fx.RelMap, fx.Prefixes = c.RelMap(c.src.docPath, c.dst.docPath), prefixes
		cp, err := wml.CloneWith(base, fx)
		if err != nil {
			return fmt.Errorf("parts: apply sections: final section: %w", err)
		}
		pl.finalCopy = cp
		srcEven, dstEven := evenAndOdd(c.src), evenAndOdd(c.dst)
		pl.EvenOddIgnored = srcEven && !dstEven
		pl.evenFromDefault = dstEven && !srcEven
	}
	pl.state = planApplied
	return nil
}

// evenAndOdd reports whether p's settings turn on different headers for
// even pages.
func evenAndOdd(p *Package) bool {
	if p.SetPart == nil || p.SetPart.ct == nil {
		return false
	}
	b := p.SetPart.ct.EvenAndOddHeaders()
	return b != nil && *b
}

// copyNotes copies the planned notes and sets fx's note maps (empty maps,
// not nil, for a kind with nothing copied: references to it are dropped).
func (c *Copier) copyNotes(pl *SectionPlan, fx *wml.CloneFixup) error {
	idMaps := [2]map[int64]int64{{}, {}}
	for _, kind := range []NoteKind{Footnotes, Endnotes} {
		i := notesIndex(kind)
		if len(pl.notes[i]) == 0 || c.dst.ensureNotes(kind) == nil {
			continue
		}
		next := wml.NewIDAllocator(c.dst.usedNoteIDs(kind), 1, wml.MaxBookmarkID)
		for _, n := range pl.notes[i] {
			idMaps[i][n.ID] = next()
		}
	}
	fx.FootnoteMap, fx.EndnoteMap = idMaps[0], idMaps[1]

	for _, kind := range []NoteKind{Footnotes, Endnotes} {
		i := notesIndex(kind)
		if len(idMaps[i]) == 0 {
			continue
		}
		dst, src := c.dst.loadNotes(kind), c.src.loadNotes(kind)
		dstAttrs := dst.rootAttrs()
		attrs := *dstAttrs
		fx.Prefixes = nil
		if c.dst != c.src {
			attrs, fx.Prefixes = wml.MergeRootNamespaces(*dstAttrs, *src.rootAttrs())
		}
		fx.RelMap = c.RelMap(src.path, dst.path)
		out := make([]*wml.CT_FtnEdn, 0, len(pl.notes[i]))
		for _, n := range pl.notes[i] {
			cp, err := wml.CloneWith(n, fx)
			if err != nil {
				return fmt.Errorf("parts: apply sections: %s %d: %w", kind.role(), n.ID, err)
			}
			cp.ID = idMaps[i][n.ID]
			out = append(out, cp)
		}
		*dst.notes = append(*dst.notes, out...)
		*dstAttrs = attrs
		pl.copied[i] = out
	}
	return nil
}

// usedNoteIDs returns the ids a new note of kind must not take: every note
// of the part (separators included), the special notes the settings list,
// and every reference of the kind anywhere in the package, so a reference
// left without its note never starts pointing at a new one.
func (p *Package) usedNoteIDs(kind NoteKind) []int64 {
	var used []int64
	for _, n := range p.NoteList(kind) {
		used = append(used, n.ID)
	}
	if p.SetPart != nil && p.SetPart.ct != nil {
		used = append(used, p.SetPart.ct.NotePrIDs(kind == Endnotes)...)
	}
	var scan wml.IDScan
	if p.DocPart != nil {
		if body := p.DocPart.Body(); body != nil {
			wml.ScanBlocks(body.Children, &scan)
		}
	}
	for _, h := range p.UniqueHeaders() {
		wml.ScanBlocks(h.Part.ct.Children, &scan)
	}
	for _, f := range p.UniqueFooters() {
		wml.ScanBlocks(f.Part.ct.Children, &scan)
	}
	p.ScanNotes(&scan)
	mk := wml.MarkFootnoteRef
	if kind == Endnotes {
		mk = wml.MarkEndnoteRef
	}
	for _, r := range scan.Refs {
		if r.Kind == mk {
			used = append(used, r.ID)
		}
	}
	return used
}

// copyHdrFtr copies the planned header and footer parts and records their
// relationships with MapRel.
func (c *Copier) copyHdrFtr(pl *SectionPlan, fx *wml.CloneFixup) error {
	srcDoc, dstDoc := c.src.docPath, c.dst.docPath
	for _, hp := range pl.hf {
		key := hfKeyOf(hp.footer, hp.path)
		newID, done := c.hdrFtr[key]
		if !done {
			var dstPath string
			var setRoot func(kids []wml.BlockElement)
			attrs := slices.Clone(hp.attrs)
			if hp.footer {
				e := c.dst.AddFooterPart()
				newID, dstPath = e.RelID, e.path
				setRoot = func(kids []wml.BlockElement) {
					ct := new(wml.CT_Ftr)
					ct.Attrs, ct.Children = attrs, kids
					e.Part.ct = ct
				}
			} else {
				e := c.dst.AddHeaderPart()
				newID, dstPath = e.RelID, e.path
				setRoot = func(kids []wml.BlockElement) {
					ct := new(wml.CT_Hdr)
					ct.Attrs, ct.Children = attrs, kids
					e.Part.ct = ct
				}
			}
			// The copy is a part of its own whose root keeps the source
			// root's declarations, so prefixes need no renaming.
			fx.RelMap, fx.Prefixes = c.RelMap(hp.path, dstPath), nil
			kids := make([]wml.BlockElement, 0, len(hp.kids)+1)
			for _, b := range hp.kids {
				cp, err := wml.CloneWith(b, fx)
				if err != nil {
					return fmt.Errorf("parts: apply sections: %s: %w", hp.path, err)
				}
				kids = append(kids, cp)
			}
			// A header or footer ends with a paragraph (C3).
			if len(kids) == 0 {
				kids = append(kids, new(wml.CT_P))
			} else if _, ok := kids[len(kids)-1].(*wml.CT_P); !ok {
				kids = append(kids, new(wml.CT_P))
			}
			setRoot(kids)
			c.hdrFtr[key] = newID
		}
		for _, id := range hp.relIDs {
			c.MapRel(srcDoc, dstDoc, id, newID)
		}
	}
	for _, d := range pl.dangling {
		c.MapRel(srcDoc, dstDoc, d.id, c.blankPart(d.footer))
	}
	return nil
}

// blankPart returns the relationship id of an empty header (footer) part
// of the target, made on first use: what a section that shows none points
// at, so it does not inherit the header of the section before it.
func (c *Copier) blankPart(footer bool) string {
	i := 0
	if footer {
		i = 1
	}
	if c.blank[i] == "" {
		if footer {
			c.blank[i] = c.dst.AddFooterPart().RelID
		} else {
			c.blank[i] = c.dst.AddHeaderPart().RelID
		}
	}
	return c.blank[i]
}

// ── Placing the sections ────────────────────────────────────────────────────

// hfKey is one kind of header or footer reference.
type hfKey struct {
	footer bool
	typ    wml.HdrFtrType
}

var hfKeys = []hfKey{
	{false, wml.HdrFtrDefault}, {false, wml.HdrFtrFirst}, {false, wml.HdrFtrEven},
	{true, wml.HdrFtrDefault}, {true, wml.HdrFtrFirst}, {true, wml.HdrFtrEven},
}

// hfRefs maps each kind of reference to a relationship id; a missing key is
// "no header (footer) of that kind".
type hfRefs map[hfKey]string

// ownRefs returns the references a section names itself.
func ownRefs(s *wml.CT_SectPr) hfRefs {
	r := hfRefs{}
	if s == nil {
		return r
	}
	for _, h := range s.HeaderRefs() {
		r[hfKey{false, h.Type}] = h.RelID
	}
	for _, f := range s.FooterRefs() {
		r[hfKey{true, f.Type}] = f.RelID
	}
	return r
}

// effective returns, for each of a run of consecutive sections, the header
// and footer each kind of page shows: a section that names no reference of
// a kind inherits the previous section's (ECMA-376 Part 1, 17.10.5), and the
// first section of the run starts from none.
func effective(sects []*wml.CT_SectPr) []hfRefs {
	out := make([]hfRefs, len(sects))
	cur := hfRefs{}
	for i, s := range sects {
		next := maps.Clone(cur)
		for k, v := range ownRefs(s) {
			if v != "" {
				next[k] = v
			}
		}
		out[i], cur = next, next
	}
	return out
}

// fix makes section s show the headers and footers want gives, now that the
// section before it shows prev: it names a reference where inheriting would
// give another part, and an empty part where want has none but prev has one.
// It returns what s shows.
func (pl *SectionPlan) fix(s *wml.CT_SectPr, want, prev hfRefs) hfRefs {
	own := ownRefs(s)
	got := hfRefs{}
	for _, k := range hfKeys {
		w := want[k]
		switch {
		case w != "":
			if own[k] != w && (own[k] != "" || prev[k] != w) {
				s.SetHdrFtrRef(k.footer, k.typ, w)
			}
			got[k] = w
		case prev[k] != "":
			b := pl.c.blankPart(k.footer)
			if own[k] != b && (own[k] != "" || prev[k] != b) {
				s.SetHdrFtrRef(k.footer, k.typ, b)
			}
			got[k] = b
		case own[k] != "":
			s.RemoveHdrFtrRefs(k.footer, k.typ)
		}
	}
	return got
}

// sectionBreaks returns the indexes of the paragraphs among blocks that end
// a section (w:pPr/w:sectPr), and their section properties.
func sectionBreaks(blocks []wml.BlockElement) ([]int, []*wml.CT_SectPr) {
	var at []int
	var sects []*wml.CT_SectPr
	for i, b := range blocks {
		if p, ok := b.(*wml.CT_P); ok && p.PPr != nil && p.PPr.SectPr != nil {
			at = append(at, i)
			sects = append(sects, p.PPr.SectPr)
		}
	}
	return at, sects
}

// Place inserts blocks, the body content cloned with the fix-up
// ApplySections prepared, into the target body before index at
// (len(body) appends), and lays out the sections. It is the only step that
// changes the target's document tree, and it changes nothing when its checks
// fail.
//
// Under UseTarget the blocks hold no section breaks and simply join the
// target section they are placed in.
//
// Under KeepSource the result has, in order:
//
//   - the target's sections before the insertion point, unchanged. When the
//     point falls inside a target section X (after some of its content),
//     that first part of X now ends at a new section break holding a copy of
//     X's properties (on the paragraph before the point, or on a new empty
//     paragraph when that block is a table or other block), so it keeps its
//     page layout, headers and page-number restart;
//   - the source's sections: its own section breaks, then its final
//     section properties, as a section break on the last appended paragraph
//     (a new empty paragraph when the last block is a table, other block or
//     itself a section break). Header and footer references name the copied
//     parts;
//   - the rest of X, still governed by X's own section properties, and the
//     target's later sections. X's page numbering no longer restarts there
//     (w:pgNumType/@w:start goes to the first part): it continues.
//
// When nothing of X follows (content appended at the end of the body), the
// source's final section properties become the body's final ones, and X's,
// when X has content before the point, move to a section break ending it.
//
// A section that names no header (footer) of a kind inherits the previous
// section's. So that every section shows what it showed before, each
// appended section and the rest of X name their headers and footers
// explicitly where inheriting would give another part, and name an empty
// part where they showed none but would inherit one. When the target shows
// different headers on even pages and the source does not, the appended
// sections show their default header on even pages too.
func (pl *SectionPlan) Place(at int, blocks []wml.BlockElement) error {
	if pl.state != planApplied {
		return fmt.Errorf("%w: place", ErrSectionPlan)
	}
	dp := pl.c.dst.DocPart
	if dp == nil || dp.Body() == nil {
		return errors.New("parts: place sections: the target has no body")
	}
	body := dp.Body()
	if at < 0 || at > len(body.Children) {
		return fmt.Errorf("parts: place sections: index %d outside the body (%d blocks)", at, len(body.Children))
	}
	if len(blocks) == 0 {
		pl.state = planPlaced
		return nil
	}
	breaks, tgtSects := sectionBreaks(body.Children)
	j := sort.SearchInts(breaks, at) // the section X the point is in
	start := 0
	if j > 0 {
		start = breaks[j-1] + 1
	}
	pre := at > start                                  // X has content before the point
	post := j < len(breaks) || at < len(body.Children) // ... and after it
	var x *wml.CT_SectPr                               // X's properties
	if j < len(breaks) {
		x = tgtSects[j]
	} else {
		x = body.SectPr
	}

	keep := pl.opts.Mode == KeepSource
	var preSect *wml.CT_SectPr // the section break ending X's first part
	if keep && pre {
		switch {
		case !post && x != nil:
			preSect = x // moves: X's content is all before the point
		case x == nil:
			preSect = wml.DefaultSectPr()
		default:
			cp, err := wml.Clone(x)
			if err != nil {
				return fmt.Errorf("parts: place sections: %w", err)
			}
			cp.RemoveRevision()
			preSect = cp
		}
	}

	// Nothing below fails. The appended blocks are not in the document yet,
	// so editing them first is safe; the target's tree changes last.
	var copied []*wml.CT_SectPr
	var finalPara *wml.CT_P
	if keep {
		_, copied = sectionBreaks(blocks)
		copied = append(copied, pl.finalCopy)
		if post {
			last, ok := blocks[len(blocks)-1].(*wml.CT_P)
			if !ok || (last.PPr != nil && last.PPr.SectPr != nil) {
				last = new(wml.CT_P)
				finalPara = last
			}
			if last.PPr == nil {
				last.PPr = new(wml.CT_PPr)
			}
			last.PPr.SectPr = pl.finalCopy
		}
		all := append(append([]*wml.CT_SectPr(nil), tgtSects...), body.SectPr)
		tgtEff := effective(all)
		prev := hfRefs{}
		if pre {
			prev = tgtEff[j]
		} else if j > 0 {
			prev = tgtEff[j-1]
		}
		want := effective(copied)
		if pl.evenFromDefault {
			for _, w := range want {
				for _, footer := range []bool{false, true} {
					if d := w[hfKey{footer, wml.HdrFtrDefault}]; d != "" {
						w[hfKey{footer, wml.HdrFtrEven}] = d
					} else {
						delete(w, hfKey{footer, wml.HdrFtrEven})
					}
				}
			}
		}
		for m, s := range copied {
			prev = pl.fix(s, want[m], prev)
		}
		if post {
			if x == nil {
				x = wml.DefaultSectPr()
				body.SectPr = x
			}
			pl.fix(x, tgtEff[j], prev)
			if pre {
				x.RemovePageNumberRestart()
			}
		}
	}

	var pageBreak *wml.CT_P
	if pl.opts.PageBreakBefore {
		// Under UseTarget the content starts a new page by itself only at
		// the start of the body, or at the start of a section that starts
		// one (X's own type; a section without w:type starts a new page).
		newPage := at == 0 || (!pre && (x == nil || x.StartType() != "continuous"))
		if keep {
			newPage = at == 0 || copied[0].StartType() != "continuous"
		}
		if !newPage {
			if p, ok := blocks[0].(*wml.CT_P); ok {
				if p.PPr == nil {
					p.PPr = new(wml.CT_PPr)
				}
				on := true
				p.PPr.SetPageBreakBefore(&on)
			} else {
				pageBreak = pageBreakParagraph()
			}
		}
	}

	var prePara *wml.CT_P
	if preSect != nil {
		if p, ok := body.Children[at-1].(*wml.CT_P); ok {
			if p.PPr == nil {
				p.PPr = new(wml.CT_PPr)
			}
			p.PPr.SectPr = preSect
		} else {
			prePara = new(wml.CT_P)
			prePara.PPr = new(wml.CT_PPr)
			prePara.PPr.SectPr = preSect
		}
	}
	if keep && !post {
		body.SectPr = pl.finalCopy
	}

	ins := make([]wml.BlockElement, 0, len(blocks)+3)
	if prePara != nil {
		ins = append(ins, prePara)
	}
	if pageBreak != nil {
		ins = append(ins, pageBreak)
	}
	ins = append(ins, blocks...)
	if finalPara != nil {
		ins = append(ins, finalPara)
	}
	body.Children = slices.Insert(body.Children, at, ins...)
	pl.state = planPlaced
	return nil
}

// pageBreakParagraph returns a paragraph holding only a page break.
func pageBreakParagraph() *wml.CT_P {
	br := new(wml.CT_Br)
	br.Type = "page"
	r := new(wml.CT_R)
	r.Children = []wml.RunContentElement{br}
	p := new(wml.CT_P)
	p.Children = []wml.InlineElement{r}
	return p
}
