package parts

import (
	"encoding/xml"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// Copying styles from one package into another (document append, P3c.11b).
//
// Planning and applying are separate steps, because styles and lists refer
// to each other: a paragraph style can carry a list (w:pPr/w:numPr/w:numId),
// and a list definition names styles (w:styleLink, w:numStyleLink,
// w:lvl/w:pStyle). A merge plans styles (PlanStyles), then lists (using
// StylePlan.NumIDs), then applies styles with the list id map and lists with
// the style map (StylePlan.Map), and only then clones the content with both.
//
// Latent styles and w:docDefaults are never copied: copied content takes the
// target's document defaults (font, size, spacing), and paragraphs, runs and
// tables without a style take the target's default styles.

// StyleConflict chooses what happens to a style the copied content uses when
// the target already has a style with its id (or an equivalent one).
type StyleConflict int

const (
	// KeepTarget maps the source style to the target's: the copied content
	// takes the target's look. A source style is equivalent to a target
	// style of the same type with the same id, else with the same display
	// name (ignoring case), else when both are the default style of their
	// type: the rules Styles.EnsureBuiltin uses, so a German template's
	// "Standard" stands for "Normal".
	KeepTarget StyleConflict = iota
	// RenameSource copies the source style under a new id (Heading1_2) so
	// the copied content keeps its look. A display name the target already
	// uses gets the same kind of suffix: Word refuses a file in which two
	// styles share a name. The source's default styles still map to the
	// target's, since content without a style takes those anyway.
	RenameSource
)

// ErrStalePlan is returned (wrapped) by ApplyStyles for a plan made by
// another Copier, applied before, or whose new ids the target has taken
// since it was made.
var ErrStalePlan = errors.New("parts: stale style plan")

// StylePlan is what PlanStyles worked out: which source styles map to target
// styles and which are copied, under which ids. Nothing in the target
// changes until ApplyStyles.
type StylePlan struct {
	// Map gives the target style id for every source style id the copy
	// uses (mapped or copied), for wml.CloneFixup.StyleMap. Ids the source
	// does not define are not in it (see Missing).
	Map map[string]string
	// Copies lists the styles ApplyStyles adds to the target, in the order
	// they were found.
	Copies []StyleCopy
	// NumIDs lists the source list ids (w:numId) the copy needs: the ones
	// the content refers to and the ones the copied styles carry, in the
	// order found. Lists are planned from these; ApplyStyles renumbers the
	// copied styles' ids with the resulting map.
	NumIDs []int64
	// Missing lists, sorted, the style ids that the content, a list or a
	// copied style's basedOn/next/link refers to but the source does not
	// define. Content references to them are left as they are (they were
	// already dangling); a copied style's reference to one is dropped.
	Missing []string

	copier    *Copier
	rootAttrs []xml.Attr        // merged styles root attributes; nil when unchanged
	prefixes  map[string]string // prefix renames for the copies (CloneFixup.Prefixes)
	applied   bool
}

// StyleCopy is one style a StylePlan copies into the target.
type StyleCopy struct {
	// SrcID is the style's id in the source.
	SrcID string
	// ID and Name are the copy's id and display name: the source's, or with
	// a "_N" suffix where the target (or an earlier copy) uses them.
	ID, Name string
	// BasedOn, Next and Link are the copy's references, as target ids; ""
	// drops one. Link is kept only when its partner is copied too (a link
	// to a target style would not be returned), and a basedOn that would
	// close a cycle is dropped.
	BasedOn, Next, Link string

	src *wml.CT_Style
}

// stylesOf returns p's styles tree, or an empty one.
func stylesOf(p *Package) *wml.CT_Styles {
	if p.StyPart == nil || p.StyPart.styles == nil {
		return new(wml.CT_Styles)
	}
	return p.StyPart.styles
}

// PlanStyles works out how the styles that copied content uses get into the
// target: refs holds what the content refers to (wml.StyleRefs over the
// blocks to copy). It follows every style the plan copies through its
// basedOn, next and link, and through the lists the content and the copied
// styles use (w:styleLink, w:numStyleLink and level w:pStyle of their list
// definitions), so the copy refers only to styles the target will have.
func (c *Copier) PlanStyles(refs *wml.StyleRefs, conflict StyleConflict) (*StylePlan, error) {
	if conflict != KeepTarget && conflict != RenameSource {
		return nil, fmt.Errorf("parts: plan styles: unknown conflict rule %d", conflict)
	}
	if refs == nil {
		refs = new(wml.StyleRefs)
	}
	dst, src := stylesOf(c.dst), stylesOf(c.src)
	pl := &StylePlan{
		Map: map[string]string{}, Copies: nil, NumIDs: nil, Missing: nil,
		copier: c, rootAttrs: nil, prefixes: nil, applied: false,
	}

	takenID, takenName := map[string]bool{}, map[string]bool{}
	for _, s := range dst.Styles {
		takenID[strings.ToLower(s.StyleID)] = true
		if s.Name != "" {
			takenName[strings.ToLower(s.Name)] = true
		}
	}

	var queue []string
	missing := map[string]bool{}
	var found wml.StyleRefs // every list id, and the styles found through lists
	addNum := func(id int64) error {
		n := len(found.NumIDs)
		found.AddNum(id)
		if len(found.NumIDs) == n {
			return nil // 0, or seen before
		}
		if c.src.NumPart == nil || c.src.NumPart.ct == nil {
			return nil
		}
		num := c.src.NumPart.ct.NumByID(id)
		if num == nil {
			return nil
		}
		var lr wml.StyleRefs
		if an := c.src.NumPart.ct.AbstractNumByID(num.AbstractNumID); an != nil {
			if err := lr.Scan(an); err != nil {
				return err
			}
		}
		if err := lr.Scan(num); err != nil { // level overrides can name a pStyle
			return err
		}
		queue = append(queue, lr.Styles...)
		return nil
	}

	queue = append(queue, refs.Styles...)
	for _, id := range refs.NumIDs {
		if err := addNum(id); err != nil {
			return nil, fmt.Errorf("parts: plan styles: %w", err)
		}
	}
	for i := 0; i < len(queue); i++ {
		id := queue[i]
		if _, done := pl.Map[id]; done || missing[id] {
			continue
		}
		s := src.ByID(id)
		if s == nil {
			missing[id] = true
			continue
		}
		if t := equivalentStyle(dst, s, conflict); t != nil {
			pl.Map[id] = t.StyleID
			continue
		}
		cp := StyleCopy{SrcID: id, ID: "", Name: "", BasedOn: "", Next: "", Link: "", src: s}
		cp.ID, cp.Name = freeStyleName(s.StyleID, s.Name, takenID, takenName)
		takenID[strings.ToLower(cp.ID)] = true
		if cp.Name != "" {
			takenName[strings.ToLower(cp.Name)] = true
		}
		pl.Map[id] = cp.ID
		pl.Copies = append(pl.Copies, cp)

		for _, ref := range []string{s.BasedOn(), s.Next(), s.Link()} {
			if ref != "" {
				queue = append(queue, ref)
			}
		}
		var sr wml.StyleRefs
		if err := sr.Scan(s); err != nil {
			return nil, fmt.Errorf("parts: plan styles: %w", err)
		}
		queue = append(queue, sr.Styles...)
		for _, n := range sr.NumIDs {
			if err := addNum(n); err != nil {
				return nil, fmt.Errorf("parts: plan styles: %w", err)
			}
		}
	}
	pl.NumIDs = found.NumIDs

	pl.resolveLinks(missing)
	for id := range missing {
		pl.Missing = append(pl.Missing, id)
	}
	slices.Sort(pl.Missing)

	if len(pl.Copies) > 0 && c.dst != c.src {
		attrs, prefixes := wml.MergeRootNamespaces(dst.Attrs, src.Attrs)
		pl.rootAttrs, pl.prefixes = attrs, prefixes
	}
	return pl, nil
}

// resolveLinks sets each copy's basedOn, next and link to target ids, and
// drops the basedOn that closes a cycle. A reference to a style the source
// lacks is recorded in missing.
func (pl *StylePlan) resolveLinks(missing map[string]bool) {
	copied := map[string]int{} // new id → index in Copies
	for i, cp := range pl.Copies {
		copied[cp.ID] = i
	}
	resolve := func(ref string) string {
		if ref == "" {
			return ""
		}
		to, ok := pl.Map[ref]
		if !ok {
			missing[ref] = true
		}
		return to
	}
	for i := range pl.Copies {
		cp := &pl.Copies[i]
		cp.BasedOn = resolve(cp.src.BasedOn())
		cp.Next = resolve(cp.src.Next())
		if link := resolve(cp.src.Link()); link != "" {
			if _, ok := copied[link]; ok {
				cp.Link = link
			}
		}
	}
	// A basedOn chain can only loop through copies: target styles never
	// name a copy. Walking from each copy in turn, a chain that comes back
	// to its start loses that start's basedOn; every cycle is broken at its
	// first copy in plan order.
	for i := range pl.Copies {
		seen := map[int]bool{}
		for cur, ok := i, true; ok && !seen[cur]; {
			seen[cur] = true
			cur, ok = copied[pl.Copies[cur].BasedOn]
			if ok && cur == i {
				pl.Copies[i].BasedOn = ""
				break
			}
		}
	}
}

// equivalentStyle returns the target style the source style s maps to under
// conflict, or nil when s is to be copied.
//
// Under KeepTarget it follows Styles.EnsureBuiltin's matching (docx
// findBuiltin): same id, else same type and display name ignoring case,
// else both the default style of their type; unlike EnsureBuiltin, an id
// match needs the same type too, as a paragraph cannot take a character
// style. Under RenameSource only the default styles map (and, when a
// document is appended to itself, each style to itself).
func equivalentStyle(dst *wml.CT_Styles, s *wml.CT_Style, conflict StyleConflict) *wml.CT_Style {
	if t := dst.ByID(s.StyleID); t != nil && t.Type == s.Type && (t == s || conflict == KeepTarget) {
		return t
	}
	if conflict == KeepTarget && s.Name != "" {
		for _, t := range dst.Styles {
			if t.Type == s.Type && strings.EqualFold(t.Name, s.Name) {
				return t
			}
		}
	}
	if s.Default {
		for _, t := range dst.Styles {
			if t.Type == s.Type && t.Default {
				return t
			}
		}
	}
	return nil
}

// freeStyleName returns id and name, each with a "_N" suffix when it is
// taken (ids and names compare ignoring case; an empty name is never
// taken). When both need one they get the same N.
func freeStyleName(id, name string, takenID, takenName map[string]bool) (string, string) {
	idFree := !takenID[strings.ToLower(id)]
	nameFree := name == "" || !takenName[strings.ToLower(name)]
	if idFree && nameFree {
		return id, name
	}
	for n := 2; ; n++ {
		sfx := "_" + strconv.Itoa(n)
		cid, cname := id, name
		if !idFree {
			cid = id + sfx
		}
		if !nameFree {
			cname = name + sfx
		}
		if !takenID[strings.ToLower(cid)] && (cname == "" || !takenName[strings.ToLower(cname)]) {
			return cid, cname
		}
	}
}

// ApplyStyles adds the styles pl copies to the target's styles part, and the
// source styles root's namespace declarations they may need. numMap
// renumbers the w:numId the copies carry (the list plan's map, for
// wml.CloneFixup.NumMap); nil leaves them unchanged.
//
// Each copy is the source style with its new id and name, its basedOn,
// next and link as planned, w:default removed (the target keeps its own
// defaults), and tracked changes removed from its paragraph and run
// properties (their ids belong to the source). Nothing is added unless every
// copy succeeds. Package.Snapshot covers the result: Restore drops the
// copies and puts the root's attributes back.
func (c *Copier) ApplyStyles(pl *StylePlan, numMap map[int64]int64) error {
	if pl.copier != c {
		return fmt.Errorf("%w: made by another copier", ErrStalePlan)
	}
	if pl.applied {
		return fmt.Errorf("%w: applied already", ErrStalePlan)
	}
	if len(pl.Copies) == 0 {
		pl.applied = true
		return nil
	}
	dst := stylesOf(c.dst)
	if c.dst.StyPart == nil || c.dst.StyPart.styles == nil {
		return fmt.Errorf("%w: the target has no styles part", ErrStalePlan)
	}
	for _, s := range dst.Styles {
		for _, cp := range pl.Copies {
			if strings.EqualFold(s.StyleID, cp.ID) {
				return fmt.Errorf("%w: the target has a style %q now", ErrStalePlan, s.StyleID)
			}
		}
	}
	fx := &wml.CloneFixup{
		StripParaIDs:       false,
		DropBookmarks:      false,
		DropCommentAnchors: false,
		DropSectPr:         false,
		NextDocPrID:        nil,
		Revisions:          nil,
		RenumberBookmarks:  false,
		BookmarkNames:      nil,
		RelMap:             nil,
		StyleMap:           pl.Map,
		NumMap:             numMap,
		Prefixes:           pl.prefixes,
		FootnoteMap:        nil,
		EndnoteMap:         nil,
		DroppedComments:    0,
		NoteRefs:           0,
		DroppedNoteRefs:    0,
		DroppedRels:        0,
	}
	added := make([]*wml.CT_Style, 0, len(pl.Copies))
	for _, cp := range pl.Copies {
		s, err := wml.CloneWith(cp.src, fx)
		if err != nil {
			return fmt.Errorf("parts: apply styles: %w", err)
		}
		s.StyleID, s.Name, s.Default = cp.ID, cp.Name, false
		s.SetBasedOn(cp.BasedOn)
		s.SetNext(cp.Next)
		s.SetLink(cp.Link)
		if s.PPr != nil {
			s.PPr.RemoveRevision()
		}
		if s.RPr != nil {
			s.RPr.RemoveRevision()
		}
		added = append(added, s)
	}
	dst.Styles = append(dst.Styles, added...)
	if pl.rootAttrs != nil {
		dst.Attrs = pl.rootAttrs
	}
	pl.applied = true
	return nil
}
