package wml_test

import (
	"encoding/xml"
	"errors"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

const remapNS = cloneNS + ` xmlns:r="` + ns.R + `" xmlns:wp="` + ns.WP + `" xmlns:a="` + ns.A +
	`" xmlns:pic="` + ns.PIC + `" xmlns:v="` + ns.V + `" xmlns:o="` + ns.O + `" xmlns:wps="` + ns.WPS + `"`

// remapBody parses src as the content of a w:body with every namespace the
// remap tests use declared.
func remapBody(t *testing.T, src string) []wml.BlockElement {
	t.Helper()
	var b wml.CT_Body
	if err := xml.Unmarshal([]byte(`<w:body `+remapNS+`>`+src+`</w:body>`), &b); err != nil {
		t.Fatal(err)
	}
	return b.Children
}

// relAttrs returns every relationship reference in out (attributes in the
// relationships namespace and o:relid), in document order.
func relAttrs(t *testing.T, out []byte) []string {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader(string(out)))
	var got []string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if se, ok := tok.(xml.StartElement); ok {
			for _, a := range se.Attr {
				if a.Name.Space == ns.R || (a.Name.Space == ns.O && a.Name.Local == "relid") {
					got = append(got, se.Name.Local+"/"+a.Name.Local+"="+a.Value)
				}
			}
		}
	}
	return got
}

func cloneAll(t *testing.T, blocks []wml.BlockElement, fx *wml.CloneFixup) []byte {
	t.Helper()
	var out []byte
	for _, b := range blocks {
		cp, err := wml.CloneWith(b, fx)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, marshalOne(t, cp)...)
	}
	return out
}

// Every relationship reference is remapped, in typed content (a hyperlink,
// an inline picture, a paragraph's section break) and in raw content (a
// picture in a content control and in mc:AlternateContent, VML imagedata and
// an OLE object).
func TestCloneWith_RelMap(t *testing.T) {
	blip := func(id string) string {
		return `<w:drawing><wp:inline><wp:extent cx="1" cy="1"/><wp:docPr id="1" name="p"/>` +
			`<a:graphic><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:pic>` +
			`<pic:nvPicPr><pic:cNvPr id="0" name="p"/><pic:cNvPicPr/></pic:nvPicPr>` +
			`<pic:blipFill><a:blip r:embed="` + id + `"/></pic:blipFill><pic:spPr/></pic:pic></a:graphicData></a:graphic>` +
			`</wp:inline></w:drawing>`
	}
	src := `<w:p><w:hyperlink r:id="rId1"><w:r><w:t>link</w:t></w:r></w:hyperlink>` +
		`<w:r>` + blip("rId2") + `</w:r></w:p>` +
		`<w:sdt><w:sdtContent><w:p><w:r>` + blip("rId3") + `</w:r>` +
		`<w:r><mc:AlternateContent><mc:Choice Requires="wps">` + blip("rId2") + `</mc:Choice>` +
		`<mc:Fallback><w:pict><v:shape><v:imagedata r:id="rId4" o:relid="rId5"/></v:shape></w:pict></mc:Fallback></mc:AlternateContent></w:r>` +
		`<w:r><w:object><o:OLEObject r:id="rId6" ProgID="Package"/></w:object></w:r>` +
		`<w:r><w:t>gone</w:t></w:r></w:p></w:sdtContent></w:sdt>` +
		`<w:p><w:pPr><w:sectPr><w:headerReference w:type="default" r:id="rId7"/><w:pgSz w:w="12240" w:h="15840"/></w:sectPr></w:pPr></w:p>` +
		`<w:p><w:hyperlink r:id="rId99"><w:r><w:t>dangling</w:t></w:r></w:hyperlink></w:p>`
	blocks := remapBody(t, src)

	var asked []string
	fx := &wml.CloneFixup{RelMap: func(old string) (string, bool, error) {
		asked = append(asked, old)
		if old == "rId99" {
			return "", false, nil
		}
		return "new" + strings.TrimPrefix(old, "rId"), true, nil
	}}
	got := relAttrs(t, cloneAll(t, blocks, fx))
	want := []string{
		"hyperlink/id=new1", "blip/embed=new2",
		"blip/embed=new3", "blip/embed=new2", "imagedata/id=new4", "imagedata/relid=new5", "OLEObject/id=new6",
		"headerReference/id=new7",
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("references:\n got %v\nwant %v", got, want)
	}
	if fx.DroppedRels != 1 {
		t.Errorf("DroppedRels = %d, want 1", fx.DroppedRels)
	}
	if len(asked) != 9 {
		t.Errorf("RelMap called %d times (%v), want 9", len(asked), asked)
	}

	// The originals still refer to the source ids.
	if orig := relAttrs(t, cloneAll(t, blocks, nil)); orig[0] != "hyperlink/id=rId1" {
		t.Errorf("original changed: %v", orig)
	}
}

func TestCloneWith_RelMapError(t *testing.T) {
	blocks := remapBody(t, `<w:p><w:hyperlink r:id="rId1"><w:r><w:t>x</w:t></w:r></w:hyperlink></w:p>`)
	boom := errors.New("boom")
	fx := &wml.CloneFixup{RelMap: func(string) (string, bool, error) { return "", false, boom }}
	if _, err := wml.CloneWith(blocks[0], fx); !errors.Is(err, boom) {
		t.Errorf("CloneWith error = %v, want %v", err, boom)
	}
}

func TestCloneWith_StyleAndNumMap(t *testing.T) {
	src := `<w:p><w:pPr><w:pStyle w:val="Heading1"/><w:numPr><w:ilvl w:val="0"/><w:numId w:val="3"/></w:numPr>` +
		`<w:pPrChange w:id="1" w:author="a"><w:pPr><w:pStyle w:val="Normal"/><w:numPr><w:numId w:val="0"/></w:numPr></w:pPr></w:pPrChange></w:pPr>` +
		`<w:r><w:rPr><w:rStyle w:val="Strong"/></w:rPr><w:t>x</w:t></w:r></w:p>` +
		`<w:tbl><w:tblPr><w:tblStyle w:val="TableGrid"/></w:tblPr><w:tblGrid><w:gridCol w:w="1"/></w:tblGrid>` +
		`<w:tr><w:tc><w:sdt><w:sdtContent><w:p><w:pPr><w:pStyle w:val="Heading1"/><w:numPr><w:numId w:val="3"/></w:numPr></w:pPr></w:p>` +
		`</w:sdtContent></w:sdt><w:p/></w:tc></w:tr></w:tbl>`
	fx := &wml.CloneFixup{
		StyleMap: map[string]string{"Heading1": "Heading1_2", "Strong": "Strong0", "TableGrid": "Grid"},
		NumMap:   map[int64]int64{3: 12},
	}
	out := string(cloneAll(t, remapBody(t, src), fx))
	for _, want := range []string{`"Heading1_2"`, `"Strong0"`, `"Grid"`, `"Normal"`, `"12"`} {
		if !strings.Contains(out, want) {
			t.Errorf("copy lacks %s:\n%s", want, out)
		}
	}
	if n := strings.Count(out, `"Heading1_2"`); n != 2 {
		t.Errorf("Heading1 renamed %d times, want 2 (typed and in the content control)", n)
	}
	if n := strings.Count(out, `"12"`); n != 2 {
		t.Errorf("numId 3 renumbered %d times, want 2", n)
	}
	for _, gone := range []string{`"Heading1"`, `"3"`, `"TableGrid"`} {
		if strings.Contains(out, gone) {
			t.Errorf("copy still holds %s:\n%s", gone, out)
		}
	}
	// numId 0 (no list) is not in the map and stays.
	if !strings.Contains(out, `"0"`) {
		t.Errorf("numId 0 lost:\n%s", out)
	}
}

// A list definition cloned with a StyleMap names the renamed numbering
// styles in w:styleLink and w:numStyleLink, and level paragraph styles.
func TestCloneWith_StyleMapListLinks(t *testing.T) {
	a := new(wml.CT_AbstractNum)
	decodeInto(t, a, `<w:abstractNum `+wNS+` w:abstractNumId="1"><w:styleLink w:val="L"/><w:numStyleLink w:val="M"/>`+
		`<w:lvl w:ilvl="0"><w:pStyle w:val="H1"/></w:lvl></w:abstractNum>`)
	cp, err := wml.CloneWith(a, &wml.CloneFixup{StyleMap: map[string]string{"L": "L_2", "M": "M_2", "H1": "H1_2"}})
	if err != nil {
		t.Fatal(err)
	}
	if cp.StyleLink() != "L_2" || cp.NumStyleLink() != "M_2" || cp.LvlStyles()[0] != "H1_2" {
		t.Errorf("styleLink %q, numStyleLink %q, level styles %v", cp.StyleLink(), cp.NumStyleLink(), cp.LvlStyles())
	}
}

func TestCloneWith_Prefixes(t *testing.T) {
	src := `<w:p><w:r><mc:AlternateContent><mc:Choice Requires="wps w14"><w:t>new</w:t></mc:Choice>` +
		`<mc:Fallback><w:t>old</w:t></mc:Fallback></mc:AlternateContent></w:r>` +
		`<w:sdt><w:sdtPr mc:Ignorable="wps" mc:ProcessContent="wps:x w14:y"/><w:sdtContent><w:r><w:t>i</w:t></w:r></w:sdtContent></w:sdt></w:p>`
	fx := &wml.CloneFixup{Prefixes: map[string]string{"wps": "wps_2"}}
	out := string(cloneAll(t, remapBody(t, src), fx))
	for _, want := range []string{`Requires="wps_2 w14"`, `Ignorable="wps_2"`, `ProcessContent="wps_2:x w14:y"`} {
		if !strings.Contains(out, want) {
			t.Errorf("copy lacks %s:\n%s", want, out)
		}
	}
}

func TestMergeRootNamespaces(t *testing.T) {
	decl := func(p, uri string) xml.Attr { return xml.Attr{Name: xml.Name{Space: "xmlns", Local: p}, Value: uri} }
	ign := func(v string) xml.Attr { return xml.Attr{Name: xml.Name{Space: ns.MC, Local: "Ignorable"}, Value: v} }
	dst := []xml.Attr{decl("w", ns.W), decl("mc", ns.MC), decl("x", "urn:target-x"), decl("w14", ns.W14),
		decl("wps", "urn:target-wps"), ign("w14")}
	src := []xml.Attr{
		decl("w", ns.W),                    // same binding: nothing
		decl("ve", ns.MC),                  // dst binds MC as mc: renamed
		decl("w14", ns.W14),                // same
		decl("wp14", ns.WP14),              // free: added
		decl("x", "urn:source-x"),          // clash, no canonical prefix: x_2
		decl("wps", ns.WPS),                // clash, canonical prefix taken by the clash itself: wps_2
		decl("w15", ns.W15),                // free: added
		decl("g", ns.WPG),                  // free, but not canonical: added as wpg
		decl("v", "urn:not-vml"),           // free, no canonical prefix for the URI: kept
		ign("w14 wp14 x wps g undeclared"), // undeclared token dropped
	}
	before := append([]xml.Attr(nil), dst...)
	got, renames := wml.MergeRootNamespaces(dst, src)

	for i := range before {
		if dst[i] != before[i] {
			t.Fatalf("dst changed at %d: %v", i, dst[i])
		}
	}
	wantRenames := map[string]string{"ve": "mc", "x": "x_2", "wps": "wps_2", "g": "wpg"}
	if len(renames) != len(wantRenames) {
		t.Errorf("renames = %v, want %v", renames, wantRenames)
	}
	for k, v := range wantRenames {
		if renames[k] != v {
			t.Errorf("renames[%q] = %q, want %q", k, renames[k], v)
		}
	}
	bound := map[string]string{}
	ignorable := ""
	for _, a := range got {
		if a.Name.Space == "xmlns" {
			if prev, dup := bound[a.Name.Local]; dup {
				t.Errorf("prefix %q declared twice (%s, %s)", a.Name.Local, prev, a.Value)
			}
			bound[a.Name.Local] = a.Value
		}
		if a.Name.Space == ns.MC && a.Name.Local == "Ignorable" {
			ignorable = a.Value
		}
	}
	for p, uri := range map[string]string{"x": "urn:target-x", "x_2": "urn:source-x", "wps": "urn:target-wps",
		"wps_2": ns.WPS, "wp14": ns.WP14, "w15": ns.W15, "mc": ns.MC, "wpg": ns.WPG, "v": "urn:not-vml"} {
		if bound[p] != uri {
			t.Errorf("%s bound to %q, want %q", p, bound[p], uri)
		}
	}
	if _, ok := bound["ve"]; ok {
		t.Error("ve declared; it should be renamed to mc")
	}
	if ignorable != "w14 wp14 x_2 wps_2 wpg" {
		t.Errorf("mc:Ignorable = %q, want %q", ignorable, "w14 wp14 x_2 wps_2 wpg")
	}
}

// A target without mc:Ignorable gains one; a source without declarations
// changes nothing.
func TestMergeRootNamespaces_Edges(t *testing.T) {
	decl := func(p, uri string) xml.Attr { return xml.Attr{Name: xml.Name{Space: "xmlns", Local: p}, Value: uri} }
	got, renames := wml.MergeRootNamespaces(nil, []xml.Attr{decl("w14", ns.W14),
		{Name: xml.Name{Space: ns.MC, Local: "Ignorable"}, Value: "w14"}})
	if renames != nil {
		t.Errorf("renames = %v, want nil", renames)
	}
	if len(got) != 2 || got[1].Name.Local != "Ignorable" || got[1].Value != "w14" {
		t.Errorf("merged = %v", got)
	}
	dst := []xml.Attr{decl("w", ns.W)}
	got, renames = wml.MergeRootNamespaces(dst, nil)
	if renames != nil || len(got) != 1 || got[0] != dst[0] {
		t.Errorf("merge with empty source = %v, %v", got, renames)
	}
}
