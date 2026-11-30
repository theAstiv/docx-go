package wml_test

import (
	"bytes"
	"encoding/xml"
	"slices"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// numDecode decodes src into el and returns it.
func numDecode[T interface {
	UnmarshalXML(*xml.Decoder, xml.StartElement) error
}](t *testing.T, el T, src string) T {
	t.Helper()
	decodeInto(t, el, src)
	return el
}

func numMarshal(t *testing.T, el interface {
	MarshalXML(*xml.Encoder, xml.StartElement) error
}) string {
	t.Helper()
	var buf bytes.Buffer
	enc := xml.NewEncoder(&buf)
	if err := el.MarshalXML(enc, xml.StartElement{}); err != nil {
		t.Fatal(err)
	}
	if err := enc.Flush(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// StyleRefs finds the list ids that numbering copies need, in typed and raw
// content alike.
func TestStyleRefs_NumIDsInBlocks(t *testing.T) {
	body := numDecode(t, new(wml.CT_Body), `<w:body `+wNS+`>`+
		`<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="3"/></w:numPr></w:pPr></w:p>`+
		// a tracked change keeps the old numbering in w:pPrChange
		`<w:p><w:pPr><w:numPr><w:numId w:val="0"/></w:numPr>`+
		`<w:pPrChange w:id="1" w:author="a"><w:pPr><w:numPr><w:numId w:val="5"/></w:numPr></w:pPr></w:pPrChange></w:pPr></w:p>`+
		// a content control (raw block) and a table cell
		`<w:sdt><w:sdtContent><w:p><w:pPr><w:numPr><w:numId w:val="9"/></w:numPr></w:pPr></w:p></w:sdtContent></w:sdt>`+
		`<w:tbl><w:tblPr/><w:tblGrid><w:gridCol w:w="100"/></w:tblGrid><w:tr><w:tc>`+
		`<w:p><w:pPr><w:numPr><w:numId w:val="3"/></w:numPr></w:pPr></w:p></w:tc></w:tr></w:tbl>`+
		`</w:body>`)
	var refs wml.StyleRefs
	if err := refs.ScanBlocks(body.Children); err != nil {
		t.Fatal(err)
	}
	// 0 ("no list") is left out; ids come once, in the order found.
	if !slices.Equal(refs.NumIDs, []int64{3, 5, 9}) {
		t.Errorf("StyleRefs.NumIDs = %v, want [3 5 9]", refs.NumIDs)
	}
}

func TestAbstractNum_CopyAccessors(t *testing.T) {
	a := numDecode(t, new(wml.CT_AbstractNum), `<w:abstractNum `+wNS+
		` xmlns:w16cid="http://schemas.microsoft.com/office/word/2016/wordml/cid" w:abstractNumId="2" w16cid:durableId="7">`+
		`<w:multiLevelType w:val="multilevel"/><w:styleLink w:val="L"/>`+
		`<w:lvl w:ilvl="0"><w:start w:val="1"/><w:pStyle w:val="H1"/><w:lvlPicBulletId w:val="4"/></w:lvl>`+
		`<w:lvl w:ilvl="1"><w:start w:val="1"/><w:lvlPicBulletId w:val="5"/></w:lvl>`+
		`</w:abstractNum>`)
	if a.NSID() != "" || a.StyleLink() != "L" || a.NumStyleLink() != "" {
		t.Errorf("NSID %q, StyleLink %q, NumStyleLink %q", a.NSID(), a.StyleLink(), a.NumStyleLink())
	}
	if got := a.LvlStyles(); !slices.Equal(got, []string{"H1"}) {
		t.Errorf("LvlStyles = %v", got)
	}
	if got := a.PicBulletIDs(); !slices.Equal(got, []int64{4, 5}) {
		t.Errorf("PicBulletIDs = %v", got)
	}
	a.SetNSID("0000ABCD")
	a.SetStyleLink("L_2")
	a.RemoveDurableID()
	a.RemapPicBullets(func(old int64) (int64, bool) { return old + 10, old == 4 })
	out := numMarshal(t, a)
	// w:nsid comes first in the sequence; the styleLink keeps its place.
	if i, j := strings.Index(out, "nsid"), strings.Index(out, "multiLevelType"); i < 0 || i > j {
		t.Errorf("w:nsid not first:\n%s", out)
	}
	// The encoder writes the w: attributes with a generated prefix.
	for _, want := range []string{`val="L_2"`, `val="14"`} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s:\n%s", want, out)
		}
	}
	for _, gone := range []string{"durableId", `val="5"`} {
		if strings.Contains(out, gone) {
			t.Errorf("%s not removed:\n%s", gone, out)
		}
	}
	a.SetNSID("0000FFFF")
	if a.NSID() != "0000FFFF" || strings.Count(numMarshal(t, a), "<nsid") != 1 {
		t.Errorf("SetNSID on a present nsid: %s", numMarshal(t, a))
	}
	a.SetStyleLink("")
	if a.StyleLink() != "" {
		t.Error("SetStyleLink(\"\") kept the element")
	}
}

func TestNum_CopyAccessors(t *testing.T) {
	n := numDecode(t, new(wml.CT_Num), `<w:num `+wNS+
		` xmlns:w16cid="http://schemas.microsoft.com/office/word/2016/wordml/cid" w:numId="3" w16cid:durableId="8">`+
		`<w:abstractNumId w:val="1"/><w:lvlOverride w:ilvl="0"><w:startOverride w:val="2"/>`+
		`<w:lvl w:ilvl="0"><w:pStyle w:val="P"/><w:lvlPicBulletId w:val="1"/></w:lvl></w:lvlOverride></w:num>`)
	if got := n.LvlStyles(); !slices.Equal(got, []string{"P"}) {
		t.Errorf("LvlStyles = %v", got)
	}
	if got := n.PicBulletIDs(); !slices.Equal(got, []int64{1}) {
		t.Errorf("PicBulletIDs = %v", got)
	}
	n.RemapPicBullets(func(int64) (int64, bool) { return 6, true })
	n.RemoveDurableID()
	out := numMarshal(t, n)
	if !strings.Contains(out, `val="6"`) || strings.Contains(out, `val="1"></lvlPicBulletId>`) ||
		strings.Contains(out, "durableId") || !strings.Contains(out, `val="2"></startOverride>`) {
		t.Errorf("num after remap:\n%s", out)
	}
}

func TestNumbering_PicBulletsAndLists(t *testing.T) {
	n := numDecode(t, new(wml.CT_Numbering), `<w:numbering `+wNS+`>`+
		`<w:numPicBullet w:numPicBulletId="0"><w:pict/></w:numPicBullet>`+
		`<w:abstractNum w:abstractNumId="0"/><w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num>`+
		`<w:numIdMacAtCleanup w:val="1"/></w:numbering>`)
	pics := n.PicBullets()
	if len(pics) != 1 {
		t.Fatalf("PicBullets = %d", len(pics))
	}
	if id, ok := wml.PicBulletID(pics[0]); !ok || id != 0 {
		t.Errorf("PicBulletID = %d, %v", id, ok)
	}
	snap := n.Lists()
	before := numMarshal(t, n)

	cp, err := wml.Clone(pics[0])
	if err != nil {
		t.Fatal(err)
	}
	wml.SetPicBulletID(cp, 1)
	n.AddPicBullet(cp)
	n.AbstractNums = append(n.AbstractNums, &wml.CT_AbstractNum{AbstractNumID: 1})
	out := numMarshal(t, n)
	// Schema order: numPicBullet*, abstractNum*, num*, numIdMacAtCleanup.
	var at []int
	for _, s := range []string{`numPicBulletId="0"`, `numPicBulletId="1"`, "<abstractNum", `abstractNumId="1"`, "<num ", "numIdMacAtCleanup"} {
		at = append(at, strings.Index(out, s))
	}
	if !slices.IsSorted(at) || at[0] < 0 {
		t.Errorf("children out of order (%v):\n%s", at, out)
	}
	n.SetLists(snap)
	if got := numMarshal(t, n); got != before {
		t.Errorf("SetLists did not restore:\n%s\nwant\n%s", got, before)
	}
}
