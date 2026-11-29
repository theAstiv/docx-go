package wml_test

import (
	"encoding/xml"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/roundtrip"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

var tblName = ns.Qn("w:tbl")
var trName = ns.Qn("w:tr")
var tcName = ns.Qn("w:tc")
var tblPrName = ns.Qn("w:tblPr")
var trPrName = ns.Qn("w:trPr")
var tcPrName = ns.Qn("w:tcPr")
var tblGridName = ns.Qn("w:tblGrid")
var gridColName = ns.Qn("w:gridCol")

// ── CT_TblPr ─────────────────────────────────────────────────────────────

func TestCT_TblPr_RoundTrip_Empty(t *testing.T) {
	roundtrip.Verify[*wml.CT_TblPr](t, &wml.CT_TblPr{}, tblPrName)
}

func TestCT_TblPr_RoundTrip_WithStyle(t *testing.T) {
	p := &wml.CT_TblPr{}
	p.SetStyleID("TableGrid")
	roundtrip.Verify[*wml.CT_TblPr](t, p, tblPrName)
}

func TestCT_TblPr_StyleID_Accessors(t *testing.T) {
	p := &wml.CT_TblPr{}
	if got := p.StyleID(); got != "" {
		t.Errorf("StyleID() on empty = %q, want empty", got)
	}
	p.SetStyleID("TableGrid")
	if got := p.StyleID(); got != "TableGrid" {
		t.Errorf("StyleID() = %q, want %q", got, "TableGrid")
	}
	p.SetStyleID("")
	if got := p.StyleID(); got != "" {
		t.Errorf("StyleID() after clear = %q, want empty", got)
	}
}

// ── RawTableCell ─────────────────────────────────────────────────────────

func TestRawTableCell_GridColumns(t *testing.T) {
	const w = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`
	span := func(n string) string { return `<w:tc><w:tcPr><w:gridSpan w:val="` + n + `"/></w:tcPr><w:p/></w:tc>` }
	tests := []struct {
		name, xml string
		want      int64
	}{
		{"bookmark", `<w:bookmarkStart ` + w + ` w:id="1" w:name="b"/>`, 0},
		{"sdt, one cell", `<w:sdt ` + w + `><w:sdtPr/><w:sdtContent><w:tc><w:p/></w:tc></w:sdtContent></w:sdt>`, 1},
		{"sdt, spanned and plain", `<w:sdt ` + w + `><w:sdtContent>` + span("2") + `<w:tc><w:p/></w:tc></w:sdtContent></w:sdt>`, 3},
		{"customXml in sdt", `<w:customXml ` + w + ` w:element="x"><w:sdt><w:sdtContent>` + span("3") + `</w:sdtContent></w:sdt></w:customXml>`, 3},
		{"zero span counts 1", `<w:sdt ` + w + `><w:sdtContent>` + span("0") + `</w:sdtContent></w:sdt>`, 1},
		{"hostile span clamped", `<w:sdt ` + w + `><w:sdtContent>` + span("9223372036854775807") + `</w:sdtContent></w:sdt>`, wml.MaxGridColumns},
		{"sum clamped", `<w:sdt ` + w + `><w:sdtContent>` + span("40") + span("40") + `</w:sdtContent></w:sdt>`, wml.MaxGridColumns},
		// The cells of a table nested in a cell are not the row's.
		{"nested table ignored", `<w:sdt ` + w + `><w:sdtContent><w:tc><w:tbl><w:tr>` + span("5") + `</w:tr></w:tbl><w:p/></w:tc></w:sdtContent></w:sdt>`, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var rc wml.RawTableCell
			if err := xml.Unmarshal([]byte(tt.xml), &rc); err != nil {
				t.Fatal(err)
			}
			if got := rc.GridColumns(); got != tt.want {
				t.Errorf("GridColumns() = %d, want %d", got, tt.want)
			}
		})
	}
	if got := (*wml.RawTableCell)(nil).GridColumns(); got != 0 {
		t.Errorf("nil GridColumns() = %d, want 0", got)
	}
}

func TestRawTableCell_Cells(t *testing.T) {
	const w = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`
	src := `<w:customXml ` + w + ` w:element="x"><w:sdt><w:sdtContent>` +
		`<w:tc><w:tcPr><w:gridSpan w:val="2"/></w:tcPr><w:p><w:r><w:t>a</w:t></w:r></w:p></w:tc>` +
		`<w:tc><w:tbl><w:tr><w:tc><w:p/></w:tc></w:tr></w:tbl><w:p><w:r><w:t>b</w:t></w:r></w:p></w:tc>` +
		`</w:sdtContent></w:sdt></w:customXml>`
	var rc wml.RawTableCell
	if err := xml.Unmarshal([]byte(src), &rc); err != nil {
		t.Fatal(err)
	}
	cs := rc.Cells()
	if len(cs) != 2 {
		t.Fatalf("Cells() returned %d cells, want 2 (a nested table's cell is not the row's)", len(cs))
	}
	if cs[0].TcPr == nil || cs[0].TcPr.GridSpan() == nil || *cs[0].TcPr.GridSpan() != 2 {
		t.Error("first cell lost its gridSpan")
	}
	if cs[0].Text() != "a" || !strings.HasSuffix(cs[1].Text(), "b") {
		t.Errorf("cell text %q, %q", cs[0].Text(), cs[1].Text())
	}

	var bm wml.RawTableCell
	if err := xml.Unmarshal([]byte(`<w:bookmarkStart `+w+` w:id="1" w:name="b"/>`), &bm); err != nil {
		t.Fatal(err)
	}
	if n := len(bm.Cells()); n != 0 {
		t.Errorf("bookmark Cells() = %d cells, want 0", n)
	}
	if (*wml.RawTableCell)(nil).Cells() != nil {
		t.Error("nil Cells() != nil")
	}
}

// ── CT_TrPr ──────────────────────────────────────────────────────────────

func TestCT_TrPr_RoundTrip_Empty(t *testing.T) {
	roundtrip.Verify[*wml.CT_TrPr](t, &wml.CT_TrPr{}, trPrName)
}

func TestCT_TrPr_RoundTrip_Header(t *testing.T) {
	p := &wml.CT_TrPr{}
	p.SetHeader(boolPtr(true))
	roundtrip.Verify[*wml.CT_TrPr](t, p, trPrName)
}

func TestCT_TrPr_IsHeader_Accessors(t *testing.T) {
	p := &wml.CT_TrPr{}
	if p.IsHeader() != nil {
		t.Error("IsHeader() on empty should be nil")
	}
	p.SetHeader(boolPtr(true))
	if got := p.IsHeader(); got == nil || !*got {
		t.Errorf("IsHeader() = %v, want true", got)
	}
	p.SetHeader(nil)
	if p.IsHeader() != nil {
		t.Error("IsHeader() after nil set should be nil")
	}
}

// ── CT_TcPr ──────────────────────────────────────────────────────────────

func TestCT_TcPr_RoundTrip_Empty(t *testing.T) {
	roundtrip.Verify[*wml.CT_TcPr](t, &wml.CT_TcPr{}, tcPrName)
}

func TestCT_TcPr_RoundTrip_GridSpan(t *testing.T) {
	p := &wml.CT_TcPr{}
	n := int64(3)
	p.SetGridSpan(&n)
	roundtrip.Verify[*wml.CT_TcPr](t, p, tcPrName)
}

func TestCT_TcPr_RoundTrip_VMerge(t *testing.T) {
	p := &wml.CT_TcPr{}
	p.SetVMerge(wml.VMergeRestart)
	roundtrip.Verify[*wml.CT_TcPr](t, p, tcPrName)
}

func TestCT_TcPr_RoundTrip_VMergeContinue(t *testing.T) {
	p := &wml.CT_TcPr{}
	p.SetVMerge("")
	roundtrip.Verify[*wml.CT_TcPr](t, p, tcPrName)
}

func TestCT_TcPr_GridSpan_Accessors(t *testing.T) {
	p := &wml.CT_TcPr{}
	if p.GridSpan() != nil {
		t.Error("GridSpan() on empty should be nil")
	}
	n := int64(2)
	p.SetGridSpan(&n)
	if got := p.GridSpan(); got == nil || *got != 2 {
		t.Errorf("GridSpan() = %v, want 2", got)
	}
	p.SetGridSpan(nil)
	if p.GridSpan() != nil {
		t.Error("GridSpan() after nil set should be nil")
	}
}

func TestCT_TcPr_VMerge_Accessors(t *testing.T) {
	p := &wml.CT_TcPr{}
	if _, ok := p.VMerge(); ok {
		t.Error("VMerge() on empty should not be present")
	}
	p.SetVMerge(wml.VMergeRestart)
	if val, ok := p.VMerge(); !ok || val != wml.VMergeRestart {
		t.Errorf("VMerge() = (%q, %v), want (restart, true)", val, ok)
	}
	p.SetVMerge("") // continuation
	if val, ok := p.VMerge(); !ok || val != "" {
		t.Errorf("VMerge() continuation = (%q, %v), want ('', true)", val, ok)
	}
	p.ClearVMerge()
	if _, ok := p.VMerge(); ok {
		t.Error("VMerge() after ClearVMerge should not be present")
	}
}

// ── CT_GridCol ────────────────────────────────────────────────────────────

func TestCT_GridCol_RoundTrip_Nil(t *testing.T) {
	roundtrip.Verify[*wml.CT_GridCol](t, &wml.CT_GridCol{}, gridColName)
}

func TestCT_GridCol_RoundTrip_Width(t *testing.T) {
	w := int64(1440)
	roundtrip.Verify[*wml.CT_GridCol](t, &wml.CT_GridCol{W: &w}, gridColName)
}

// ── CT_TblGrid ────────────────────────────────────────────────────────────

func TestCT_TblGrid_RoundTrip_Empty(t *testing.T) {
	roundtrip.Verify[*wml.CT_TblGrid](t, &wml.CT_TblGrid{}, tblGridName)
}

func TestCT_TblGrid_RoundTrip_TwoCols(t *testing.T) {
	w1, w2 := int64(1440), int64(2880)
	g := &wml.CT_TblGrid{
		Cols: []*wml.CT_GridCol{
			{W: &w1},
			{W: &w2},
		},
	}
	roundtrip.Verify[*wml.CT_TblGrid](t, g, tblGridName)
}

// ── CT_Tr ─────────────────────────────────────────────────────────────────

func TestCT_Tr_RoundTrip_Empty(t *testing.T) {
	roundtrip.Verify[*wml.CT_Tr](t, &wml.CT_Tr{}, trName)
}

func TestCT_Tr_RoundTrip_OneCell(t *testing.T) {
	cell := &wml.CT_Tc{
		Children: []wml.BlockElement{&wml.CT_P{}},
	}
	row := &wml.CT_Tr{
		Children: []wml.TableCellElement{cell},
	}
	roundtrip.Verify[*wml.CT_Tr](t, row, trName)
}

// ── CT_Tc ─────────────────────────────────────────────────────────────────

func TestCT_Tc_RoundTrip_Empty(t *testing.T) {
	roundtrip.Verify[*wml.CT_Tc](t, &wml.CT_Tc{}, tcName)
}

func TestCT_Tc_RoundTrip_WithParagraph(t *testing.T) {
	cell := &wml.CT_Tc{
		Children: []wml.BlockElement{&wml.CT_P{}},
	}
	roundtrip.Verify[*wml.CT_Tc](t, cell, tcName)
}

// ── CT_Tbl ────────────────────────────────────────────────────────────────

func TestCT_Tbl_RoundTrip_Empty(t *testing.T) {
	roundtrip.Verify[*wml.CT_Tbl](t, &wml.CT_Tbl{}, tblName)
}

func TestCT_Tbl_RoundTrip_OneByOne(t *testing.T) {
	cell := &wml.CT_Tc{
		Children: []wml.BlockElement{&wml.CT_P{}},
	}
	row := &wml.CT_Tr{
		Children: []wml.TableCellElement{cell},
	}
	tbl := &wml.CT_Tbl{
		Children: []wml.TableRowElement{row},
	}
	roundtrip.Verify[*wml.CT_Tbl](t, tbl, tblName)
}

func TestCT_Tbl_RoundTrip_WithGridAndStyle(t *testing.T) {
	w1, w2 := int64(1440), int64(1440)
	tblPr := &wml.CT_TblPr{}
	tblPr.SetStyleID("TableGrid")
	cell1 := &wml.CT_Tc{Children: []wml.BlockElement{&wml.CT_P{}}}
	cell2 := &wml.CT_Tc{Children: []wml.BlockElement{&wml.CT_P{}}}
	row := &wml.CT_Tr{Children: []wml.TableCellElement{cell1, cell2}}
	tbl := &wml.CT_Tbl{
		TblPr: tblPr,
		TblGrid: &wml.CT_TblGrid{
			Cols: []*wml.CT_GridCol{{W: &w1}, {W: &w2}},
		},
		Children: []wml.TableRowElement{row},
	}
	roundtrip.Verify[*wml.CT_Tbl](t, tbl, tblName)
}

func TestCT_Tbl_RoundTrip_MergedCells(t *testing.T) {
	tcPr1 := &wml.CT_TcPr{}
	tcPr1.SetVMerge(wml.VMergeRestart)
	tcPr2 := &wml.CT_TcPr{}
	tcPr2.SetVMerge("")
	span := int64(2)
	tcPr3 := &wml.CT_TcPr{}
	tcPr3.SetGridSpan(&span)
	row1 := &wml.CT_Tr{Children: []wml.TableCellElement{
		&wml.CT_Tc{TcPr: tcPr1, Children: []wml.BlockElement{&wml.CT_P{}}},
		&wml.CT_Tc{TcPr: tcPr3, Children: []wml.BlockElement{&wml.CT_P{}}},
	}}
	row2 := &wml.CT_Tr{Children: []wml.TableCellElement{
		&wml.CT_Tc{TcPr: tcPr2, Children: []wml.BlockElement{&wml.CT_P{}}},
		&wml.CT_Tc{Children: []wml.BlockElement{&wml.CT_P{}}},
	}}
	tbl := &wml.CT_Tbl{Children: []wml.TableRowElement{row1, row2}}
	roundtrip.Verify[*wml.CT_Tbl](t, tbl, tblName)
}

func TestCT_Tbl_RoundTrip_NestedTable(t *testing.T) {
	innerCell := &wml.CT_Tc{Children: []wml.BlockElement{&wml.CT_P{}}}
	innerRow := &wml.CT_Tr{Children: []wml.TableCellElement{innerCell}}
	innerTbl := &wml.CT_Tbl{Children: []wml.TableRowElement{innerRow}}
	outerCell := &wml.CT_Tc{Children: []wml.BlockElement{innerTbl, &wml.CT_P{}}}
	outerRow := &wml.CT_Tr{Children: []wml.TableCellElement{outerCell}}
	tbl := &wml.CT_Tbl{Children: []wml.TableRowElement{outerRow}}
	roundtrip.Verify[*wml.CT_Tbl](t, tbl, tblName)
}

func TestCT_Tr_TblPrExStaysBeforeTrPr(t *testing.T) {
	src := `<w:tr xmlns:w="` + ns.W + `"><w:tblPrEx><w:tblCellMar><w:top w:w="0" w:type="dxa"/></w:tblCellMar></w:tblPrEx>` +
		`<w:trPr><w:jc w:val="center"/></w:trPr><w:tc><w:p/></w:tc></w:tr>`
	roundtrip.VerifyBytes[*wml.CT_Tr](t, []byte(src), ns.Qn("w:tr"))

	var tr wml.CT_Tr
	if err := xml.Unmarshal([]byte(src), &tr); err != nil {
		t.Fatal(err)
	}
	out, err := xml.Marshal(&tr)
	if err != nil {
		t.Fatal(err)
	}
	if ex, pr := strings.Index(string(out), "tblPrEx"), strings.Index(string(out), "trPr"); ex < 0 || pr < 0 || ex > pr {
		t.Errorf("tblPrEx must precede trPr (xs:sequence): %s", out)
	}
}

// RemoveRevision drops tracked-change markup from row, cell and paragraph
// properties and keeps everything else; the result still round-trips.
func TestRemoveRevision_PropertyElements(t *testing.T) {
	const rev = ` w:id="9" w:author="A"`
	cases := []struct {
		name xml.Name
		src  string
		gone []string
		kept []string
		el   interface{ RemoveRevision() }
	}{
		{
			name: trPrName,
			src:  `<w:trPr xmlns:w="` + ns.W + `"><w:trHeight w:val="500"/><w:ins` + rev + `/><w:del` + rev + `/><w:trPrChange` + rev + `><w:trPr/></w:trPrChange></w:trPr>`,
			gone: []string{"ins", "del", "trPrChange"},
			kept: []string{"trHeight"},
			el:   new(wml.CT_TrPr),
		},
		{
			name: tcPrName,
			src: `<w:tcPr xmlns:w="` + ns.W + `"><w:shd w:fill="FF0000"/><w:cellIns` + rev + `/><w:cellDel` + rev + `/>` +
				`<w:cellMerge` + rev + ` w:vMerge="cont"/><w:tcPrChange` + rev + `><w:tcPr/></w:tcPrChange></w:tcPr>`,
			gone: []string{"cellIns", "cellDel", "cellMerge", "tcPrChange"},
			kept: []string{"shd"},
			el:   new(wml.CT_TcPr),
		},
		{
			name: ns.Qn("w:pPr"),
			src: `<w:pPr xmlns:w="` + ns.W + `"><w:jc w:val="center"/><w:rPr><w:b/><w:ins` + rev + `/><w:del` + rev + `/>` +
				`<w:moveFrom` + rev + `/><w:moveTo` + rev + `/><w:rPrChange` + rev + `><w:rPr/></w:rPrChange></w:rPr>` +
				`<w:pPrChange` + rev + `><w:pPr/></w:pPrChange></w:pPr>`,
			gone: []string{"ins", "del", "moveFrom", "moveTo", "rPrChange", "pPrChange"},
			kept: []string{"jc", "rPr", "b"},
			el:   new(wml.CT_PPr),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name.Local, func(t *testing.T) {
			el := tc.el
			if err := xml.Unmarshal([]byte(tc.src), el); err != nil {
				t.Fatal(err)
			}
			el.RemoveRevision()
			out, err := xml.Marshal(el)
			if err != nil {
				t.Fatal(err)
			}
			s := string(out)
			for _, g := range tc.gone {
				if strings.Contains(s, "<"+g+" ") || strings.Contains(s, "<"+g+">") || strings.Contains(s, ":"+g+" ") || strings.Contains(s, ":"+g+">") {
					t.Errorf("%s left in %s", g, s)
				}
			}
			for _, k := range tc.kept {
				if !strings.Contains(s, k) {
					t.Errorf("%s lost from %s", k, s)
				}
			}
		})
	}
	var p wml.CT_PPr
	if err := xml.Unmarshal([]byte(cases[2].src), &p); err != nil {
		t.Fatal(err)
	}
	p.RemoveRevision()
	roundtrip.Verify[*wml.CT_PPr](t, &p, ns.Qn("w:pPr"))
}
