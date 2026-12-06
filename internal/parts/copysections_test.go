package parts

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/opc"
	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// The tests here run the whole append sequence the way P3c.11e will
// (mergeDoc), on documents built for the purpose (buildDoc) and on Word,
// POI and python-docx fixtures, and check after save and reopen which
// headers and footers each section shows and where every note reference
// leads.

// sec describes one section of a test document: its paragraphs, the text of
// the headers and footers it names itself (keys "h:default", "f:first",
// ...), and extra section properties (XML).
type sec struct {
	paras []string
	hf    map[string]string
	extra string
}

const testPgSz = `<w:pgSz w:w="12240" w:h="15840"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720" w:gutter="0"/>`

// buildDoc makes a saved and reopened package whose body holds secs, each
// header and footer in a part of its own.
func buildDoc(t *testing.T, secs []sec, bodyExtra string) *Package {
	t.Helper()
	p := New()
	var body strings.Builder
	for i, s := range secs {
		keys := make([]string, 0, len(s.hf))
		for k := range s.hf {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var refs strings.Builder
		for _, k := range keys {
			footer, typ := k[0] == 'f', k[2:]
			var id string
			if footer {
				e := p.AddFooterPart()
				e.Part.ct.Children = []wml.BlockElement{textPara(s.hf[k])}
				id = e.RelID
				fmt.Fprintf(&refs, `<w:footerReference w:type="%s" r:id="%s"/>`, typ, id)
			} else {
				e := p.AddHeaderPart()
				e.Part.ct.Children = []wml.BlockElement{textPara(s.hf[k])}
				id = e.RelID
				fmt.Fprintf(&refs, `<w:headerReference w:type="%s" r:id="%s"/>`, typ, id)
			}
		}
		sect := `<w:sectPr>` + refs.String() + testPgSz + s.extra + `</w:sectPr>`
		for k, txt := range s.paras {
			ppr := ""
			if k == len(s.paras)-1 && i < len(secs)-1 {
				ppr = `<w:pPr>` + sect + `</w:pPr>`
			}
			fmt.Fprintf(&body, `<w:p>%s<w:r><w:t>%s</w:t></w:r></w:p>`, ppr, txt)
		}
		if i == len(secs)-1 {
			body.WriteString(bodyExtra + sect)
		}
	}
	doc := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<w:document xmlns:w="` + ns.W + `" xmlns:r="` + ns.R + `"><w:body>` + body.String() + `</w:body></w:document>`
	if err := p.DocPart.Parse([]byte(doc)); err != nil {
		t.Fatal(err)
	}
	_, re := saveReopen(t, p, "")
	return re
}

func textPara(s string) *wml.CT_P {
	tx := new(wml.CT_Text)
	tx.Content = s
	r := new(wml.CT_R)
	r.Children = []wml.RunContentElement{tx}
	p := new(wml.CT_P)
	p.Children = []wml.InlineElement{r}
	return p
}

// mergeDoc appends (or inserts at block index at; -1 appends) src's body to
// dst's in the order SectionPlan documents for P3c.11e, and returns the plan
// and the fix-up used for the body.
func mergeDoc(t *testing.T, dst, src *Package, at int, opts SectionOptions) (*SectionPlan, *wml.CloneFixup) {
	t.Helper()
	c := NewCopier(dst, src)
	srcBody := src.DocPart.Body()
	blocks := slices.Clone(srcBody.Children)
	pl, err := c.PlanSections(blocks, srcBody.SectPr, opts)
	if err != nil {
		t.Fatal(err)
	}
	var refs wml.StyleRefs
	if err := refs.ScanBlocks(blocks); err != nil {
		t.Fatal(err)
	}
	for _, el := range pl.Content() {
		if err := refs.Scan(el); err != nil {
			t.Fatal(err)
		}
	}
	sp, err := c.PlanStyles(&refs, KeepTarget)
	if err != nil {
		t.Fatal(err)
	}
	np := c.PlanNumbering(sp.NumIDs)
	if err := c.ApplyStyles(sp, np.NumMap()); err != nil {
		t.Fatal(err)
	}
	if err := c.ApplyNumbering(np, sp.Map); err != nil {
		t.Fatal(err)
	}
	m := dst.MergeRootNamespaces(src)
	var scan wml.IDScan
	wml.ScanBlocks(dst.DocPart.Body().Children, &scan)
	fx := &wml.CloneFixup{
		StripParaIDs:  true,
		DropBookmarks: true,
		NextDocPrID:   scan.DocPrAllocator(),
		StyleMap:      sp.Map,
		NumMap:        np.NumMap(),
	}
	if err := c.ApplySections(pl, fx); err != nil {
		t.Fatal(err)
	}
	fx.RelMap, fx.Prefixes = c.RelMap(src.DocPath(), dst.DocPath()), m.Prefixes
	clones := make([]wml.BlockElement, 0, len(blocks))
	for _, b := range blocks {
		cp, err := wml.CloneWith(b, fx)
		if err != nil {
			t.Fatal(err)
		}
		clones = append(clones, cp)
	}
	if at < 0 {
		at = len(dst.DocPart.Body().Children)
	}
	if err := pl.Place(at, clones); err != nil {
		t.Fatal(err)
	}
	m.Apply()
	return pl, fx
}

// secView is what one section of a document holds and shows.
type secView struct {
	paras []string
	hf    map[string]string // "h:default" → the text of the part shown
}

func (v secView) String() string {
	keys := make([]string, 0, len(v.hf))
	for k := range v.hf {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var hf []string
	for _, k := range keys {
		hf = append(hf, k+"="+v.hf[k])
	}
	return fmt.Sprintf("%v %v", v.paras, hf)
}

// viewSections returns each section of p's body, with the headers and
// footers it shows after inheritance.
func viewSections(t *testing.T, p *Package) []secView {
	t.Helper()
	body := p.DocPart.Body()
	var views []secView
	var sects []*wml.CT_SectPr
	cur := secView{}
	for _, b := range body.Children {
		switch x := b.(type) {
		case *wml.CT_P:
			cur.paras = append(cur.paras, x.Text())
			if x.PPr != nil && x.PPr.SectPr != nil {
				views, sects, cur = append(views, cur), append(sects, x.PPr.SectPr), secView{}
			}
		case *wml.CT_Tbl:
			cur.paras = append(cur.paras, "<table>")
		default:
			cur.paras = append(cur.paras, "<block>")
		}
	}
	views, sects = append(views, cur), append(sects, body.SectPr)
	for i, eff := range effective(sects) {
		views[i].hf = map[string]string{}
		for k, id := range eff {
			key := "h:" + string(k.typ)
			var blocks []wml.BlockElement
			if k.footer {
				key = "f:" + string(k.typ)
				e := p.FooterByRelID(id)
				if e == nil {
					t.Errorf("section %d: footer reference %s names no footer part", i, id)
					continue
				}
				blocks = e.Part.ct.Children
			} else {
				e := p.HeaderByRelID(id)
				if e == nil {
					t.Errorf("section %d: header reference %s names no header part", i, id)
					continue
				}
				blocks = e.Part.ct.Children
			}
			if txt := strings.TrimSpace(wml.BlocksText(blocks)); txt != "" {
				views[i].hf[key] = txt
			}
		}
	}
	return views
}

func checkViews(t *testing.T, got []secView, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%d sections, want %d", len(got), len(want))
	}
	for i := range min(len(got), len(want)) {
		if g := got[i].String(); g != want[i] {
			t.Errorf("section %d:\n got  %s\n want %s", i, g, want[i])
		}
	}
	if t.Failed() {
		for i, v := range got {
			t.Logf("section %d: %s", i, v)
		}
	}
}

// sectPrCount counts the w:sectPr elements of the body.
func sectPrCount(p *Package) int {
	_, s := sectionBreaks(p.DocPart.Body().Children)
	if p.DocPart.Body().SectPr != nil {
		return len(s) + 1
	}
	return len(s)
}

func target2() []sec {
	return []sec{
		{paras: []string{"t1a", "t1b"}, hf: map[string]string{"h:default": "TA", "f:default": "TFA"}},
		{paras: []string{"t2a", "t2b"}, hf: map[string]string{"h:default": "TB"}, extra: `<w:pgNumType w:start="1"/>`},
	}
}

func source2() []sec {
	return []sec{
		{paras: []string{"s1a"}, hf: map[string]string{"h:default": "SA", "h:first": "SF"}, extra: `<w:titlePg/>`},
		{paras: []string{"s2a", "s2b"}, extra: `<w:pgNumType w:fmt="lowerRoman"/>`}, // inherits SA and SF
	}
}

// KeepSource at the end of the body: the target's sections keep their
// headers, the source's show theirs (inherited ones included), and a footer
// the target's last section shows does not leak into the source sections.
func TestPlaceSections_KeepSourceAtEnd(t *testing.T) {
	dst, src := buildDoc(t, target2(), ""), buildDoc(t, source2(), "")
	pl, fx := mergeDoc(t, dst, src, -1, SectionOptions{Mode: KeepSource, PageBreakBefore: false})
	if pl.EvenOddIgnored || fx.DroppedRels != 0 {
		t.Errorf("EvenOddIgnored %v, DroppedRels %d", pl.EvenOddIgnored, fx.DroppedRels)
	}
	_, re := saveReopen(t, dst, "sections-keep-end.docx")
	checkSectionsPackage(t, re)
	checkViews(t, viewSections(t, re), []string{
		"[t1a t1b] [f:default=TFA h:default=TA]",
		"[t2a t2b] [f:default=TFA h:default=TB]",
		"[s1a] [h:default=SA h:first=SF]",
		"[s2a s2b] [h:default=SA h:first=SF]",
	})
	if got := sectPrCount(re); got != 4 {
		t.Errorf("%d sectPr, want 4", got)
	}
	// The source's final properties are the body's final ones now; the
	// target's moved to the break ending its content, restart included.
	body := re.DocPart.Body()
	if !bytes.Contains(sectXML(t, body.SectPr), []byte(`lowerRoman`)) {
		t.Error("the body's final section is not the source's")
	}
	if !bytes.Contains(sectXML(t, body.Children[3].(*wml.CT_P).PPr.SectPr), []byte(`start="1"`)) {
		t.Error("the target's last section lost its page-number restart")
	}
	// Two header parts and one footer copied from the source, one empty
	// footer for the source sections, which showed none.
	if got := len(re.Headers); got != 2+2 {
		t.Errorf("%d header parts, want 4", got)
	}
	if got := len(re.Footers); got != 1+1 {
		t.Errorf("%d footer parts, want 2", got)
	}
}

// KeepSource in the middle of a target section splits it: the first part
// ends at a new break with a copy of its properties, the rest keeps the
// original ones, shows its own headers again, and continues its numbering.
func TestPlaceSections_KeepSourceMiddle(t *testing.T) {
	dst, src := buildDoc(t, target2(), ""), buildDoc(t, source2(), "")
	at := 3 // after t2a
	mergeDoc(t, dst, src, at, SectionOptions{Mode: KeepSource, PageBreakBefore: false})
	_, re := saveReopen(t, dst, "sections-keep-middle.docx")
	checkSectionsPackage(t, re)
	checkViews(t, viewSections(t, re), []string{
		"[t1a t1b] [f:default=TFA h:default=TA]",
		"[t2a] [f:default=TFA h:default=TB]",
		"[s1a] [h:default=SA h:first=SF]",
		"[s2a s2b] [h:default=SA h:first=SF]",
		"[t2b] [f:default=TFA h:default=TB]",
	})
	if got := sectPrCount(re); got != 5 {
		t.Errorf("%d sectPr, want 5", got)
	}
	body := re.DocPart.Body()
	if !bytes.Contains(sectXML(t, body.Children[2].(*wml.CT_P).PPr.SectPr), []byte(`start="1"`)) {
		t.Error("the first part of the split section lost its page-number restart")
	}
	if bytes.Contains(sectXML(t, body.SectPr), []byte(`start=`)) {
		t.Error("the rest of the split section restarts its page numbers")
	}
}

// Inserting at the start of a section adds no break before the content;
// inserting at the start of the document puts the source sections first,
// and the target's first section, which showed no header, gets an empty one
// instead of inheriting the source's.
func TestPlaceSections_KeepSourceAtSectionStart(t *testing.T) {
	for _, tc := range []struct {
		name string
		at   int
		want []string
	}{
		{"doc-start", 0, []string{
			"[s1a] [h:default=SA h:first=SF]",
			"[s2a s2b] [h:default=SA h:first=SF]",
			"[t1a t1b] [h:default=TA]",
			"[t2a t2b] [h:default=TA]",
		}},
		{"section-start", 2, []string{
			"[t1a t1b] [h:default=TA]",
			"[s1a] [h:default=SA h:first=SF]",
			"[s2a s2b] [h:default=SA h:first=SF]",
			"[t2a t2b] [h:default=TA]",
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := []sec{
				{paras: []string{"t1a", "t1b"}, hf: map[string]string{"h:default": "TA"}},
				{paras: []string{"t2a", "t2b"}}, // inherits TA
			}
			if tc.at == 0 {
				target[0].hf = nil
				target[1].hf = map[string]string{"h:default": "TA"}
				tc.want[2] = "[t1a t1b] []"
			}
			dst, src := buildDoc(t, target, ""), buildDoc(t, source2(), "")
			mergeDoc(t, dst, src, tc.at, SectionOptions{Mode: KeepSource, PageBreakBefore: true})
			_, re := saveReopen(t, dst, "sections-keep-"+tc.name+".docx")
			checkSectionsPackage(t, re)
			checkViews(t, viewSections(t, re), tc.want)
			if got := sectPrCount(re); got != 4 {
				t.Errorf("%d sectPr, want 4", got)
			}
			// The source sections start on a new page anyway: no page break.
			if bytes.Contains(blocksXML(t, re.DocPart.Body().Children), []byte("pageBreakBefore")) {
				t.Error("pageBreakBefore added after a next-page section break")
			}
		})
	}
}

// A source without headers appended to a target without headers makes no
// header or footer part.
func TestPlaceSections_NoHeadersNoParts(t *testing.T) {
	dst := buildDoc(t, []sec{{paras: []string{"t"}}}, "")
	src := buildDoc(t, []sec{{paras: []string{"a"}}, {paras: []string{"b"}}}, "")
	mergeDoc(t, dst, src, -1, SectionOptions{Mode: KeepSource, PageBreakBefore: false})
	if len(dst.Headers)+len(dst.Footers) != 0 {
		t.Errorf("%d header and %d footer parts made", len(dst.Headers), len(dst.Footers))
	}
	_, re := saveReopen(t, dst, "")
	checkViews(t, viewSections(t, re), []string{"[t] []", "[a] []", "[b] []"})
}

// UseTarget drops the source's section breaks and copies no header part;
// PageBreakBefore puts the content on a new page.
func TestPlaceSections_UseTarget(t *testing.T) {
	dst, src := buildDoc(t, target2(), ""), buildDoc(t, source2(), "")
	headers := len(dst.Headers)
	mergeDoc(t, dst, src, -1, SectionOptions{Mode: UseTarget, PageBreakBefore: true})
	if len(dst.Headers) != headers {
		t.Errorf("header parts %d → %d", headers, len(dst.Headers))
	}
	_, re := saveReopen(t, dst, "sections-use-target.docx")
	checkSectionsPackage(t, re)
	checkViews(t, viewSections(t, re), []string{
		"[t1a t1b] [f:default=TFA h:default=TA]",
		"[t2a t2b s1a s2a s2b] [f:default=TFA h:default=TB]",
	})
	p := re.DocPart.Body().Children[4].(*wml.CT_P)
	if b := p.PPr.PageBreakBefore(); b == nil || !*b {
		t.Error("the first appended paragraph has no pageBreakBefore")
	}
}

// PageBreakBefore with a table first puts a page-break paragraph before
// it; at the start of a section nothing is added.
func TestPlaceSections_PageBreakTable(t *testing.T) {
	tbl := `<w:tbl><w:tblPr/><w:tblGrid><w:gridCol w:w="2000"/></w:tblGrid><w:tr><w:tc><w:p/></w:tc></w:tr></w:tbl>`
	src := New()
	if err := src.DocPart.Parse(docXML("", tbl+`<w:p/>`)); err != nil {
		t.Fatal(err)
	}
	dst := buildDoc(t, []sec{{paras: []string{"a"}}, {paras: []string{"b"}}}, "")
	mergeDoc(t, dst, src, -1, SectionOptions{Mode: UseTarget, PageBreakBefore: true})
	kids := dst.DocPart.Body().Children
	if !bytes.Contains(blocksXML(t, kids[2:3]), []byte(`type="page"`)) {
		t.Errorf("no page-break paragraph before the table: %s", blocksXML(t, kids[2:3]))
	}
	if _, ok := kids[3].(*wml.CT_Tbl); !ok {
		t.Errorf("block 3 is %T, want the table", kids[3])
	}
	dst2 := buildDoc(t, []sec{{paras: []string{"a"}}, {paras: []string{"b"}}}, "")
	n := len(dst2.DocPart.Body().Children)
	mergeDoc(t, dst2, src, 1, SectionOptions{Mode: UseTarget, PageBreakBefore: true})
	if got := len(dst2.DocPart.Body().Children); got != n+2 {
		t.Errorf("%d blocks at a section start, want %d (no page break)", got, n+2)
	}
}

// Under UseTarget, content placed at the start of a continuous section does
// not start a new page by itself, so PageBreakBefore adds the break there.
func TestPlaceSections_PageBreakContinuousSection(t *testing.T) {
	src := buildDoc(t, []sec{{paras: []string{"s"}}}, "")
	for _, tc := range []struct {
		name  string
		extra string
		want  bool
	}{
		{"continuous", `<w:type w:val="continuous"/>`, true},
		{"next page", `<w:type w:val="nextPage"/>`, false},
		{"no type", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dst := buildDoc(t, []sec{{paras: []string{"a"}}, {paras: []string{"b"}, extra: tc.extra}}, "")
			mergeDoc(t, dst, src, 1, SectionOptions{Mode: UseTarget, PageBreakBefore: true})
			p := dst.DocPart.Body().Children[1].(*wml.CT_P)
			got := p.PPr != nil && p.PPr.PageBreakBefore() != nil && *p.PPr.PageBreakBefore()
			if got != tc.want {
				t.Errorf("pageBreakBefore on the inserted paragraph = %v, want %v", got, tc.want)
			}
		})
	}
}

// A target showing different headers on even pages: appended sections whose
// source did not show them show their default header on even pages too. The
// opposite case leaves the target's setting and reports it.
func TestPlaceSections_EvenAndOdd(t *testing.T) {
	setEven := func(p *Package) {
		on := true
		p.EnsureSettingsPart().ct.SetEvenAndOddHeaders(&on)
	}
	dst := buildDoc(t, []sec{{paras: []string{"t"}, hf: map[string]string{"h:default": "T", "h:even": "TE"}}}, "")
	setEven(dst)
	src := buildDoc(t, []sec{{paras: []string{"s"}, hf: map[string]string{"h:default": "S"}}}, "")
	pl, _ := mergeDoc(t, dst, src, -1, SectionOptions{Mode: KeepSource, PageBreakBefore: false})
	if pl.EvenOddIgnored {
		t.Error("EvenOddIgnored set")
	}
	_, re := saveReopen(t, dst, "sections-even-target.docx")
	checkViews(t, viewSections(t, re), []string{"[t] [h:default=T h:even=TE]", "[s] [h:default=S h:even=S]"})

	dst = buildDoc(t, []sec{{paras: []string{"t"}, hf: map[string]string{"h:default": "T"}}}, "")
	src = buildDoc(t, []sec{{paras: []string{"s"}, hf: map[string]string{"h:default": "S", "h:even": "SE"}}}, "")
	setEven(src)
	pl, _ = mergeDoc(t, dst, src, -1, SectionOptions{Mode: KeepSource, PageBreakBefore: false})
	if !pl.EvenOddIgnored {
		t.Error("EvenOddIgnored not set")
	}
	if dst.SetPart != nil && evenAndOdd(dst) {
		t.Error("the target's evenAndOddHeaders was turned on")
	}
	_, re = saveReopen(t, dst, "sections-even-source.docx")
	checkViews(t, viewSections(t, re), []string{"[t] [h:default=T]", "[s] [h:default=S h:even=SE]"})
}

// Two relationships to one header part, and a reference to a part the
// source lacks: the part is copied once, the missing one becomes empty.
func TestApplySections_SharedAndDanglingHeaders(t *testing.T) {
	src := buildDoc(t, []sec{{paras: []string{"s"}, hf: map[string]string{"h:default": "S"}}}, "")
	e := src.Headers[0]
	rels := src.pkg.Rels(src.DocPath())
	second := rels.Add(opc.RelTypeHeader, path.Base(e.path), "")
	src.Headers = append(src.Headers, &HeaderEntry{RelID: second, Part: e.Part, path: e.path})
	sp := src.DocPart.Body().SectPr
	sp.SetHdrFtrRef(false, wml.HdrFtrFirst, second)
	sp.SetHdrFtrRef(false, wml.HdrFtrEven, "rId999") // names nothing
	sp.SetTitlePg(true)

	dst := buildDoc(t, []sec{{paras: []string{"t"}, hf: map[string]string{"h:default": "T", "h:even": "TE"}}}, "")
	mergeDoc(t, dst, src, -1, SectionOptions{Mode: KeepSource, PageBreakBefore: false})
	if got := len(dst.Headers); got != 2+1+1 {
		t.Errorf("%d header parts, want 4 (2 target, 1 copy, 1 empty)", got)
	}
	_, re := saveReopen(t, dst, "")
	checkSectionsPackage(t, re)
	checkViews(t, viewSections(t, re), []string{"[t] [h:default=T h:even=TE]", "[s] [h:default=S h:first=S]"})
}

func sectXML(t *testing.T, s *wml.CT_SectPr) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := xml.NewEncoder(&buf)
	if err := s.MarshalXML(enc, xml.StartElement{}); err != nil {
		t.Fatal(err)
	}
	if err := enc.Flush(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// checkSectionsPackage checks a merged package after reopening: every
// relationship resolves (checkPackage), every header and footer reference of
// every section names a header (footer) part, every header and footer part
// is named by a section, and every note reference names a note of its kind,
// with note ids unique.
func checkSectionsPackage(t *testing.T, p *Package) {
	t.Helper()
	checkPackage(t, p)
	_, sects := sectionBreaks(p.DocPart.Body().Children)
	sects = append(sects, p.DocPart.Body().SectPr)
	used := map[string]bool{}
	for i, s := range sects {
		if s == nil {
			continue
		}
		for _, r := range s.HeaderRefs() {
			used[r.RelID] = true
			if p.HeaderByRelID(r.RelID) == nil {
				t.Errorf("section %d: header reference %s names no header part", i, r.RelID)
			}
		}
		for _, r := range s.FooterRefs() {
			used[r.RelID] = true
			if p.FooterByRelID(r.RelID) == nil {
				t.Errorf("section %d: footer reference %s names no footer part", i, r.RelID)
			}
		}
	}
	for _, h := range p.Headers {
		if !used[h.RelID] {
			t.Errorf("header part %s (%s) is named by no section", h.path, h.RelID)
		}
	}
	for _, f := range p.Footers {
		if !used[f.RelID] {
			t.Errorf("footer part %s (%s) is named by no section", f.path, f.RelID)
		}
	}
	checkNoteRefs(t, p)
}

// checkNoteRefs checks that every footnote and endnote reference in the
// body and the headers and footers names a note, and that note ids are
// unique within their part.
func checkNoteRefs(t *testing.T, p *Package) {
	t.Helper()
	var scan wml.IDScan
	wml.ScanBlocks(p.DocPart.Body().Children, &scan)
	for _, h := range p.UniqueHeaders() {
		wml.ScanBlocks(h.Part.ct.Children, &scan)
	}
	for _, f := range p.UniqueFooters() {
		wml.ScanBlocks(f.Part.ct.Children, &scan)
	}
	for _, kind := range []NoteKind{Footnotes, Endnotes} {
		ids := map[int64]int{}
		for _, n := range p.NoteList(kind) {
			ids[n.ID]++
			if ids[n.ID] == 2 {
				t.Errorf("%s: id %d used twice", kind.role(), n.ID)
			}
		}
		mk := wml.MarkFootnoteRef
		if kind == Endnotes {
			mk = wml.MarkEndnoteRef
		}
		for _, r := range scan.Refs {
			if r.Kind == mk && ids[r.ID] == 0 {
				t.Errorf("%s reference %d names no note", kind.role(), r.ID)
			}
		}
	}
}

// Fixtures with headers and footers (first-page, picture headers, three
// header kinds) appended to each other in both modes, and to themselves.
func TestAppendSections_Fixtures(t *testing.T) {
	pairs := []struct{ src, dst string }{
		{"word/template_header_footer.docx", "poi/headerFooter.docx"},
		{"poi/DiffFirstPageHeadFoot.docx", "word/template_images.docx"},
		{"poi/headerPic.docx", "poi/bug57031.docx"},
		{"poi/PageSpecificHeadFoot.docx", "python-docx/having-images.docx"},
		{"python-docx/sct-inner-content.docx", "word/template_header_footer.docx"},
		{"word/template_rich.docx", "word/template_rich.docx"},
		{"poi/headerFooter.docx", ""},
	}
	for _, pr := range pairs {
		for _, mode := range []SectionMode{UseTarget, KeepSource} {
			dstName := "new"
			if pr.dst != "" {
				dstName = strings.TrimSuffix(path.Base(pr.dst), ".docx")
			}
			name := fmt.Sprintf("sections-%s-%s-to-%s.docx", modeName(mode), strings.TrimSuffix(path.Base(pr.src), ".docx"), dstName)
			t.Run(name, func(t *testing.T) {
				src := openFixture(t, pr.src)
				dst := New()
				if pr.dst != "" {
					dst = openFixture(t, pr.dst)
				}
				if pr.src == pr.dst {
					src = dst // a document appended to itself
				}
				srcViews := viewSections(t, src)
				dstViews := viewSections(t, dst)
				orphans := orphanHeaders(dst)
				mergeDoc(t, dst, src, -1, SectionOptions{Mode: mode, PageBreakBefore: true})
				_, re := saveReopen(t, dst, name)
				checkPackage(t, re)
				checkNoteRefs(t, re)
				if got := orphanHeaders(re); len(got) > len(orphans) {
					t.Errorf("unnamed header/footer parts %v, the target had %v", got, orphans)
				}
				got := viewSections(t, re)
				if mode == UseTarget {
					if len(got) != len(dstViews) {
						t.Errorf("%d sections, the target had %d", len(got), len(dstViews))
					}
					return
				}
				// KeepSource: the target's sections, then the source's, show
				// what they showed before.
				want := slices.Clone(dstViews)
				if pr.dst == "" || (len(want) == 1 && len(want[0].paras) == 0) {
					want = nil
				}
				want = append(want, srcViews...)
				if len(got) != len(want) {
					t.Fatalf("%d sections, want %d", len(got), len(want))
				}
				for i := range got {
					if g, w := fmt.Sprint(got[i].hf), fmt.Sprint(want[i].hf); g != w {
						t.Errorf("section %d shows %s, want %s", i, g, w)
					}
				}
			})
		}
	}
}

func modeName(m SectionMode) string {
	if m == KeepSource {
		return "keep"
	}
	return "use"
}

// orphanHeaders returns the header and footer parts no section names.
func orphanHeaders(p *Package) []string {
	_, sects := sectionBreaks(p.DocPart.Body().Children)
	sects = append(sects, p.DocPart.Body().SectPr)
	used := map[string]bool{}
	for _, s := range sects {
		for k, id := range ownRefs(s) {
			used[fmt.Sprint(k.footer)+id] = true
		}
	}
	var out []string
	for _, h := range p.Headers {
		if !used["false"+h.RelID] {
			out = append(out, h.path)
		}
	}
	for _, f := range p.Footers {
		if !used["true"+f.RelID] {
			out = append(out, f.path)
		}
	}
	return out
}
