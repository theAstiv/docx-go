package wml_test

import (
	"bytes"
	"encoding/xml"
	"regexp"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/roundtrip"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

var stylesName = ns.Qn("w:styles")
var styleName = ns.Qn("w:style")

func TestCT_Styles_RoundTrip_Empty(t *testing.T) {
	roundtrip.Verify[*wml.CT_Styles](t, &wml.CT_Styles{}, stylesName)
}

func TestCT_Styles_RoundTrip_WithStyles(t *testing.T) {
	s := &wml.CT_Styles{}
	norm := &wml.CT_Style{
		StyleID: "Normal",
		Type:    "paragraph",
		Default: true,
		Name:    "Normal",
	}
	heading := &wml.CT_Style{
		StyleID: "Heading1",
		Type:    "paragraph",
		Name:    "heading 1",
	}
	heading.PPr = &wml.CT_PPr{}
	heading.PPr.SetOutlineLevel(int64Ptr(0))
	s.Styles = append(s.Styles, norm, heading)
	roundtrip.Verify[*wml.CT_Styles](t, s, stylesName)
}

func TestCT_Style_RoundTrip_Empty(t *testing.T) {
	roundtrip.Verify[*wml.CT_Style](t, &wml.CT_Style{}, styleName)
}

func TestCT_Style_RoundTrip_ParagraphStyle(t *testing.T) {
	s := &wml.CT_Style{
		StyleID: "Heading1",
		Type:    "paragraph",
		Name:    "heading 1",
	}
	s.PPr = &wml.CT_PPr{}
	s.PPr.SetOutlineLevel(int64Ptr(0))
	s.PPr.SetKeepNext(boolPtr(true))
	s.RPr = &wml.CT_RPr{}
	s.RPr.SetBold(boolPtr(true))
	roundtrip.Verify[*wml.CT_Style](t, s, styleName)
}

func TestCT_Style_RoundTrip_CharacterStyle(t *testing.T) {
	s := &wml.CT_Style{
		StyleID: "Strong",
		Type:    "character",
		Name:    "Strong",
	}
	s.RPr = &wml.CT_RPr{}
	s.RPr.SetBold(boolPtr(true))
	roundtrip.Verify[*wml.CT_Style](t, s, styleName)
}

func TestCT_Styles_ByID(t *testing.T) {
	s := &wml.CT_Styles{}
	s.Styles = append(s.Styles,
		&wml.CT_Style{StyleID: "Normal", Type: "paragraph"},
		&wml.CT_Style{StyleID: "Heading1", Type: "paragraph"},
	)
	if got := s.ByID("Normal"); got == nil {
		t.Error("ByID(Normal) should find the style")
	}
	if got := s.ByID("Missing"); got != nil {
		t.Error("ByID(Missing) should return nil")
	}
}

func int64Ptr(v int64) *int64 { return &v }

func TestCT_Style_Accessors_SchemaOrder(t *testing.T) {
	s := &wml.CT_Style{StyleID: "Heading1", Type: "paragraph", Name: "heading 1"}
	s.PPr = &wml.CT_PPr{}
	s.PPr.SetKeepNext(boolPtr(true))
	// Set out of schema order on purpose.
	s.SetQFormat(boolPtr(true))
	s.SetUIPriority(int64Ptr(9))
	s.SetLink("Heading1Char")
	s.SetNext("Normal")
	s.SetBasedOn("Normal")
	s.SetUnhideWhenUsed(boolPtr(true))
	s.SetSemiHidden(boolPtr(false))

	out, err := xml.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	order := []string{"basedOn", "next", "link", "uiPriority", "semiHidden", "unhideWhenUsed", "qFormat", "pPr"}
	last := -1
	for _, name := range order {
		i := strings.Index(got, "<"+name)
		if i < 0 {
			t.Fatalf("missing <%s> in %s", name, got)
		}
		if i < last {
			t.Errorf("<%s> out of schema order in %s", name, got)
		}
		last = i
	}

	if s.BasedOn() != "Normal" || s.Next() != "Normal" || s.Link() != "Heading1Char" {
		t.Errorf("string accessors: %q %q %q", s.BasedOn(), s.Next(), s.Link())
	}
	if p := s.UIPriority(); p == nil || *p != 9 {
		t.Errorf("UIPriority = %v, want 9", p)
	}
	if v := s.SemiHidden(); v == nil || *v {
		t.Errorf("SemiHidden = %v, want &false", v)
	}
	roundtrip.Verify[*wml.CT_Style](t, s, styleName)

	s.SetBasedOn("")
	s.SetUIPriority(nil)
	s.SetQFormat(nil)
	if s.BasedOn() != "" || s.UIPriority() != nil || s.QFormat() != nil {
		t.Error("clearing accessors should remove the elements")
	}
}

// w:default and w:customStyle are ST_OnOff: every lexical form is read, and
// the source spelling is written back while the value is unchanged.
func TestCT_Style_OnOffAttrs(t *testing.T) {
	cases := []struct {
		def, custom   string
		isDef, isCust bool
	}{
		{"on", "On", true, true},
		{"On", "true", true, true},
		{"True", "1", true, true},
		{"1", "ON", true, true},
		{"0", "off", false, false},
		{"false", "Off", false, false},
		{"bogus", "", false, false}, // invalid: not a default, kept as written
	}
	for _, c := range cases {
		attrs := ` w:default="` + c.def + `"`
		if c.custom != "" {
			attrs += ` w:customStyle="` + c.custom + `"`
		}
		src := `<w:style xmlns:w="` + ns.W + `" w:type="paragraph"` + attrs + ` w:styleId="X"><w:name w:val="X"/></w:style>`
		s := new(wml.CT_Style)
		if err := roundtrip.Fidelity(s, []byte(src)); err != nil {
			t.Errorf("%s: %v", attrs, err)
		}
		if s.Default != c.isDef || s.CustomStyle != c.isCust {
			t.Errorf("%s: Default=%v CustomStyle=%v, want %v %v", attrs, s.Default, s.CustomStyle, c.isDef, c.isCust)
		}
	}
}

// A changed value is written in canonical form; clearing drops the attribute.
func TestCT_Style_OnOffAttrsEdited(t *testing.T) {
	src := `<w:style xmlns:w="` + ns.W + `" w:type="paragraph" w:default="on" w:customStyle="off" w:styleId="X"/>`
	s := new(wml.CT_Style)
	if err := xml.Unmarshal([]byte(src), s); err != nil {
		t.Fatal(err)
	}
	s.Default = false
	s.CustomStyle = true
	out, err := xml.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(out); strings.Contains(got, `default=`) || !strings.Contains(got, `customStyle="1"`) {
		t.Errorf("edited style: %s", got)
	}
}

// Attributes w:style does not model (extensions in other namespaces, ones
// Word adds, a namesake of a modelled attribute in another namespace) are
// written back unchanged, after the modelled ones.
func TestCT_Style_UnmodelledAttrsKept(t *testing.T) {
	src := `<w:style xmlns:w="` + ns.W + `" xmlns:x="http://example.com/x" w:type="paragraph" w:default="1"` +
		` w:styleId="X" w:customStyle="1" x:type="ext" x:flag="on" w:future="7"><w:name w:val="X"/></w:style>`
	s := new(wml.CT_Style)
	if err := roundtrip.Fidelity(s, []byte(src)); err != nil {
		t.Fatal(err)
	}
	if s.Type != "paragraph" || s.StyleID != "X" || !s.Default || !s.CustomStyle {
		t.Errorf("modelled attrs: type=%q id=%q default=%v custom=%v", s.Type, s.StyleID, s.Default, s.CustomStyle)
	}
	roundtrip.VerifyBytes[*wml.CT_Style](t, []byte(src), styleName)

	// The marshalled order is fixed: modelled attributes, then the others
	// in source order.
	out, err := xml.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	got := regexp.MustCompile(`\s(?:[\w-]+:)?(type|styleId|default|customStyle|flag|future)="([^"]*)"`).FindAllStringSubmatch(string(out), -1)
	var names []string
	for _, m := range got {
		names = append(names, m[1]+"="+m[2])
	}
	if want := "type=paragraph styleId=X default=1 customStyle=1 type=ext flag=on future=7"; strings.Join(names, " ") != want {
		t.Errorf("attribute order = %v, want %s\n%s", names, want, out)
	}
	if bytes.Contains(out, []byte("_xmlns")) {
		t.Errorf("namespace declaration kept as an attribute:\n%s", out)
	}
}

// w:docDefaults and its wrappers keep attributes they do not model.
func TestCT_Styles_DocDefaults_AttrsKept(t *testing.T) {
	src := `<w:styles xmlns:w="` + ns.W + `" xmlns:x="http://example.com/x"><w:docDefaults x:a="1">` +
		`<w:rPrDefault x:b="2"><w:rPr><w:sz w:val="22"/></w:rPr></w:rPrDefault>` +
		`<w:pPrDefault x:c="3"/></w:docDefaults></w:styles>`
	if err := roundtrip.Fidelity(new(wml.CT_Styles), []byte(src)); err != nil {
		t.Fatal(err)
	}
	roundtrip.VerifyBytes[*wml.CT_Styles](t, []byte(src), stylesName)
}

func TestCT_Style_UnknownPreChildKept(t *testing.T) {
	src := `<w:style xmlns:w="` + ns.W + `" w:type="paragraph" w:styleId="X">` +
		`<w:name w:val="X"/><w:rsid w:val="00AB12CD"/><w:pPr/></w:style>`
	roundtrip.VerifyBytes[*wml.CT_Style](t, []byte(src), styleName)
}

// Wrappers read without their inner element, and unknown children of a
// wrapper, must come back where they were: no invented w:rPr/w:pPr, and
// nothing promoted from the wrapper to w:docDefaults.
func TestCT_Styles_DocDefaults_PreservesWrapperContent(t *testing.T) {
	for name, inner := range map[string]string{
		"bare wrappers":         `<w:rPrDefault/><w:pPrDefault/>`,
		"unknown in bare":       `<w:rPrDefault><w14:ext xmlns:w14="http://example.com/w14"/></w:rPrDefault><w:pPrDefault/>`,
		"unknown beside inner":  `<w:rPrDefault><w:rPr><w:sz w:val="22"/></w:rPr><w14:ext xmlns:w14="http://example.com/w14"/></w:rPrDefault>`,
		"unknown in pPrDefault": `<w:pPrDefault><w14:ext xmlns:w14="http://example.com/w14"/></w:pPrDefault>`,
	} {
		t.Run(name, func(t *testing.T) {
			src := `<w:styles xmlns:w="` + ns.W + `"><w:docDefaults>` + inner + `</w:docDefaults></w:styles>`
			roundtrip.VerifyBytes[*wml.CT_Styles](t, []byte(src), stylesName)

			var s wml.CT_Styles
			if err := xml.Unmarshal([]byte(src), &s); err != nil {
				t.Fatal(err)
			}
			out, err := xml.Marshal(&s)
			if err != nil {
				t.Fatal(err)
			}
			// encoding/xml writes the default namespace, so tags are unprefixed.
			if hasRPr := regexp.MustCompile(`<rPr[ >/]`).Match(out); hasRPr != strings.Contains(inner, "<w:rPr>") {
				t.Errorf("w:rPr presence changed on save:\n in: %s\nout: %s", inner, out)
			}
			if regexp.MustCompile(`<pPr[ >/]`).Match(out) {
				t.Errorf("w:pPr invented on save:\n in: %s\nout: %s", inner, out)
			}
		})
	}
}

// Setting a property on a bare wrapper's content must write the inner element.
func TestCT_Styles_DocDefaults_BareWrapperThenSet(t *testing.T) {
	src := `<w:styles xmlns:w="` + ns.W + `"><w:docDefaults><w:rPrDefault/></w:docDefaults></w:styles>`
	var s wml.CT_Styles
	if err := xml.Unmarshal([]byte(src), &s); err != nil {
		t.Fatal(err)
	}
	s.DocDefaults.RPr.SetFontASCII("Calibri")
	out, err := xml.Marshal(&s)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(out, []byte("Calibri")) {
		t.Errorf("property set on bare wrapper lost:\n%s", out)
	}
}

func TestCT_Styles_DocDefaults_RoundTrip(t *testing.T) {
	src := `<w:styles xmlns:w="` + ns.W + `"><w:docDefaults>` +
		`<w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri"/><w:sz w:val="22"/></w:rPr></w:rPrDefault>` +
		`<w:pPrDefault><w:pPr><w:spacing w:after="160" w:line="259" w:lineRule="auto"/></w:pPr></w:pPrDefault>` +
		`</w:docDefaults><w:latentStyles w:count="1"/></w:styles>`
	roundtrip.VerifyBytes[*wml.CT_Styles](t, []byte(src), stylesName)

	var s wml.CT_Styles
	if err := xml.Unmarshal([]byte(src), &s); err != nil {
		t.Fatal(err)
	}
	if s.DocDefaults == nil || s.DocDefaults.RPr == nil || s.DocDefaults.PPr == nil {
		t.Fatalf("DocDefaults not typed: %+v", s.DocDefaults)
	}
	if got := s.DocDefaults.RPr.FontASCII(); got != "Calibri" {
		t.Errorf("default font = %q, want Calibri", got)
	}
}

// A table style read without w:pPr/w:rPr keeps w:tblPr after an w:rPr set
// later: the split follows the schema, not the source order.
func TestCT_Style_TblPrStaysAfterLaterRPr(t *testing.T) {
	src := `<w:style xmlns:w="` + ns.W + `" w:type="table" w:styleId="T"><w:name w:val="T"/>` +
		`<w:tblPr><w:tblInd w:w="0" w:type="dxa"/></w:tblPr><w:uiPriority w:val="59"/><w:rsid w:val="00AB"/></w:style>`
	var s wml.CT_Style
	if err := xml.Unmarshal([]byte(src), &s); err != nil {
		t.Fatal(err)
	}
	s.RPr = &wml.CT_RPr{}
	s.RPr.SetBold(boolPtr(true))
	s.PPr = &wml.CT_PPr{}
	s.PPr.SetKeepNext(boolPtr(true))
	out, err := xml.Marshal(&s)
	if err != nil {
		t.Fatal(err)
	}
	order := regexp.MustCompile(`<(?:\w+:)?(uiPriority|rsid|pPr|rPr|tblPr)\b`).FindAllStringSubmatch(string(out), -1)
	var got []string
	for _, m := range order {
		got = append(got, m[1])
	}
	if want := "uiPriority rsid pPr rPr tblPr"; strings.Join(got, " ") != want {
		t.Errorf("child order = %v, want %s\n%s", got, want, out)
	}
}
