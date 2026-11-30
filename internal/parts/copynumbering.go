package parts

import (
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/theAstiv/docx-go/internal/oxml/raw"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// Copying list definitions from one package into another (document append
// and merge). Content refers to a list by w:numId; a w:num names its
// w:abstractNum and may override levels; an abstractNum may name pictures
// (w:numPicBullet) and styles: the numbering style it defines (w:styleLink),
// the numbering style whose definition it uses (w:numStyleLink), and the
// paragraph style of each level (w:pStyle). Every one of these ids is the
// source package's, and each copied definition gets a new one in the target.
//
// Copying is planned, then applied, because styles and numbering refer to
// each other: a paragraph style's w:numPr names a num, and an abstractNum
// names styles. The caller plans both, then applies styles with the plan's
// NumMap and numbering with the style plan's id map.

// ErrNumberingChanged is returned (wrapped) by NumberingPlan.Apply when the
// target's numbering gained an id the plan allocated since it was made.
var ErrNumberingChanged = errors.New("parts: numbering changed since the copy was planned")

// NumPath returns the stored path of the numbering part (e.g.
// "word/numbering.xml"), the source of its relationships (picture bullets),
// or "" when the package has none.
func (p *Package) NumPath() string { return p.numPath }

// NumberingPlan is the copy of a source package's list definitions into a
// target package, worked out by Copier.PlanNumbering and written by Apply.
// Nothing changes in either package until Apply.
type NumberingPlan struct {
	c *Copier
	// nums, abstracts and pics are the definitions to copy, in the order
	// they were reached, with their new ids.
	nums      []numCopy
	abstracts []absCopy
	pics      []picCopy
	numMap    map[int64]int64
	absMap    map[int64]int64
	picMap    map[int64]int64
	styleRefs map[string]bool
}

type numCopy struct {
	src   *wml.CT_Num
	newID int64
}

type absCopy struct {
	src   *wml.CT_AbstractNum
	newID int64
	nsid  string
}

type picCopy struct {
	src   *raw.RawElement
	newID int64
}

// PlanNumbering works out the copy of the list definitions that numIDs (the
// w:numId values of the content being copied, and of the styles being
// copied with it) refer to, with everything those refer to in turn:
//
//   - each w:num, under a new numId, keeping its level overrides
//     (w:lvlOverride, w:startOverride);
//   - its w:abstractNum, copied once however many nums share it, under a new
//     abstractNumId and a new w:nsid (Word joins lists whose definitions
//     share an nsid, so a copy keeping it would continue a target list);
//   - the picture bullets the levels use (w:numPicBullet), under new ids;
//   - through the styles the definition names (w:numStyleLink, w:styleLink,
//     level w:pStyle), the num each such source style's w:numPr names, so
//     that a copied style's numPr can be renumbered too.
//
// numId 0 ("no numbering") maps to 0. So does an id the source does not
// define, or whose num names a missing abstractNum: content referring to it
// shows no numbering in the source, and must not pick up a target list.
//
// The new ids are free in the target as it is now; nothing may add list
// definitions to it before Apply.
func (c *Copier) PlanNumbering(numIDs []int64) *NumberingPlan {
	pl := &NumberingPlan{
		c:         c,
		nums:      nil,
		abstracts: nil,
		pics:      nil,
		numMap:    map[int64]int64{0: 0},
		absMap:    map[int64]int64{},
		picMap:    map[int64]int64{},
		styleRefs: map[string]bool{},
	}
	var srcN, dstN *wml.CT_Numbering
	if c.src.NumPart != nil {
		srcN = c.src.NumPart.CT()
	}
	if c.dst.NumPart != nil {
		dstN = c.dst.NumPart.CT()
	}
	var usedNums, usedAbs, usedPics []int64
	nsids := map[string]bool{}
	if dstN != nil {
		for _, n := range dstN.Nums {
			usedNums = append(usedNums, n.NumID)
		}
		for _, a := range dstN.AbstractNums {
			usedAbs = append(usedAbs, a.AbstractNumID)
			if v := a.NSID(); v != "" {
				nsids[strings.ToUpper(v)] = true
			}
		}
		for _, r := range dstN.PicBullets() {
			if id, ok := wml.PicBulletID(r); ok {
				usedPics = append(usedPics, id)
			}
		}
	}
	nextNum := wml.NewIDAllocator(usedNums, 1, math.MaxInt32)
	nextAbs := wml.NewIDAllocator(usedAbs, 0, math.MaxInt32)
	nextPic := wml.NewIDAllocator(usedPics, 0, math.MaxInt32)

	var srcStyles *wml.CT_Styles
	if c.src.StyPart != nil {
		srcStyles = c.src.StyPart.Styles()
	}

	var visitNum func(id int64)
	pics := func(ids []int64) {
		for _, id := range ids {
			if _, done := pl.picMap[id]; done || srcN == nil {
				continue
			}
			for _, r := range srcN.PicBullets() {
				if got, ok := wml.PicBulletID(r); ok && got == id {
					newID := nextPic()
					pl.picMap[id] = newID
					pl.pics = append(pl.pics, picCopy{src: r, newID: newID})
					break
				}
			}
		}
	}
	styles := func(ids ...string) {
		for _, id := range ids {
			if id == "" || pl.styleRefs[id] {
				continue
			}
			pl.styleRefs[id] = true
			if n := styleNumID(srcStyles, id); n != nil {
				visitNum(*n)
			}
		}
	}
	visitAbs := func(a *wml.CT_AbstractNum) int64 {
		if id, done := pl.absMap[a.AbstractNumID]; done {
			return id
		}
		newID := nextAbs()
		pl.absMap[a.AbstractNumID] = newID
		pl.abstracts = append(pl.abstracts, absCopy{src: a, newID: newID, nsid: newNSID(nsids, a.NSID(), newID)})
		pics(a.PicBulletIDs())
		styles(a.StyleLink(), a.NumStyleLink())
		styles(a.LvlStyles()...)
		return newID
	}
	visitNum = func(id int64) {
		if _, done := pl.numMap[id]; done {
			return
		}
		var num *wml.CT_Num
		var abs *wml.CT_AbstractNum
		if srcN != nil {
			num = srcN.NumByID(id)
		}
		if num != nil {
			abs = srcN.AbstractNumByID(num.AbstractNumID)
		}
		if abs == nil {
			pl.numMap[id] = 0
			return
		}
		newID := nextNum()
		pl.numMap[id] = newID // before visiting: a style may lead back here
		pl.nums = append(pl.nums, numCopy{src: num, newID: newID})
		visitAbs(abs)
		pics(num.PicBulletIDs())
		styles(num.LvlStyles()...)
	}
	for _, id := range numIDs {
		visitNum(id)
	}
	return pl
}

// styleNumID returns the numId of the w:numPr the source style id carries,
// itself or through its w:basedOn chain, or nil.
func styleNumID(styles *wml.CT_Styles, id string) *int64 {
	if styles == nil {
		return nil
	}
	seen := map[string]bool{}
	for id != "" && !seen[id] {
		seen[id] = true
		st := styles.ByID(id)
		if st == nil {
			return nil
		}
		if st.PPr != nil {
			if n := st.PPr.NumID(); n != nil {
				return n
			}
		}
		id = st.BasedOn()
	}
	return nil
}

// newNSID returns an nsid (8 hex digits) no definition in used has, and
// records it. It is derived from the source nsid and the new abstractNumId,
// so the same copy gives the same output.
func newNSID(used map[string]bool, srcNSID string, absID int64) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.ToUpper(srcNSID) + ":" + strconv.FormatInt(absID, 10)))
	v := h.Sum32()
	for {
		s := fmt.Sprintf("%08X", v)
		if v != 0 && !used[s] {
			used[s] = true
			return s
		}
		v++
	}
}

// NumMap returns the new numId of every numId the plan was given or reached
// (0 for ids that map to no numbering), for wml.CloneFixup.NumMap when
// copying content and styles. The caller must not change it.
func (pl *NumberingPlan) NumMap() map[int64]int64 { return pl.numMap }

// StyleRefs returns the source style ids the copied definitions name
// (w:styleLink, w:numStyleLink and level w:pStyle), sorted. A style copy
// should include them: a numbering style is referred to only from here.
func (pl *NumberingPlan) StyleRefs() []string {
	out := make([]string, 0, len(pl.styleRefs))
	for id := range pl.styleRefs {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// Empty reports whether the plan copies nothing.
func (pl *NumberingPlan) Empty() bool { return len(pl.nums) == 0 }

// NumberingCopyOptions are the settings of NumberingPlan.Apply.
type NumberingCopyOptions struct {
	// StyleMap renames source style ids to the ids the copied styles have in
	// the target (w:styleLink, w:numStyleLink, level w:pStyle and w:rStyle).
	// Ids it does not hold are kept; nil keeps them all.
	StyleMap map[string]string
	// NextDocPrID, when set, gives a drawing in a copied picture bullet a
	// fresh wp:docPr id.
	NextDocPrID func() int64
}

// ApplyNumbering is pl.Apply with only a style map (StylePlan.Map; nil keeps
// style ids unchanged), the counterpart of ApplyStyles. pl must come from c.
func (c *Copier) ApplyNumbering(pl *NumberingPlan, styleMap map[string]string) error {
	if pl.c != c {
		return fmt.Errorf("%w: the plan belongs to another copier", ErrNumberingChanged)
	}
	return pl.Apply(NumberingCopyOptions{StyleMap: styleMap, NextDocPrID: nil})
}

// Apply writes the planned copy into the target: picture bullets (with
// their images, copied through the Copier), abstract numbering definitions
// and nums, after the target's own, in schema order. The target gets a
// numbering part if it has none, and the source numbering root's namespace
// declarations it lacks.
//
// A copied abstractNum whose w:styleLink (after StyleMap) names a numbering
// style that a target definition already defines loses its w:styleLink: the
// target keeps one definition per numbering style, and the target's wins,
// as the target's style does when a style copy keeps the target's.
//
// Package.Snapshot covers everything Apply changes.
func (pl *NumberingPlan) Apply(opts NumberingCopyOptions) error {
	if pl.Empty() {
		return nil
	}
	c := pl.c
	if dst := c.dst.NumPart; dst != nil {
		ct := dst.CT()
		for _, n := range pl.nums {
			if ct.NumByID(n.newID) != nil {
				return fmt.Errorf("%w: numId %d", ErrNumberingChanged, n.newID)
			}
		}
		for _, a := range pl.abstracts {
			if ct.AbstractNumByID(a.newID) != nil {
				return fmt.Errorf("%w: abstractNumId %d", ErrNumberingChanged, a.newID)
			}
		}
		for _, r := range ct.PicBullets() {
			if id, ok := wml.PicBulletID(r); ok && slices.ContainsFunc(pl.pics, func(p picCopy) bool { return p.newID == id }) {
				return fmt.Errorf("%w: numPicBulletId %d", ErrNumberingChanged, id)
			}
		}
	}
	srcN := c.src.NumPart.CT()
	dstN := c.dst.EnsureNumberingPart().CT()
	attrs, prefixes := wml.MergeRootNamespaces(dstN.Attrs, srcN.Attrs)
	fx := &wml.CloneFixup{
		StripParaIDs:       false,
		DropBookmarks:      false,
		DropCommentAnchors: false,
		DropSectPr:         false,
		NextDocPrID:        opts.NextDocPrID,
		Revisions:          nil,
		RenumberBookmarks:  false,
		BookmarkNames:      nil,
		RelMap:             c.RelMap(c.src.numPath, c.dst.numPath),
		StyleMap:           opts.StyleMap,
		NumMap:             nil,
		Prefixes:           prefixes,
		FootnoteMap:        nil,
		EndnoteMap:         nil,
		DroppedComments:    0,
		NoteRefs:           0,
		DroppedNoteRefs:    0,
		DroppedRels:        0,
	}
	picMap := func(old int64) (int64, bool) {
		id, ok := pl.picMap[old]
		return id, ok
	}

	// VML shape ids must be unique within the part.
	shapeIDs := map[string]bool{}
	for _, r := range dstN.PicBullets() {
		wml.VMLShapeIDs(r, shapeIDs)
	}
	pics := make([]*raw.RawElement, 0, len(pl.pics))
	for _, p := range pl.pics {
		cp, err := wml.CloneWith(p.src, fx)
		if err != nil {
			return fmt.Errorf("parts: copy numbering: picture bullet: %w", err)
		}
		wml.SetPicBulletID(cp, p.newID)
		wml.RenameVMLShapeIDs(cp, shapeIDs)
		pics = append(pics, cp)
	}
	defined := map[string]bool{}
	for _, a := range dstN.AbstractNums {
		if l := a.StyleLink(); l != "" {
			defined[l] = true
		}
	}
	abstracts := make([]*wml.CT_AbstractNum, 0, len(pl.abstracts))
	for _, a := range pl.abstracts {
		cp, err := wml.CloneWith(a.src, fx)
		if err != nil {
			return fmt.Errorf("parts: copy numbering: abstractNum %d: %w", a.src.AbstractNumID, err)
		}
		cp.AbstractNumID = a.newID
		cp.SetNSID(a.nsid)
		cp.RemoveDurableID()
		cp.RemapPicBullets(picMap)
		// The clone renamed w:styleLink and w:numStyleLink through StyleMap.
		if l := cp.StyleLink(); l != "" {
			if defined[l] {
				cp.SetStyleLink("")
			} else {
				defined[l] = true
			}
		}
		abstracts = append(abstracts, cp)
	}
	nums := make([]*wml.CT_Num, 0, len(pl.nums))
	for _, n := range pl.nums {
		cp, err := wml.CloneWith(n.src, fx)
		if err != nil {
			return fmt.Errorf("parts: copy numbering: num %d: %w", n.src.NumID, err)
		}
		cp.NumID = n.newID
		cp.AbstractNumID = pl.absMap[n.src.AbstractNumID]
		cp.RemoveDurableID()
		cp.RemapPicBullets(picMap)
		nums = append(nums, cp)
	}

	for _, p := range pics {
		dstN.AddPicBullet(p)
	}
	dstN.AbstractNums = append(dstN.AbstractNums, abstracts...)
	dstN.Nums = append(dstN.Nums, nums...)
	dstN.Attrs = attrs
	return nil
}
