package parts

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// sty returns a w:style element.
func sty(typ, id, name, inner string) string {
	return `<w:style w:type="` + typ + `" w:styleId="` + id + `"><w:name w:val="` + name + `"/>` + inner + `</w:style>`
}

// stylesPkg returns a new package whose styles part holds exactly styles
// (whatever New writes by default is replaced), with extra root attributes.
func stylesPkg(t *testing.T, rootAttrs, styles string) *Package {
	t.Helper()
	p := New()
	data := `<w:styles xmlns:w="` + ns.W + `" ` + rootAttrs + `>` + styles + `</w:styles>`
	if err := p.StyPart.Parse([]byte(data)); err != nil {
		t.Fatal(err)
	}
	return p
}

func withNumbering(t *testing.T, p *Package, inner string) {
	t.Helper()
	data := `<w:numbering xmlns:w="` + ns.W + `">` + inner + `</w:numbering>`
	if err := p.EnsureNumberingPart().Parse([]byte(data)); err != nil {
		t.Fatal(err)
	}
}

func refsOf(styles ...string) *wml.StyleRefs {
	var r wml.StyleRefs
	for _, s := range styles {
		r.AddStyle(s)
	}
	return &r
}

func plan(t *testing.T, c *Copier, refs *wml.StyleRefs, conflict StyleConflict) *StylePlan {
	t.Helper()
	pl, err := c.PlanStyles(refs, conflict)
	if err != nil {
		t.Fatal(err)
	}
	return pl
}

// copyList renders pl.Copies as "src→id/name basedOn next link" lines.
func copyList(pl *StylePlan) []string {
	var out []string
	for _, cp := range pl.Copies {
		out = append(out, fmt.Sprintf("%s→%s/%s b=%s n=%s l=%s", cp.SrcID, cp.ID, cp.Name, cp.BasedOn, cp.Next, cp.Link))
	}
	return out
}

const normal = `<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>`

// The styles the content uses are copied with their basedOn, next and link
// closure; unused styles are not.
func TestPlanStyles_NoClash(t *testing.T) {
	src := stylesPkg(t, "", normal+
		sty("paragraph", "A", "Alpha", `<w:basedOn w:val="B"/><w:next w:val="C"/><w:link w:val="AChar"/>`)+
		sty("paragraph", "B", "Beta", `<w:basedOn w:val="Normal"/>`)+
		sty("paragraph", "C", "Gamma", "")+
		sty("character", "AChar", "Alpha Char", `<w:link w:val="A"/>`)+
		sty("paragraph", "Unused", "Unused", ""))
	dst := stylesPkg(t, "", normal)
	for _, conflict := range []StyleConflict{KeepTarget, RenameSource} {
		pl := plan(t, NewCopier(dst, src), refsOf("A"), conflict)
		want := []string{
			"A→A/Alpha b=B n=C l=AChar",
			"B→B/Beta b=Normal n= l=",
			"C→C/Gamma b= n= l=",
			"AChar→AChar/Alpha Char b= n= l=A",
		}
		if got := copyList(pl); !slices.Equal(got, want) {
			t.Errorf("%d: copies\n%q\nwant\n%q", conflict, got, want)
		}
		if pl.Map["Normal"] != "Normal" || pl.Map["A"] != "A" || len(pl.Map) != 5 {
			t.Errorf("%d: Map = %v", conflict, pl.Map)
		}
		if len(pl.Missing) != 0 || len(pl.NumIDs) != 0 {
			t.Errorf("%d: Missing %q NumIDs %v", conflict, pl.Missing, pl.NumIDs)
		}
	}
}

// KeepTarget: a style with the target's id (and type), or the same type and
// display name, maps to the target's; a same-id style of another type is
// copied under a new id.
func TestPlanStyles_KeepTarget(t *testing.T) {
	src := stylesPkg(t, "", normal+
		sty("paragraph", "Heading1", "heading 1", `<w:basedOn w:val="Normal"/><w:rPr><w:color w:val="FF0000"/></w:rPr>`)+
		sty("paragraph", "Quote2", "QUOTE", "")+
		sty("paragraph", "Strong", "Strong Para", ""))
	dst := stylesPkg(t, "", normal+
		sty("paragraph", "Heading1", "heading 1", "")+
		sty("paragraph", "Quote", "Quote", "")+
		sty("character", "Strong", "Strong", ""))
	pl := plan(t, NewCopier(dst, src), refsOf("Heading1", "Quote2", "Strong"), KeepTarget)
	if pl.Map["Heading1"] != "Heading1" || pl.Map["Quote2"] != "Quote" {
		t.Errorf("Map = %v", pl.Map)
	}
	if want := []string{"Strong→Strong_2/Strong Para b= n= l="}; !slices.Equal(copyList(pl), want) {
		t.Errorf("copies %q, want %q", copyList(pl), want)
	}
	if _, ok := pl.Map["Normal"]; ok {
		t.Error("basedOn of a mapped style was followed")
	}
}

// RenameSource: clashing ids and names get a "_N" suffix, past those the
// target and earlier copies hold; default styles still map.
func TestPlanStyles_RenameSource(t *testing.T) {
	src := stylesPkg(t, "", normal+
		sty("paragraph", "Heading1", "heading 1", `<w:basedOn w:val="Normal"/><w:next w:val="Heading1_2"/>`)+
		sty("paragraph", "Heading1_2", "Heading Extra", "")+
		sty("character", "Fancy", "Fancy", "")+
		sty("paragraph", "Plain", "", ""))
	dst := stylesPkg(t, "", `<w:style w:type="paragraph" w:default="1" w:styleId="Standard"><w:name w:val="Normal"/></w:style>`+
		sty("paragraph", "Heading1", "heading 1", "")+
		sty("paragraph", "heading1_2", "Taken", "")+
		sty("table", "Other", "fancy", "")+
		sty("paragraph", "Plain", "", ""))
	pl := plan(t, NewCopier(dst, src), refsOf("Heading1", "Fancy", "Plain"), RenameSource)
	want := []string{
		"Heading1→Heading1_3/heading 1_3 b=Standard n=Heading1_2_2 l=",
		"Fancy→Fancy/Fancy_2 b= n= l=",
		"Plain→Plain_2/ b= n= l=",
		"Heading1_2→Heading1_2_2/Heading Extra b= n= l=",
	}
	if got := copyList(pl); !slices.Equal(got, want) {
		t.Errorf("copies\n%q\nwant\n%q", got, want)
	}
	if pl.Map["Normal"] != "Standard" {
		t.Errorf("Normal → %q, want the target's default Standard", pl.Map["Normal"])
	}
}

// A German document's styles (ids Standard, berschrift1, names in English)
// map to an English document's by display name and by default-ness.
func TestPlanStyles_BuiltinEquivalents(t *testing.T) {
	src := openFixture(t, "poi/Styles.docx")
	dst := openFixture(t, "word/heading_styles.docx")
	var refs wml.StyleRefs
	if err := refs.ScanBlocks(src.DocPart.Body().Children); err != nil {
		t.Fatal(err)
	}
	refs.AddStyle("Standard")
	refs.AddStyle("Absatz-Standardschriftart")

	pl := plan(t, NewCopier(dst, src), &refs, KeepTarget)
	for from, to := range map[string]string{
		"berschrift1": "Heading1", "berschrift2": "Heading2", "berschrift3": "Heading3",
		"Standard": "Normal", "Absatz-Standardschriftart": "DefaultParagraphFont",
	} {
		if pl.Map[from] != to {
			t.Errorf("KeepTarget: %s → %q, want %s", from, pl.Map[from], to)
		}
	}
	if len(pl.Copies) != 0 {
		t.Errorf("KeepTarget copies %q", copyList(pl))
	}

	pl = plan(t, NewCopier(dst, src), &refs, RenameSource)
	if pl.Map["Standard"] != "Normal" {
		t.Errorf("RenameSource: Standard → %q, want Normal", pl.Map["Standard"])
	}
	got := map[string]StyleCopy{}
	for _, cp := range pl.Copies {
		got[cp.SrcID] = cp
	}
	h1 := got["berschrift1"]
	if h1.ID != "berschrift1" || h1.Name != "heading 1_2" || h1.BasedOn != "Normal" || h1.Link != "berschrift1Zchn" {
		t.Errorf("RenameSource: berschrift1 copy %+v", h1)
	}
	if _, ok := got["berschrift1Zchn"]; !ok {
		t.Error("RenameSource: the linked character style was not copied")
	}
}

// A basedOn cycle is copied without its closing link; a self-reference too.
func TestPlanStyles_Cycle(t *testing.T) {
	src := stylesPkg(t, "",
		sty("paragraph", "A", "A", `<w:basedOn w:val="B"/>`)+
			sty("paragraph", "B", "B", `<w:basedOn w:val="C"/>`)+
			sty("paragraph", "C", "C", `<w:basedOn w:val="A"/>`)+
			sty("paragraph", "S", "S", `<w:basedOn w:val="S"/><w:next w:val="S"/>`)+
			sty("paragraph", "D", "D", `<w:basedOn w:val="A"/>`))
	dst := stylesPkg(t, "", "")
	pl := plan(t, NewCopier(dst, src), refsOf("D", "S"), KeepTarget)
	want := []string{
		"D→D/D b=A n= l=",
		"S→S/S b= n=S l=",
		"A→A/A b= n= l=",
		"B→B/B b=C n= l=",
		"C→C/C b=A n= l=",
	}
	if got := copyList(pl); !slices.Equal(got, want) {
		t.Errorf("copies\n%q\nwant\n%q", got, want)
	}
}

// Styles the source does not define are reported, left alone in content and
// dropped from copies.
func TestPlanStyles_Missing(t *testing.T) {
	src := stylesPkg(t, "", sty("paragraph", "A", "A", `<w:basedOn w:val="Ghost"/><w:next w:val="Ghost2"/><w:link w:val="Ghost3"/>`))
	dst := stylesPkg(t, "", sty("paragraph", "Nope", "Nope", ""))
	pl := plan(t, NewCopier(dst, src), refsOf("Nope", "A"), KeepTarget)
	if want := []string{"Ghost", "Ghost2", "Ghost3", "Nope"}; !slices.Equal(pl.Missing, want) {
		t.Errorf("Missing = %q, want %q", pl.Missing, want)
	}
	if want := []string{"A→A/A b= n= l="}; !slices.Equal(copyList(pl), want) {
		t.Errorf("copies %q, want %q", copyList(pl), want)
	}
	if _, ok := pl.Map["Nope"]; ok {
		t.Error("a missing style is in Map")
	}
	if _, err := NewCopier(dst, src).PlanStyles(refsOf("A"), StyleConflict(7)); err == nil {
		t.Error("an unknown conflict rule was accepted")
	}
}

const numberingStyles = `<w:style w:type="numbering" w:styleId="MyList"><w:name w:val="My List"/>` +
	`<w:pPr><w:numPr><w:numId w:val="2"/></w:numPr></w:pPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="ListHead"><w:name w:val="List Head"/>` +
	`<w:pPr><w:numPr><w:numId w:val="2"/></w:numPr></w:pPr></w:style>` +
	`<w:style w:type="paragraph" w:styleId="Over"><w:name w:val="Over"/></w:style>`

const numberingDefs = `<w:abstractNum w:abstractNumId="0"><w:numStyleLink w:val="MyList"/></w:abstractNum>` +
	`<w:abstractNum w:abstractNumId="1"><w:styleLink w:val="MyList"/>` +
	`<w:lvl w:ilvl="0"><w:start w:val="1"/><w:pStyle w:val="ListHead"/></w:lvl></w:abstractNum>` +
	`<w:num w:numId="1"><w:abstractNumId w:val="0"/>` +
	`<w:lvlOverride w:ilvl="1"><w:lvl w:ilvl="1"><w:pStyle w:val="Over"/></w:lvl></w:lvlOverride></w:num>` +
	`<w:num w:numId="2"><w:abstractNumId w:val="1"/></w:num>`

// Lists pull in the styles they name, and copied styles the lists they
// carry; ApplyStyles renumbers the copies' lists with the list map.
func TestPlanStyles_NumberingClosure(t *testing.T) {
	src := stylesPkg(t, "", numberingStyles)
	withNumbering(t, src, numberingDefs)
	dst := stylesPkg(t, "", "")
	var refs wml.StyleRefs
	refs.AddNum(1)
	c := NewCopier(dst, src)
	pl := plan(t, c, &refs, KeepTarget)
	want := []string{"MyList→MyList/My List b= n= l=", "Over→Over/Over b= n= l=", "ListHead→ListHead/List Head b= n= l="}
	if got := copyList(pl); !slices.Equal(got, want) {
		t.Errorf("copies\n%q\nwant\n%q", got, want)
	}
	if want := []int64{1, 2}; !slices.Equal(pl.NumIDs, want) {
		t.Errorf("NumIDs = %v, want %v", pl.NumIDs, want)
	}
	if err := c.ApplyStyles(pl, map[int64]int64{2: 7}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"MyList", "ListHead"} {
		var r wml.StyleRefs
		if err := r.Scan(dst.StyPart.Styles().ByID(id)); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(r.NumIDs, []int64{7}) {
			t.Errorf("%s carries lists %v, want [7]", id, r.NumIDs)
		}
	}
}

// ApplyStyles writes the planned copies: new id and name, planned links,
// no w:default, no tracked changes, the source root's namespaces; it is
// refused for a stale plan.
func TestApplyStyles(t *testing.T) {
	src := stylesPkg(t, `xmlns:w14="`+ns.W14+`" xmlns:mc="`+ns.MC+`" mc:Ignorable="w14"`,
		`<w:style w:type="paragraph" w:default="1" w:styleId="Body"><w:name w:val="Body"/>`+
			`<w:basedOn w:val="Base"/><w:link w:val="BodyChar"/><w:pPr><w:jc w:val="center"/>`+
			`<w:pPrChange w:id="9" w:author="a"><w:pPr/></w:pPrChange></w:pPr>`+
			`<w:rPr><w:b/><w:rPrChange w:id="10" w:author="a"><w:rPr/></w:rPrChange></w:rPr></w:style>`+
			sty("paragraph", "Base", "Base", `<w14:ext w14:val="1"/>`)+
			sty("character", "BodyChar", "Body Char", `<w:link w:val="Body"/>`))
	// The target has no default paragraph style, so the source's default is
	// copied (not mapped), without w:default.
	dst := stylesPkg(t, "", sty("paragraph", "Body", "body", ""))
	c := NewCopier(dst, src)
	pl := plan(t, c, refsOf("Body"), RenameSource)

	snap, err := dst.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	before := saveBytes(t, dst)
	if err := c.ApplyStyles(pl, nil); err != nil {
		t.Fatal(err)
	}
	styles := dst.StyPart.Styles()
	body := styles.ByID("Body_2")
	if body == nil || body.Name != "Body_2" || body.Default || body.BasedOn() != "Base" || body.Link() != "BodyChar" {
		t.Fatalf("copy %+v", body)
	}
	if styles.ByID("BodyChar").Link() != "Body_2" {
		t.Errorf("BodyChar links to %q, want Body_2", styles.ByID("BodyChar").Link())
	}
	_, re := saveReopen(t, dst, "")
	data := re.pkg.Part(re.styPath)
	for _, bad := range []string{"pPrChange", "rPrChange"} {
		if bytes.Contains(data, []byte(bad)) {
			t.Errorf("styles.xml keeps %s", bad)
		}
	}
	if decls, ign := rootDecls(t, data); decls["w14"] != ns.W14 || !strings.Contains(ign, "w14") {
		t.Errorf("styles root declares %v, mc:Ignorable %q", decls, ign)
	}
	checkUniqueStyles(t, re)

	if err := c.ApplyStyles(pl, nil); !errors.Is(err, ErrStalePlan) {
		t.Errorf("second apply: %v", err)
	}
	if err := NewCopier(dst, src).ApplyStyles(pl, nil); !errors.Is(err, ErrStalePlan) {
		t.Errorf("apply by another copier: %v", err)
	}
	pl2 := plan(t, c, refsOf("Body"), RenameSource)
	styles.Styles = append(styles.Styles, &wml.CT_Style{StyleID: pl2.Copies[0].ID, Type: "paragraph"})
	if err := c.ApplyStyles(pl2, nil); !errors.Is(err, ErrStalePlan) {
		t.Errorf("apply over a taken id: %v", err)
	}

	dst.Restore(snap)
	if got := saveBytes(t, dst); !bytes.Equal(got, before) {
		t.Errorf("Restore left the styles changed:\n%s", got)
	}
}

// Appending a document to itself copies no style under either rule.
func TestPlanStyles_SelfAppend(t *testing.T) {
	p := openFixture(t, "word/heading_styles.docx")
	var refs wml.StyleRefs
	if err := refs.ScanBlocks(p.DocPart.Body().Children); err != nil {
		t.Fatal(err)
	}
	for _, conflict := range []StyleConflict{KeepTarget, RenameSource} {
		pl := plan(t, NewCopier(p, p), &refs, conflict)
		if len(pl.Copies) != 0 || len(pl.Map) == 0 {
			t.Errorf("%d: copies %q, map %v", conflict, copyList(pl), pl.Map)
		}
		for k, v := range pl.Map {
			if k != v {
				t.Errorf("%d: %s → %s", conflict, k, v)
			}
		}
	}
}

// checkUniqueStyles fails when two styles share an id or a display name
// (ignoring case).
func checkUniqueStyles(t *testing.T, p *Package) {
	t.Helper()
	ids, names := map[string]bool{}, map[string]bool{}
	for _, s := range p.StyPart.Styles().Styles {
		if id := strings.ToLower(s.StyleID); ids[id] {
			t.Errorf("duplicate style id %q", s.StyleID)
		} else {
			ids[id] = true
		}
		if name := strings.ToLower(s.Name); name != "" && names[name] {
			t.Errorf("duplicate style name %q", s.Name)
		} else {
			names[name] = true
		}
	}
}

// styleRef is one style reference in content.
type styleRef struct{ kind, id string }

var refKinds = map[string]string{"pStyle": "paragraph", "rStyle": "character", "tblStyle": "table"}

// contentStyleRefs returns every pStyle, rStyle and tblStyle in blocks.
func contentStyleRefs(t *testing.T, blocks []wml.BlockElement) []styleRef {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(blocksXML(t, blocks)))
	var out []styleRef
	for {
		tok, err := dec.Token()
		if err != nil {
			return out
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Space == ns.W && refKinds[se.Name.Local] != "" {
			for _, a := range se.Attr {
				if a.Name.Local == "val" {
					out = append(out, styleRef{refKinds[se.Name.Local], a.Value})
				}
			}
		}
	}
}

// Source body content is appended with its styles: every style reference
// the source resolved resolves in the result to a style of the right type,
// and no two styles share an id or a name.
func TestAppendStyles_EndToEnd(t *testing.T) {
	for _, tc := range []struct{ src, dst string }{
		{"poi/Styles.docx", "word/heading_styles.docx"},
		{"word/heading_styles.docx", "poi/Styles.docx"},
		{"poi/heading123.docx", "word/heading_styles.docx"},
		{"poi/TestDocument.docx", ""},
		{"poi/TestTableColumns.docx", "poi/Styles.docx"}, // tblStyle
		{"poi/TestTableCellAlign.docx", "poi/TestTableColumns.docx"},
		{"poi/Numbering.docx", "word/heading_styles.docx"},
		{"word/heading_styles.docx", "word/heading_styles.docx"},
	} {
		for _, conflict := range []StyleConflict{KeepTarget, RenameSource} {
			dstBase := "new"
			if tc.dst != "" {
				dstBase = strings.TrimSuffix(path.Base(tc.dst), ".docx")
			}
			name := fmt.Sprintf("styles-%d-%s-to-%s.docx", conflict, strings.TrimSuffix(path.Base(tc.src), ".docx"), dstBase)
			t.Run(name, func(t *testing.T) {
				appendWithStyles(t, tc.src, tc.dst, conflict, name)
			})
		}
	}
}

func appendWithStyles(t *testing.T, srcName, dstName string, conflict StyleConflict, out string) {
	t.Helper()
	src := openFixture(t, srcName)
	dst := New()
	if dstName != "" {
		dst = openFixture(t, dstName)
	}
	srcBlocks := append([]wml.BlockElement(nil), src.DocPart.Body().Children...)
	srcStyles := stylesOf(src)

	c := NewCopier(dst, src)
	var refs wml.StyleRefs
	if err := refs.ScanBlocks(srcBlocks); err != nil {
		t.Fatal(err)
	}
	pl := plan(t, c, &refs, conflict)
	t.Logf("%d styles used, %d mapped or copied, %d copied, missing %q", len(refs.Styles), len(pl.Map), len(pl.Copies), pl.Missing)
	if err := c.ApplyStyles(pl, nil); err != nil {
		t.Fatal(err)
	}
	// Lists are not copied yet (P3c.11c): numbering is dropped from the copy.
	fx := appendFixup(t, dst, src, c)
	fx.StyleMap = pl.Map
	body := dst.DocPart.Body()
	before := len(body.Children)
	for _, b := range srcBlocks {
		cp, err := wml.CloneWith(b, fx)
		if err != nil {
			t.Fatal(err)
		}
		if p, ok := cp.(*wml.CT_P); ok && p.PPr != nil {
			p.PPr.SectPr = nil
			p.PPr.ClearNumPr()
		}
		body.Children = append(body.Children, cp)
	}
	_, re := saveReopen(t, dst, out)
	checkPackage(t, re)
	checkUniqueStyles(t, re)

	got := contentStyleRefs(t, re.DocPart.Body().Children[before:before+len(srcBlocks)])
	want := contentStyleRefs(t, srcBlocks)
	if len(got) != len(want) {
		t.Fatalf("%d style references after the append, %d in the source", len(got), len(want))
	}
	styles := re.StyPart.Styles()
	for i, r := range want {
		s := srcStyles.ByID(r.id)
		if s == nil || s.Type != r.kind {
			continue // broken in the source already
		}
		if got[i].id != pl.Map[r.id] {
			t.Errorf("%s %q became %q, plan says %q", r.kind, r.id, got[i].id, pl.Map[r.id])
		}
		if ts := styles.ByID(got[i].id); ts == nil || ts.Type != r.kind {
			t.Errorf("%s %q → %q, which is not a %s style of the result", r.kind, r.id, got[i].id, r.kind)
		}
	}
	for _, cp := range pl.Copies {
		ts := styles.ByID(cp.ID)
		if ts == nil {
			t.Errorf("copy %q missing", cp.ID)
			continue
		}
		for _, ref := range []string{ts.BasedOn(), ts.Next(), ts.Link()} {
			if ref != "" && styles.ByID(ref) == nil {
				t.Errorf("copy %q refers to %q, which the result lacks", cp.ID, ref)
			}
		}
	}
}

// appendFixup is appendBody's fix-up, for a caller that clones itself.
func appendFixup(t *testing.T, dst, src *Package, c *Copier) *wml.CloneFixup {
	t.Helper()
	m := dst.MergeRootNamespaces(src)
	var scan wml.IDScan
	wml.ScanBlocks(dst.DocPart.Body().Children, &scan)
	relMap := c.RelMap(src.DocPath(), dst.DocPath())
	m.Apply()
	return &wml.CloneFixup{
		StripParaIDs:       true,
		DropBookmarks:      true,
		DropCommentAnchors: true,
		NextDocPrID:        scan.DocPrAllocator(),
		RelMap: func(old string) (string, bool, error) {
			id, ok, err := relMap(old)
			if errors.Is(err, ErrUncopiedRelationship) {
				return "", false, nil
			}
			return id, ok, err
		},
		Prefixes: m.Prefixes,
	}
}
