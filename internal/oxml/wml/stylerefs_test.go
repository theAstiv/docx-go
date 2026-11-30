package wml_test

import (
	"encoding/xml"
	"slices"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// StyleRefs finds style and list references in typed and raw content alike,
// inside tracked property changes too, each once and in document order.
func TestStyleRefs_ScanBlocks(t *testing.T) {
	blocks := remapBody(t, `
<w:p><w:pPr><w:pStyle w:val="Heading1"/><w:numPr><w:ilvl w:val="0"/><w:numId w:val="3"/></w:numPr>
  <w:pPrChange w:id="1" w:author="a"><w:pPr><w:pStyle w:val="OldStyle"/></w:pPr></w:pPrChange></w:pPr>
  <w:r><w:rPr><w:rStyle w:val="Strong"/></w:rPr><w:t>x</w:t></w:r>
  <w:ins w:id="2" w:author="a"><w:r><w:rPr><w:rStyle w:val="Emphasis"/></w:rPr><w:t>y</w:t></w:r></w:ins></w:p>
<w:sdt><w:sdtContent><w:p><w:pPr><w:pStyle w:val="InSdt"/><w:numPr><w:numId w:val="0"/></w:numPr></w:pPr></w:p></w:sdtContent></w:sdt>
<w:tbl><w:tblPr><w:tblStyle w:val="TableGrid"/></w:tblPr><w:tblGrid><w:gridCol w:w="100"/></w:tblGrid>
  <w:tr><w:tc><w:p><w:pPr><w:pStyle w:val="Heading1"/><w:numPr><w:numId w:val=" 5 "/></w:numPr></w:pPr></w:p></w:tc></w:tr></w:tbl>
<w:p><w:pPr><w:numPr><w:numId w:val="3"/></w:numPr></w:pPr></w:p>`)
	var refs wml.StyleRefs
	if err := refs.ScanBlocks(blocks); err != nil {
		t.Fatal(err)
	}
	wantStyles := []string{"Heading1", "OldStyle", "Strong", "Emphasis", "InSdt", "TableGrid"}
	if !slices.Equal(refs.Styles, wantStyles) {
		t.Errorf("Styles = %q, want %q", refs.Styles, wantStyles)
	}
	if want := []int64{3, 5}; !slices.Equal(refs.NumIDs, want) {
		t.Errorf("NumIDs = %v, want %v", refs.NumIDs, want)
	}
}

// A list definition names styles through w:styleLink, w:numStyleLink and its
// levels' w:pStyle.
func TestStyleRefs_ScanAbstractNum(t *testing.T) {
	var an wml.CT_AbstractNum
	src := `<w:abstractNum ` + cloneNS + ` w:abstractNumId="1"><w:nsid w:val="1234ABCD"/>
<w:styleLink w:val="MyList"/><w:numStyleLink w:val="Other"/>
<w:lvl w:ilvl="0"><w:start w:val="1"/><w:pStyle w:val="ListHead"/></w:lvl></w:abstractNum>`
	if err := xml.Unmarshal([]byte(src), &an); err != nil {
		t.Fatal(err)
	}
	var refs wml.StyleRefs
	if err := refs.Scan(&an); err != nil {
		t.Fatal(err)
	}
	if want := []string{"MyList", "Other", "ListHead"}; !slices.Equal(refs.Styles, want) {
		t.Errorf("Styles = %q, want %q", refs.Styles, want)
	}
	refs.AddStyle("")
	refs.AddNum(0)
	refs.AddStyle("MyList")
	if len(refs.Styles) != 3 || len(refs.NumIDs) != 0 {
		t.Errorf("empty, zero and repeated ids were added: %q %v", refs.Styles, refs.NumIDs)
	}
}
