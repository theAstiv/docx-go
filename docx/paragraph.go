package docx

import (
	"iter"
	"slices"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
	"github.com/theAstiv/docx-go/internal/parts"
)

// Paragraph is a proxy for the w:p element.
type Paragraph struct {
	p  *wml.CT_P
	st *story
	// parent is the block list the paragraph was found in or added to: a
	// hint for Remove and the Insert methods, checked before use (locate.go).
	parent *[]wml.BlockElement
	// gen is story.stamp() (or, for a paragraph made from a cell, the cell's
	// childGen) when parent was recorded (locate.go).
	gen uint64
}

// Format returns a ParagraphFormat proxy for reading and writing paragraph
// properties. Each call returns a new proxy backed by the same CT_P.
// Property elements (CT_PPr) are created lazily only when a setter is called.
func (p *Paragraph) Format() *ParagraphFormat {
	return &ParagraphFormat{slot: &p.p.PPr}
}

// Runs returns an iterator over the runs (w:r elements) in this paragraph.
// Hyperlinks and other inline containers are not visited; use for simple text access.
func (p *Paragraph) Runs() iter.Seq[*Run] {
	return func(yield func(*Run) bool) {
		for _, child := range slices.Clone(p.p.Children) {
			r, ok := child.(*wml.CT_R)
			if !ok {
				continue
			}
			if !yield(&Run{r: r, st: p.st, parent: &p.p.Children, gen: p.childGen()}) {
				return
			}
		}
	}
}

// AddRun appends a new run containing text and returns its proxy.
// If text is non-empty, a w:t element with xml:space="preserve" is added.
func (p *Paragraph) AddRun(text string) *Run {
	r := new(wml.CT_R)
	if text != "" {
		t := new(wml.CT_Text)
		t.Content = text
		t.Space = "preserve"
		r.Children = append(r.Children, t)
	}
	p.p.Children = append(p.p.Children, r)
	return &Run{r: r, st: p.st, parent: &p.p.Children, gen: p.childGen()}
}

// Text returns the visible text of the paragraph by walking all w:t descendants
// in document order.
func (p *Paragraph) Text() string {
	return p.p.Text()
}

// SetList assigns this paragraph to the given List at the specified level (0-based).
// It sets w:numPr with the list's numId and the given ilvl on the paragraph properties.
func (p *Paragraph) SetList(list *List, level int) {
	p.Format().ppr().SetNumPr(list.NumID(), int64(level))
}

// ClearList removes the w:numPr from this paragraph, detaching it from any list.
func (p *Paragraph) ClearList() {
	if p.p.PPr != nil {
		p.p.PPr.ClearNumPr()
	}
}

// SectionBreak returns the embedded w:sectPr for this paragraph as a Section
// proxy, or nil if this paragraph does not carry a section break.
// This is a read-only accessor; it never mutates the document.
// Use AddSectionBreak to create a section break on a paragraph that lacks one.
// For a paragraph outside the body's top level (one Word ignores section
// breaks in), the Section's SetHeader and SetFooter return nil.
func (p *Paragraph) SectionBreak() *Section {
	if p.p.PPr == nil || p.p.PPr.SectPr == nil {
		return nil
	}
	var pkg *parts.Package
	if p.inBody() {
		pkg = p.pkg()
	}
	return &Section{sectPr: p.p.PPr.SectPr, pkg: pkg}
}

// AddSectionBreak ensures this paragraph carries an embedded w:sectPr and
// returns a Section proxy backed by it.  If the paragraph already has a
// section break the existing one is returned unchanged.
// The returned Section supports page geometry and headers and footers of
// its own.
//
// Only a paragraph at the top level of the document body can end a section:
// Word ignores a section break in a table cell, header or footer, and a
// header reference there would name a relationship the part does not have.
// For any other paragraph (including one no longer in the document) nothing
// is written: the returned Section is detached, its settings go nowhere, and
// its SetHeader and SetFooter return nil.
func (p *Paragraph) AddSectionBreak() *Section {
	if !p.inBody() {
		return &Section{sectPr: wml.DefaultSectPr(), pkg: nil}
	}
	ppr := p.Format().ppr()
	if ppr.SectPr == nil {
		ppr.SectPr = wml.DefaultSectPr()
	}
	return &Section{sectPr: ppr.SectPr, pkg: p.pkg()}
}

// inBody reports whether the paragraph is a top-level child of the
// document body, the only place a paragraph-level section break applies.
func (p *Paragraph) inBody() bool {
	if p.st == nil {
		return false
	}
	list, _, ok := p.st.locateBlock(p.p, p.hint())
	return ok && p.st.isBody(list)
}

// pkg returns the package the paragraph belongs to, or nil.
func (p *Paragraph) pkg() *parts.Package {
	if p.st == nil {
		return nil
	}
	return p.st.pkg
}

// ---------------------------------------------------------------------------
// ParagraphFormat
// ---------------------------------------------------------------------------

// ParagraphFormat is a proxy for w:pPr, providing typed access to paragraph
// formatting properties. Mutations write through to the underlying CT_PPr.
//
// The proxy binds to a *CT_PPr slot rather than a paragraph, so the same
// type serves paragraphs (CT_P.PPr) and styles (CT_Style.PPr).
type ParagraphFormat struct {
	slot **wml.CT_PPr
}

// cur returns the current CT_PPr, or nil when none has been created.
func (f *ParagraphFormat) cur() *wml.CT_PPr { return *f.slot }

func (f *ParagraphFormat) ppr() *wml.CT_PPr {
	if *f.slot == nil {
		*f.slot = new(wml.CT_PPr)
	}
	return *f.slot
}

// edit returns the CT_PPr a setter writes to. A setter that clears a
// property (clear is true) on a paragraph without w:pPr has nothing to
// remove: it gets a throwaway element, so it does not add an empty
// <w:pPr/>.
func (f *ParagraphFormat) edit(clear bool) *wml.CT_PPr {
	if clear && *f.slot == nil {
		return new(wml.CT_PPr)
	}
	return f.ppr()
}

// twipPtr converts *Twip to *int64 for the oxml layer. nil in → nil out.
func twipPtr(t *Twip) *int64 {
	if t == nil {
		return nil
	}
	v := int64(*t)
	return &v
}

// twipFromInt64 converts *int64 from the oxml layer to *Twip. nil in → nil out.
func twipFromInt64(v *int64) *Twip {
	if v == nil {
		return nil
	}
	t := Twip(*v)
	return &t
}

// Style returns the paragraph style ID, or "".
func (f *ParagraphFormat) Style() string {
	if f.cur() == nil {
		return ""
	}
	return f.cur().StyleID()
}

// SetStyle sets the paragraph style ID. An empty string removes it.
func (f *ParagraphFormat) SetStyle(s string) { f.edit(s == "").SetStyleID(s) }

// Alignment returns the paragraph alignment, or "".
func (f *ParagraphFormat) Alignment() AlignmentValue {
	if f.cur() == nil {
		return ""
	}
	return AlignmentValue(f.cur().Alignment())
}

// SetAlignment sets the paragraph alignment.
func (f *ParagraphFormat) SetAlignment(a AlignmentValue) { f.edit(a == "").SetAlignment(string(a)) }

// OutlineLevel returns the outline level (0-8), or nil if not set.
func (f *ParagraphFormat) OutlineLevel() *int64 {
	if f.cur() == nil {
		return nil
	}
	return f.cur().OutlineLevel()
}

// SetOutlineLevel sets the outline level. nil removes it.
func (f *ParagraphFormat) SetOutlineLevel(lvl *int64) { f.edit(lvl == nil).SetOutlineLevel(lvl) }

// SpaceBefore returns spacing before in twips, or nil.
func (f *ParagraphFormat) SpaceBefore() *Twip {
	if f.cur() == nil {
		return nil
	}
	return twipFromInt64(f.cur().SpacingBefore())
}

// SetSpaceBefore sets spacing before in twips. nil removes it.
func (f *ParagraphFormat) SetSpaceBefore(t *Twip) { f.edit(t == nil).SetSpacingBefore(twipPtr(t)) }

// SpaceAfter returns spacing after in twips, or nil.
func (f *ParagraphFormat) SpaceAfter() *Twip {
	if f.cur() == nil {
		return nil
	}
	return twipFromInt64(f.cur().SpacingAfter())
}

// SetSpaceAfter sets spacing after in twips. nil removes it.
func (f *ParagraphFormat) SetSpaceAfter(t *Twip) { f.edit(t == nil).SetSpacingAfter(twipPtr(t)) }

// LeftIndent returns the left (start) indent in twips, or nil.
func (f *ParagraphFormat) LeftIndent() *Twip {
	if f.cur() == nil {
		return nil
	}
	return twipFromInt64(f.cur().IndStart())
}

// SetLeftIndent sets the left (start) indent in twips. nil removes it.
func (f *ParagraphFormat) SetLeftIndent(t *Twip) { f.edit(t == nil).SetIndStart(twipPtr(t)) }

// RightIndent returns the right (end) indent in twips, or nil.
func (f *ParagraphFormat) RightIndent() *Twip {
	if f.cur() == nil {
		return nil
	}
	return twipFromInt64(f.cur().IndEnd())
}

// SetRightIndent sets the right (end) indent in twips. nil removes it.
func (f *ParagraphFormat) SetRightIndent(t *Twip) { f.edit(t == nil).SetIndEnd(twipPtr(t)) }

// FirstLineIndent returns the first-line indent in twips, or nil.
func (f *ParagraphFormat) FirstLineIndent() *Twip {
	if f.cur() == nil {
		return nil
	}
	return twipFromInt64(f.cur().IndFirstLine())
}

// SetFirstLineIndent sets the first-line indent in twips. nil removes it.
func (f *ParagraphFormat) SetFirstLineIndent(t *Twip) { f.edit(t == nil).SetIndFirstLine(twipPtr(t)) }

// HangingIndent returns the hanging indent in twips, or nil.
func (f *ParagraphFormat) HangingIndent() *Twip {
	if f.cur() == nil {
		return nil
	}
	return twipFromInt64(f.cur().IndHanging())
}

// SetHangingIndent sets the hanging indent in twips. nil removes it.
func (f *ParagraphFormat) SetHangingIndent(t *Twip) { f.edit(t == nil).SetIndHanging(twipPtr(t)) }

// LineSpacingAuto returns the line spacing value in 240ths of a line (lineRule="auto"),
// or nil if the rule is not "auto" or line spacing is not set.
// Use SetLineSpacingAuto to write; use SingleLine, OneAndAHalfLine, DoubleLine,
// or MultipleLine to construct common values.
func (f *ParagraphFormat) LineSpacingAuto() *LineSpacing240 {
	if f.cur() == nil {
		return nil
	}
	if f.cur().SpacingLineRule() != string(LineSpacingAuto) {
		return nil
	}
	v := f.cur().SpacingLine()
	if v == nil {
		return nil
	}
	n, ok := toInt32(*v)
	if !ok {
		return nil
	}
	lv := LineSpacing240(n)
	return &lv
}

// LineSpacingExact returns the exact line spacing in twips (lineRule="exact"),
// or nil if the rule is not "exact" or line spacing is not set.
func (f *ParagraphFormat) LineSpacingExact() *Twip {
	if f.cur() == nil {
		return nil
	}
	if f.cur().SpacingLineRule() != string(LineSpacingExact) {
		return nil
	}
	return twipFromInt64(f.cur().SpacingLine())
}

// LineSpacingAtLeast returns the minimum line spacing in twips (lineRule="atLeast"),
// or nil if the rule is not "atLeast" or line spacing is not set.
func (f *ParagraphFormat) LineSpacingAtLeast() *Twip {
	if f.cur() == nil {
		return nil
	}
	if f.cur().SpacingLineRule() != string(LineSpacingAtLeast) {
		return nil
	}
	return twipFromInt64(f.cur().SpacingLine())
}

// SetLineSpacingAuto sets line spacing as a multiple of the line height (lineRule="auto").
// Use SingleLine, OneAndAHalfLine, DoubleLine, or MultipleLine for common values.
func (f *ParagraphFormat) SetLineSpacingAuto(v LineSpacing240) {
	raw := int64(v)
	pp := f.ppr()
	pp.SetSpacingLine(&raw)
	pp.SetSpacingLineRule(string(LineSpacingAuto))
}

// SetLineSpacingExact sets the exact line spacing in twips (lineRule="exact").
func (f *ParagraphFormat) SetLineSpacingExact(t Twip) {
	raw := int64(t)
	pp := f.ppr()
	pp.SetSpacingLine(&raw)
	pp.SetSpacingLineRule(string(LineSpacingExact))
}

// SetLineSpacingAtLeast sets the minimum line spacing in twips (lineRule="atLeast").
func (f *ParagraphFormat) SetLineSpacingAtLeast(t Twip) {
	raw := int64(t)
	pp := f.ppr()
	pp.SetSpacingLine(&raw)
	pp.SetSpacingLineRule(string(LineSpacingAtLeast))
}

// ClearLineSpacing removes line spacing (w:spacing/@w:line and @w:lineRule).
func (f *ParagraphFormat) ClearLineSpacing() {
	if f.cur() == nil {
		return
	}
	f.cur().SetSpacingLine(nil)
	f.cur().SetSpacingLineRule("")
}

// KeepNext returns the KeepNext tri-state, or nil (inherit).
func (f *ParagraphFormat) KeepNext() *bool {
	if f.cur() == nil {
		return nil
	}
	return f.cur().KeepNext()
}

// SetKeepNext sets KeepNext. nil removes the element (inherit from style).
func (f *ParagraphFormat) SetKeepNext(b *bool) {
	if b == nil && f.cur() == nil {
		return
	}
	f.ppr().SetKeepNext(b)
}

// KeepLines returns the KeepLines tri-state, or nil.
func (f *ParagraphFormat) KeepLines() *bool {
	if f.cur() == nil {
		return nil
	}
	return f.cur().KeepLines()
}

// SetKeepLines sets KeepLines. nil removes the element (inherit from style).
func (f *ParagraphFormat) SetKeepLines(b *bool) {
	if b == nil && f.cur() == nil {
		return
	}
	f.ppr().SetKeepLines(b)
}

// PageBreakBefore returns the PageBreakBefore tri-state, or nil.
func (f *ParagraphFormat) PageBreakBefore() *bool {
	if f.cur() == nil {
		return nil
	}
	return f.cur().PageBreakBefore()
}

// SetPageBreakBefore sets PageBreakBefore. nil removes the element (inherit from style).
func (f *ParagraphFormat) SetPageBreakBefore(b *bool) {
	if b == nil && f.cur() == nil {
		return
	}
	f.ppr().SetPageBreakBefore(b)
}

// ContextualSpacing returns the ContextualSpacing tri-state, or nil.
func (f *ParagraphFormat) ContextualSpacing() *bool {
	if f.cur() == nil {
		return nil
	}
	return f.cur().ContextualSpacing()
}

// SetContextualSpacing sets ContextualSpacing. nil removes the element (inherit from style).
func (f *ParagraphFormat) SetContextualSpacing(b *bool) {
	if b == nil && f.cur() == nil {
		return
	}
	f.ppr().SetContextualSpacing(b)
}

// WidowControl returns the WidowControl tri-state, or nil.
func (f *ParagraphFormat) WidowControl() *bool {
	if f.cur() == nil {
		return nil
	}
	return f.cur().WidowControl()
}

// SetWidowControl sets WidowControl. nil removes the element (inherit from style).
func (f *ParagraphFormat) SetWidowControl(b *bool) {
	if b == nil && f.cur() == nil {
		return
	}
	f.ppr().SetWidowControl(b)
}

// SuppressLineNumbers returns the SuppressLineNumbers tri-state, or nil.
func (f *ParagraphFormat) SuppressLineNumbers() *bool {
	if f.cur() == nil {
		return nil
	}
	return f.cur().SuppressLineNumbers()
}

// SetSuppressLineNumbers sets SuppressLineNumbers. nil removes the element (inherit from style).
func (f *ParagraphFormat) SetSuppressLineNumbers(b *bool) {
	if b == nil && f.cur() == nil {
		return
	}
	f.ppr().SetSuppressLineNumbers(b)
}

// MirrorIndents returns the MirrorIndents tri-state, or nil.
func (f *ParagraphFormat) MirrorIndents() *bool {
	if f.cur() == nil {
		return nil
	}
	return f.cur().MirrorIndents()
}

// SetMirrorIndents sets MirrorIndents. nil removes the element (inherit from style).
func (f *ParagraphFormat) SetMirrorIndents(b *bool) {
	if b == nil && f.cur() == nil {
		return
	}
	f.ppr().SetMirrorIndents(b)
}

// NumID returns the numId value from w:numPr, or nil if this paragraph is not
// part of a list.
func (f *ParagraphFormat) NumID() *int64 {
	if f.cur() == nil {
		return nil
	}
	return f.cur().NumID()
}

// NumILvl returns the ilvl (0-based level) from w:numPr, or nil.
func (f *ParagraphFormat) NumILvl() *int64 {
	if f.cur() == nil {
		return nil
	}
	return f.cur().NumILvl()
}
