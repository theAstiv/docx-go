package wml_test

import (
	"slices"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// ScanAnnotations reaches the tracked changes inside property elements
// (paragraph mark, pPrChange, rPrChange, trPr, tcPr), which ScanBlocks does
// not walk, as well as bookmarks, comment anchors and move names.
func TestScanAnnotations_PropertyElements(t *testing.T) {
	blocks := bodyChildren(t,
		`<w:p><w:pPr><w:rPr><w:ins w:id="3" w:author="a"/></w:rPr><w:pPrChange w:id="9" w:author="a"><w:pPr/></w:pPrChange></w:pPr>`+
			`<w:r><w:rPr><w:rPrChange w:id="12" w:author="a"><w:rPr/></w:rPrChange></w:rPr><w:t>x</w:t></w:r>`+
			`<w:bookmarkStart w:id="20" w:name="b"/><w:bookmarkEnd w:id="20"/>`+
			`<w:commentRangeStart w:id="21"/><w:commentRangeEnd w:id="21"/>`+
			`<w:moveToRangeStart w:id="22" w:name="move7"/><w:moveToRangeEnd w:id="22"/></w:p>`+
			`<w:tbl><w:tblPr/><w:tblGrid><w:gridCol w:w="100"/></w:tblGrid>`+
			`<w:tr><w:trPr><w:del w:id="30" w:author="a"/></w:trPr>`+
			`<w:tc><w:tcPr><w:cellDel w:id="31" w:author="a"/></w:tcPr><w:p/></w:tc></w:tr></w:tbl>`)
	scan := new(wml.IDScan)
	if err := wml.ScanAnnotations(blocks, scan); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{3, 9, 12, 20, 21, 22, 30, 31} {
		if !slices.Contains(scan.Annotations, id) {
			t.Errorf("annotation id %d not found in %v", id, scan.Annotations)
		}
	}
	if !slices.Equal(scan.MoveNames, []string{"move7"}) {
		t.Errorf("move names %v, want [move7]", scan.MoveNames)
	}
	rev := wml.NewRevisionIDs(scan)
	if id := rev.ID(); id != 32 {
		t.Errorf("first fresh id %d, want 32", id)
	}
	if a, b := rev.MoveName("move7"), rev.MoveName("move7"); a == "move7" || a == b {
		t.Errorf("move names %q, %q: want two fresh names", a, b)
	}
}
