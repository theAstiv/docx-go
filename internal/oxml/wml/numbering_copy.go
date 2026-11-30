package wml

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/raw"
)

// Accessors used when list definitions are copied into another package
// (document append and merge, parts/copynumbering.go). The numbering types
// keep most children raw; these read and rewrite the few that name other
// definitions: w:nsid, w:styleLink, w:numStyleLink, w:lvlPicBulletId, and the
// w:numPicBullet pictures.

// NumIDsInBlocks returns the w:numId values blocks refer to, in typed and raw
// content alike (paragraphs in cells, content controls, text boxes, and the
// old properties of a tracked w:pPrChange), sorted and without duplicates.
func NumIDsInBlocks(blocks []BlockElement) ([]int64, error) {
	seen := map[int64]bool{}
	var buf bytes.Buffer
	for _, b := range blocks {
		buf.Reset()
		enc := xml.NewEncoder(&buf)
		if err := b.MarshalXML(enc, xml.StartElement{}); err != nil {
			return nil, fmt.Errorf("wml: numIds: %w", err)
		}
		if err := enc.Flush(); err != nil {
			return nil, fmt.Errorf("wml: numIds: %w", err)
		}
		d := xml.NewDecoder(bytes.NewReader(buf.Bytes()))
		for {
			tok, err := d.Token()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, fmt.Errorf("wml: numIds: %w", err)
			}
			se, ok := tok.(xml.StartElement)
			if !ok || se.Name != ns.Qn("w:numId") {
				continue
			}
			if n := parseInt64Ptr(strings.TrimSpace(attrNS(se.Attr, ns.W, "val"))); n != nil {
				seen[*n] = true
			}
		}
	}
	out := make([]int64, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	slices.Sort(out)
	return out, nil
}

// ── CT_AbstractNum ───────────────────────────────────────────────────────────

// NSID returns w:nsid/@w:val, the identifier Word uses to tell whether two
// abstract numbering definitions are the same list, or "".
func (a *CT_AbstractNum) NSID() string { return rawGetStr(a.rawMeta, ns.Qn("w:nsid")) }

// SetNSID sets w:nsid/@w:val, adding w:nsid first in the sequence when it is
// absent.
func (a *CT_AbstractNum) SetNSID(v string) {
	for _, c := range a.rawMeta {
		if c.QName == ns.Qn("w:nsid") {
			setAttrInSlice(&c.Attrs, ns.Qn("w:val"), v)
			return
		}
	}
	el := &raw.RawElement{QName: ns.Qn("w:nsid"), Attrs: []xml.Attr{{Name: ns.Qn("w:val"), Value: v}}, Children: nil}
	a.rawMeta = slices.Insert(a.rawMeta, 0, el)
}

// StyleLink returns w:styleLink/@w:val: the numbering style this definition
// is the definition of, or "".
func (a *CT_AbstractNum) StyleLink() string { return rawGetStr(a.rawMeta, ns.Qn("w:styleLink")) }

// NumStyleLink returns w:numStyleLink/@w:val: the numbering style whose
// definition this one uses in place of its own levels, or "".
func (a *CT_AbstractNum) NumStyleLink() string {
	return rawGetStr(a.rawMeta, ns.Qn("w:numStyleLink"))
}

// SetStyleLink sets w:styleLink/@w:val; "" removes the element. A present
// element keeps its place; StyleLink is only ever renamed or removed.
func (a *CT_AbstractNum) SetStyleLink(id string) { rawSetStr(&a.rawMeta, ns.Qn("w:styleLink"), id) }

// SetNumStyleLink sets w:numStyleLink/@w:val; "" removes the element.
func (a *CT_AbstractNum) SetNumStyleLink(id string) {
	rawSetStr(&a.rawMeta, ns.Qn("w:numStyleLink"), id)
}

// LvlStyles returns the w:pStyle ids the levels name, in level order.
func (a *CT_AbstractNum) LvlStyles() []string {
	var out []string
	for _, l := range a.Lvls {
		if s := rawGetStr(l.rawBody, ns.Qn("w:pStyle")); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// PicBulletIDs returns the w:lvlPicBulletId values the levels name.
func (a *CT_AbstractNum) PicBulletIDs() []int64 {
	var out []int64
	for _, l := range a.Lvls {
		out = append(out, l.picBulletIDs()...)
	}
	return out
}

// RemapPicBullets rewrites each w:lvlPicBulletId through f; a reference f
// reports false for is removed (the level then shows its text bullet).
func (a *CT_AbstractNum) RemapPicBullets(f func(old int64) (int64, bool)) {
	for _, l := range a.Lvls {
		l.remapPicBullets(f)
	}
}

// RemoveDurableID removes w16cid:durableId, an optional identifier that must
// be unique when present.
func (a *CT_AbstractNum) RemoveDurableID() { a.attrs = withoutDurableID(a.attrs) }

// ── CT_Num ───────────────────────────────────────────────────────────────────

// LvlStyles returns the w:pStyle ids the level overrides name.
func (n *CT_Num) LvlStyles() []string {
	var out []string
	for _, o := range n.LvlOverrides {
		if o.Lvl != nil {
			if s := rawGetStr(o.Lvl.rawBody, ns.Qn("w:pStyle")); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

// PicBulletIDs returns the w:lvlPicBulletId values the level overrides name.
func (n *CT_Num) PicBulletIDs() []int64 {
	var out []int64
	for _, o := range n.LvlOverrides {
		if o.Lvl != nil {
			out = append(out, o.Lvl.picBulletIDs()...)
		}
	}
	return out
}

// RemapPicBullets is CT_AbstractNum.RemapPicBullets for the level overrides.
func (n *CT_Num) RemapPicBullets(f func(old int64) (int64, bool)) {
	for _, o := range n.LvlOverrides {
		if o.Lvl != nil {
			o.Lvl.remapPicBullets(f)
		}
	}
}

// RemoveDurableID removes w16cid:durableId.
func (n *CT_Num) RemoveDurableID() { n.attrs = withoutDurableID(n.attrs) }

// ── CT_Lvl ───────────────────────────────────────────────────────────────────

func (l *CT_Lvl) picBulletIDs() []int64 {
	var out []int64
	for _, c := range l.rawBody {
		if c.QName == ns.Qn("w:lvlPicBulletId") {
			if v := parseInt64Ptr(strings.TrimSpace(wAttr(c.Attrs, "val"))); v != nil {
				out = append(out, *v)
			}
		}
	}
	return out
}

func (l *CT_Lvl) remapPicBullets(f func(old int64) (int64, bool)) {
	kept := l.rawBody[:0]
	for _, c := range l.rawBody {
		if c.QName == ns.Qn("w:lvlPicBulletId") {
			v := parseInt64Ptr(strings.TrimSpace(wAttr(c.Attrs, "val")))
			if v == nil {
				continue
			}
			id, ok := f(*v)
			if !ok {
				continue
			}
			setAttrInSlice(&c.Attrs, ns.Qn("w:val"), strconv.FormatInt(id, 10))
		}
		kept = append(kept, c)
	}
	clear(l.rawBody[len(kept):])
	l.rawBody = kept
}

func withoutDurableID(attrs []xml.Attr) []xml.Attr {
	return slices.DeleteFunc(attrs, func(a xml.Attr) bool {
		return a.Name.Space == ns.W16CID && a.Name.Local == "durableId"
	})
}

// ── CT_Numbering ─────────────────────────────────────────────────────────────

// PicBullets returns the w:numPicBullet elements (picture bullets), which
// the schema places before the abstract numbering definitions.
func (n *CT_Numbering) PicBullets() []*raw.RawElement {
	var out []*raw.RawElement
	for _, r := range n.rawPre {
		if r.QName == ns.Qn("w:numPicBullet") {
			out = append(out, r)
		}
	}
	return out
}

// PicBulletID returns the w:numPicBulletId of a w:numPicBullet element.
func PicBulletID(r *raw.RawElement) (int64, bool) {
	v := parseInt64Ptr(strings.TrimSpace(wAttr(r.Attrs, "numPicBulletId")))
	if v == nil {
		return 0, false
	}
	return *v, true
}

// SetPicBulletID sets the w:numPicBulletId of a w:numPicBullet element.
func SetPicBulletID(r *raw.RawElement, id int64) {
	setAttrInSlice(&r.Attrs, ns.Qn("w:numPicBulletId"), strconv.FormatInt(id, 10))
}

// VMLShapeIDs adds the id attributes of the VML elements in r (a picture
// bullet's v:shape) to used.
func VMLShapeIDs(r *raw.RawElement, used map[string]bool) {
	walkRaw(r, func(e *raw.RawElement) {
		if e.QName.Space == ns.V {
			if id := attrLocal(e.Attrs, "id"); id != "" {
				used[id] = true
			}
		}
	})
}

// RenameVMLShapeIDs gives each VML element in r whose id is in used a new
// one ("_x0000_iN", as Word names picture shapes) that is not, and adds
// every id r then holds to used. VML shape ids must be unique within a part.
func RenameVMLShapeIDs(r *raw.RawElement, used map[string]bool) {
	n := 1025
	walkRaw(r, func(e *raw.RawElement) {
		if e.QName.Space != ns.V {
			return
		}
		for i, a := range e.Attrs {
			if a.Name.Space != "" || a.Name.Local != "id" || a.Value == "" {
				continue
			}
			for used[e.Attrs[i].Value] {
				e.Attrs[i].Value = "_x0000_i" + strconv.Itoa(n)
				n++
			}
			used[e.Attrs[i].Value] = true
		}
	})
}

// walkRaw calls f for r and every element below it.
func walkRaw(r *raw.RawElement, f func(*raw.RawElement)) {
	f(r)
	for _, c := range r.Children {
		if e, ok := c.(*raw.RawElement); ok {
			walkRaw(e, f)
		}
	}
}

// AddPicBullet adds a w:numPicBullet after the existing ones (first in the
// part when there are none).
func (n *CT_Numbering) AddPicBullet(r *raw.RawElement) {
	at := 0
	for i, c := range n.rawPre {
		if c.QName == ns.Qn("w:numPicBullet") {
			at = i + 1
		}
	}
	n.rawPre = slices.Insert(n.rawPre, at, r)
}

// NumberingLists is a shallow record of a numbering root: its attributes and
// its lists of children, not the children's contents. SetLists puts it back,
// undoing additions (and removals) since Lists, not edits inside a child.
type NumberingLists struct {
	attrs        []xml.Attr
	pre, post    []*raw.RawElement
	abstractNums []*CT_AbstractNum
	nums         []*CT_Num
}

// Lists returns a shallow record of n.
func (n *CT_Numbering) Lists() NumberingLists {
	return NumberingLists{
		attrs:        slices.Clone(n.Attrs),
		pre:          slices.Clone(n.rawPre),
		post:         slices.Clone(n.rawPost),
		abstractNums: slices.Clone(n.AbstractNums),
		nums:         slices.Clone(n.Nums),
	}
}

// SetLists puts back the record Lists made.
func (n *CT_Numbering) SetLists(l NumberingLists) {
	n.Attrs = slices.Clone(l.attrs)
	n.rawPre = slices.Clone(l.pre)
	n.rawPost = slices.Clone(l.post)
	n.AbstractNums = slices.Clone(l.abstractNums)
	n.Nums = slices.Clone(l.nums)
}
