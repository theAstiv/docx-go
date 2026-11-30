package parts

import (
	"bytes"
	"encoding/xml"
	"errors"
	"image"
	"image/color"
	"image/png"
	"path"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/opc"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

const numberingOpen = `<w:numbering xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" ` +
	`xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" ` +
	`xmlns:v="urn:schemas-microsoft-com:vml" xmlns:o="urn:schemas-microsoft-com:office:office" ` +
	`xmlns:w16cid="http://schemas.microsoft.com/office/word/2016/wordml/cid">`

const stylesOpen = `<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">`

// abstractXML is an abstract numbering definition with one decimal level.
func abstractXML(id, nsid, extra string) string {
	return `<w:abstractNum w:abstractNumId="` + id + `" w16cid:durableId="111"><w:nsid w:val="` + nsid + `"/>` +
		`<w:multiLevelType w:val="hybridMultilevel"/><w:tmpl w:val="0409000F"/>` + extra +
		`<w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:lvlText w:val="%1."/>` +
		`<w:lvlJc w:val="left"/><w:pPr><w:ind w:left="720" w:hanging="360"/></w:pPr></w:lvl></w:abstractNum>`
}

func numXML(id, abs, extra string) string {
	return `<w:num w:numId="` + id + `" w16cid:durableId="222"><w:abstractNumId w:val="` + abs + `"/>` + extra + `</w:num>`
}

// numberedPackage returns a new package whose numbering part holds body
// (the children of w:numbering), whose styles part holds styles (the
// children of w:styles), and whose body holds one paragraph per numId.
func numberedPackage(t *testing.T, body, styles string, numIDs ...int64) *Package {
	t.Helper()
	p := New()
	if body != "" {
		if err := p.EnsureNumberingPart().Parse([]byte(numberingOpen + body + `</w:numbering>`)); err != nil {
			t.Fatal(err)
		}
	}
	if styles != "" {
		if err := p.StyPart.Parse([]byte(stylesOpen + styles + `</w:styles>`)); err != nil {
			t.Fatal(err)
		}
	}
	b := p.DocPart.Body()
	for _, id := range numIDs {
		pp := new(wml.CT_PPr)
		pp.SetNumPr(id, 0)
		b.Children = append(b.Children, &wml.CT_P{PPr: pp})
	}
	return p
}

// appendNumbered appends a copy of src's body to dst's, planning and
// applying the numbering copy first, as document append does (P3c.11e;
// styles are not copied here).
func appendNumbered(t *testing.T, dst, src *Package) *NumberingPlan {
	t.Helper()
	c := NewCopier(dst, src)
	m := dst.MergeRootNamespaces(src)
	srcBlocks := append([]wml.BlockElement(nil), src.DocPart.Body().Children...)
	pl := c.PlanNumbering(numIDs(t, srcBlocks))
	if err := pl.Apply(NumberingCopyOptions{StyleMap: nil, NextDocPrID: nil}); err != nil {
		t.Fatal(err)
	}
	relMap := c.RelMap(src.DocPath(), dst.DocPath())
	fx := &wml.CloneFixup{
		StripParaIDs:       true,
		DropBookmarks:      true,
		DropCommentAnchors: true,
		RelMap: func(old string) (string, bool, error) {
			id, ok, err := relMap(old)
			if errors.Is(err, ErrUncopiedRelationship) {
				return "", false, nil
			}
			return id, ok, err
		},
		NumMap:   pl.NumMap(),
		Prefixes: m.Prefixes,
	}
	body := dst.DocPart.Body()
	for _, b := range srcBlocks {
		cp, err := wml.CloneWith(b, fx)
		if err != nil {
			t.Fatal(err)
		}
		if p, ok := cp.(*wml.CT_P); ok && p.PPr != nil {
			p.PPr.SectPr = nil
		}
		body.Children = append(body.Children, cp)
	}
	m.Apply()
	return pl
}

// numIDs returns the list ids (other than 0) blocks refer to, in typed and
// raw content, in the order found.
func numIDs(t *testing.T, blocks []wml.BlockElement) []int64 {
	t.Helper()
	var refs wml.StyleRefs
	if err := refs.ScanBlocks(blocks); err != nil {
		t.Fatal(err)
	}
	return refs.NumIDs
}

// checkNumbering checks that every numId in p's body names a num whose
// abstractNum exists, that ids and nsids are unique, and that every picture
// bullet a level names exists.
func checkNumbering(t *testing.T, p *Package) {
	t.Helper()
	ids := numIDs(t, p.DocPart.Body().Children)
	if p.NumPart == nil {
		if len(ids) > 0 {
			t.Errorf("content refers to numIds %v, but there is no numbering part", ids)
		}
		return
	}
	n := p.NumPart.CT()
	for _, id := range ids {
		num := n.NumByID(id)
		if num == nil {
			t.Errorf("numId %d names no num", id)
			continue
		}
		if n.AbstractNumByID(num.AbstractNumID) == nil {
			t.Errorf("num %d names abstractNum %d, which does not exist", id, num.AbstractNumID)
		}
	}
	unique := func(what string, vals []string) {
		t.Helper()
		seen := map[string]bool{}
		for _, v := range vals {
			if seen[v] {
				t.Errorf("%s %s is not unique", what, v)
			}
			seen[v] = true
		}
	}
	var nums, abs, nsids, pics []string
	for _, x := range n.Nums {
		nums = append(nums, itoa(x.NumID))
	}
	picIDs := map[int64]bool{}
	for _, r := range n.PicBullets() {
		id, _ := wml.PicBulletID(r)
		picIDs[id] = true
		pics = append(pics, itoa(id))
	}
	for _, a := range n.AbstractNums {
		abs = append(abs, itoa(a.AbstractNumID))
		if v := a.NSID(); v != "" {
			nsids = append(nsids, strings.ToUpper(v))
		}
		for _, id := range a.PicBulletIDs() {
			if !picIDs[id] {
				t.Errorf("abstractNum %d names picture bullet %d, which does not exist", a.AbstractNumID, id)
			}
		}
	}
	unique("numId", nums)
	unique("abstractNumId", abs)
	unique("nsid", nsids)
	unique("numPicBulletId", pics)
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func TestPlanNumbering_FreshIDs(t *testing.T) {
	// The target's abstractNum 0 has the nsid the source's has: both came
	// from one template.
	dst := numberedPackage(t,
		abstractXML("0", "1A2B3C4D", "")+abstractXML("1", "00000001", "")+numXML("1", "0", "")+numXML("2", "1", ""),
		"", 1, 2)
	src := numberedPackage(t,
		abstractXML("0", "1A2B3C4D", "")+abstractXML("5", "0BADF00D", "")+
			numXML("1", "0", "")+
			numXML("2", "0", `<w:lvlOverride w:ilvl="0"><w:startOverride w:val="4"/></w:lvlOverride>`)+
			numXML("3", "5", "")+
			numXML("7", "42", ""), // its abstractNum does not exist
		"", 0, 1, 2, 7, 99)
	ids := numIDs(t, src.DocPart.Body().Children)
	if !slices.Equal(ids, []int64{1, 2, 7, 99}) {
		t.Fatalf("numIDs = %v", ids)
	}
	pl := NewCopier(dst, src).PlanNumbering(ids)
	want := map[int64]int64{0: 0, 1: 3, 2: 4, 7: 0, 99: 0}
	for k, v := range want {
		if got, ok := pl.NumMap()[k]; !ok || got != v {
			t.Errorf("NumMap[%d] = %d, %v; want %d", k, got, ok, v)
		}
	}
	if _, ok := pl.NumMap()[3]; ok {
		t.Error("num 3, which nothing refers to, was planned")
	}
	// Planning changes nothing.
	if len(dst.NumPart.CT().Nums) != 2 || len(dst.NumPart.CT().AbstractNums) != 2 {
		t.Fatal("PlanNumbering changed the target")
	}
	if err := pl.Apply(NumberingCopyOptions{StyleMap: nil, NextDocPrID: nil}); err != nil {
		t.Fatal(err)
	}
	n := dst.NumPart.CT()
	if len(n.Nums) != 4 || len(n.AbstractNums) != 3 {
		t.Fatalf("target has %d nums, %d abstractNums; want 4, 3 (one abstractNum shared by two nums)", len(n.Nums), len(n.AbstractNums))
	}
	n3, n4 := n.NumByID(3), n.NumByID(4)
	if n3 == nil || n4 == nil || n3.AbstractNumID != 2 || n4.AbstractNumID != 2 {
		t.Fatalf("copied nums: %+v, %+v; want both on abstractNum 2", n3, n4)
	}
	if len(n4.LvlOverrides) != 1 || n4.LvlOverrides[0].StartOverride == nil || *n4.LvlOverrides[0].StartOverride != 4 {
		t.Errorf("num 4 lost its startOverride: %+v", n4.LvlOverrides)
	}
	a := n.AbstractNumByID(2)
	if v := a.NSID(); v == "" || strings.EqualFold(v, "1A2B3C4D") || strings.EqualFold(v, "00000001") || len(v) != 8 {
		t.Errorf("copied nsid = %q, want a new 8-digit one", v)
	}
	out := marshalNumbering(t, dst)
	if strings.Count(out, "durableId") != 4 {
		t.Errorf("the copies kept w16cid:durableId:\n%s", out)
	}
	checkNumbering(t, dst)

	// A second Apply of the same plan finds its ids taken.
	if err := pl.Apply(NumberingCopyOptions{StyleMap: nil, NextDocPrID: nil}); !errors.Is(err, ErrNumberingChanged) {
		t.Errorf("second Apply: err = %v, want ErrNumberingChanged", err)
	}
}

func marshalNumbering(t *testing.T, p *Package) string {
	t.Helper()
	data, err := p.NumPart.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// A list defined through a numbering style: content uses num 6, whose
// abstractNum 11 has only a w:numStyleLink to "MyList"; the style's numPr
// names num 5, whose abstractNum 10 holds the levels and w:styleLink
// "MyList". Both nums and both definitions are copied.
func TestPlanNumbering_NumStyleLink(t *testing.T) {
	const srcNumbering = `<w:abstractNum w:abstractNumId="10"><w:nsid w:val="0000000A"/>` +
		`<w:multiLevelType w:val="multilevel"/><w:styleLink w:val="MyList"/>` +
		`<w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="upperRoman"/><w:pStyle w:val="Heading1"/>` +
		`<w:lvlText w:val="%1."/><w:lvlJc w:val="left"/></w:lvl></w:abstractNum>` +
		`<w:abstractNum w:abstractNumId="11"><w:nsid w:val="0000000B"/>` +
		`<w:multiLevelType w:val="multilevel"/><w:numStyleLink w:val="MyList"/></w:abstractNum>` +
		`<w:num w:numId="5"><w:abstractNumId w:val="10"/></w:num>` +
		`<w:num w:numId="6"><w:abstractNumId w:val="11"/></w:num>`
	const srcStyles = `<w:style w:type="numbering" w:styleId="MyList"><w:name w:val="My List"/>` +
		`<w:pPr><w:numPr><w:numId w:val="5"/></w:numPr></w:pPr></w:style>` +
		`<w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/></w:style>`

	t.Run("renamed", func(t *testing.T) {
		src := numberedPackage(t, srcNumbering, srcStyles, 6)
		dst := New()
		c := NewCopier(dst, src)
		pl := c.PlanNumbering([]int64{6})
		if got := pl.StyleRefs(); !slices.Equal(got, []string{"Heading1", "MyList"}) {
			t.Errorf("StyleRefs = %v", got)
		}
		m := pl.NumMap()
		if m[6] == 0 || m[5] == 0 || m[5] == m[6] {
			t.Fatalf("NumMap = %v; want nums 5 and 6 copied", m)
		}
		if err := NewCopier(dst, src).ApplyNumbering(pl, nil); !errors.Is(err, ErrNumberingChanged) {
			t.Errorf("plan applied through another copier: err = %v", err)
		}
		if err := c.ApplyNumbering(pl, map[string]string{"MyList": "MyList_2", "Heading1": "Heading1_2"}); err != nil {
			t.Fatal(err)
		}
		n := dst.NumPart.CT()
		def := n.AbstractNumByID(n.NumByID(m[5]).AbstractNumID)
		use := n.AbstractNumByID(n.NumByID(m[6]).AbstractNumID)
		if def.StyleLink() != "MyList_2" || use.NumStyleLink() != "MyList_2" {
			t.Errorf("styleLink %q, numStyleLink %q; want MyList_2", def.StyleLink(), use.NumStyleLink())
		}
		if got := def.LvlStyles(); !slices.Equal(got, []string{"Heading1_2"}) {
			t.Errorf("level pStyle = %v, want [Heading1_2]", got)
		}
		checkNumbering(t, dst)
	})

	// The target already defines MyList (self-append, or a style copy that
	// keeps the target's style): the copy must not define it a second time.
	t.Run("kept", func(t *testing.T) {
		p := numberedPackage(t, srcNumbering, srcStyles, 6)
		pl := NewCopier(p, p).PlanNumbering([]int64{6})
		if err := pl.Apply(NumberingCopyOptions{StyleMap: nil, NextDocPrID: nil}); err != nil {
			t.Fatal(err)
		}
		n := p.NumPart.CT()
		links := 0
		for _, a := range n.AbstractNums {
			if a.StyleLink() == "MyList" {
				links++
			}
		}
		if links != 1 {
			t.Errorf("%d abstractNums define MyList, want 1", links)
		}
		use := n.AbstractNumByID(n.NumByID(pl.NumMap()[6]).AbstractNumID)
		if use.AbstractNumID == 11 || use.NumStyleLink() != "MyList" {
			t.Errorf("copied abstractNum %d numStyleLink %q", use.AbstractNumID, use.NumStyleLink())
		}
		checkNumbering(t, p)
	})
}

// bulletPNG is a 4×4 PNG image.
func bulletPNG(t *testing.T, c color.Color) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for x := range 4 {
		for y := range 4 {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// picBulletPackage returns a package with one picture-bullet list (numId 1)
// whose picture is img, referenced from the numbering part as rId1.
func picBulletPackage(t *testing.T, img []byte, numIDs ...int64) *Package {
	t.Helper()
	const body = `<w:numPicBullet w:numPicBulletId="0"><w:pict>` +
		`<v:shape id="_x0000_i1025" type="#_x0000_t75" style="width:9pt;height:9pt" o:bullet="t">` +
		`<v:imagedata r:id="rId1" o:title=""/></v:shape></w:pict></w:numPicBullet>` +
		`<w:abstractNum w:abstractNumId="0"><w:nsid w:val="5C2D4E11"/><w:multiLevelType w:val="hybridMultilevel"/>` +
		`<w:tmpl w:val="2E4A1C76"/><w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="bullet"/>` +
		`<w:lvlText w:val="` + "" + `"/><w:lvlPicBulletId w:val="0"/><w:lvlJc w:val="left"/>` +
		`<w:pPr><w:ind w:left="720" w:hanging="360"/></w:pPr>` +
		`<w:rPr><w:rFonts w:ascii="Symbol" w:hAnsi="Symbol" w:hint="default"/></w:rPr></w:lvl></w:abstractNum>` +
		`<w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num>`
	p := numberedPackage(t, body, "", numIDs...)
	p.pkg.SetPart("word/media/bullet.png", img)
	p.pkg.ContentTypes.SetDefault("png", "image/png")
	p.pkg.Rels(p.NumPath()).AddWithID("rId1", opc.RelTypeImage, "media/bullet.png", "")
	return p
}

func TestPlanNumbering_PictureBullets(t *testing.T) {
	src := picBulletPackage(t, bulletPNG(t, color.RGBA{R: 200, A: 255}), 1)
	for _, target := range []string{"bullets", "none", "self"} {
		t.Run(target, func(t *testing.T) {
			var dst *Package
			from := src
			switch target {
			case "bullets":
				dst = picBulletPackage(t, bulletPNG(t, color.RGBA{B: 200, A: 255}), 1)
			case "none":
				dst = New() // no numbering part
			case "self":
				dst = picBulletPackage(t, src.pkg.Part("word/media/bullet.png"), 1)
				from = dst
			}
			appendNumbered(t, dst, from)
			if out := marshalNumbering(t, dst); strings.Count(out, `id="_x0000_i1025"`) != 1 {
				t.Errorf("VML shape id _x0000_i1025 is not unique:\n%s", out)
			}
			if dst.NumPath() == "" {
				t.Fatal("the target has no numbering part")
			}
			n := dst.NumPart.CT()
			wantPics := map[string]int{"bullets": 2, "none": 1, "self": 2}[target]
			if got := len(n.PicBullets()); got != wantPics {
				t.Fatalf("%d picture bullets, want %d", got, wantPics)
			}
			copied := n.AbstractNums[len(n.AbstractNums)-1]
			ids := copied.PicBulletIDs()
			wantID := int64(wantPics - 1)
			if !slices.Equal(ids, []int64{wantID}) {
				t.Errorf("copied level names picture bullets %v, want [%d]", ids, wantID)
			}
			_, re := saveReopen(t, dst, "numbering-picbullet-"+target+".docx")
			checkPackage(t, re)
			checkNumbering(t, re)
			// The copied picture's relationship on the target numbering part
			// names the source's image.
			pic := re.NumPart.CT().PicBullets()[wantPics-1]
			rid := ""
			for _, id := range relRefs(t, marshalRaw(t, pic)) {
				rid = id
			}
			r, ok := re.pkg.Rels(re.NumPath()).ByID(rid)
			if !ok {
				t.Fatalf("picture bullet refers to %q, which the numbering part does not have", rid)
			}
			name, data, _ := re.locate(re.NumPath(), r)
			if !bytes.Equal(data, src.pkg.Part("word/media/bullet.png")) {
				t.Errorf("picture bullet image %q is not the source's", name)
			}
		})
	}
}

func marshalRaw(t *testing.T, el wml.Cloneable) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := xml.NewEncoder(&buf)
	if err := el.MarshalXML(enc, xml.StartElement{}); err != nil {
		t.Fatal(err)
	}
	if err := enc.Flush(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// A document appended to itself gets copies of its lists with new ids and
// nsids, so the appended lists restart instead of continuing the originals.
func TestPlanNumbering_SelfAppend(t *testing.T) {
	for _, name := range []string{"poi/NumberingWOverrides.docx", "poi/ComplexNumberedLists.docx", "poi/Numbering.docx"} {
		t.Run(path.Base(name), func(t *testing.T) {
			p := openFixture(t, name)
			before := numIDs(t, p.DocPart.Body().Children)
			nBefore := len(p.NumPart.CT().Nums)
			pl := appendNumbered(t, p, p)
			for _, id := range before {
				if id != 0 && pl.NumMap()[id] == id {
					t.Errorf("numId %d kept its id in the copy", id)
				}
			}
			if len(p.NumPart.CT().Nums) <= nBefore {
				t.Error("no num was copied")
			}
			_, re := saveReopen(t, p, "numbering-self-"+path.Base(name))
			checkPackage(t, re)
			checkNumbering(t, re)
		})
	}
}

// Lists from one Word document appended to another.
func TestPlanNumbering_AppendFixtures(t *testing.T) {
	for _, pair := range [][2]string{
		{"poi/ComplexNumberedLists.docx", "poi/NumberingWOverrides.docx"},
		{"poi/NumberingWOverrides.docx", "python-docx/test.docx"},
		{"poi/Numbering.docx", "word/plain_paragraph.docx"},
	} {
		t.Run(path.Base(pair[0])+"→"+path.Base(pair[1]), func(t *testing.T) {
			src, dst := openFixture(t, pair[0]), openFixture(t, pair[1])
			appendNumbered(t, dst, src)
			_, re := saveReopen(t, dst, "numbering-"+strings.TrimSuffix(path.Base(pair[0]), ".docx")+"-into-"+path.Base(pair[1]))
			checkPackage(t, re)
			checkNumbering(t, re)
		})
	}
}

func TestPlanNumbering_NoSourceNumbering(t *testing.T) {
	src := numberedPackage(t, "", "", 3)
	dst := New()
	pl := NewCopier(dst, src).PlanNumbering([]int64{0, 3})
	if !pl.Empty() || pl.NumMap()[3] != 0 {
		t.Errorf("plan: empty %v, NumMap %v", pl.Empty(), pl.NumMap())
	}
	if err := pl.Apply(NumberingCopyOptions{StyleMap: nil, NextDocPrID: nil}); err != nil {
		t.Fatal(err)
	}
	if dst.NumPart != nil {
		t.Error("an empty plan created a numbering part")
	}
}

func TestSnapshotRestore_Numbering(t *testing.T) {
	src := picBulletPackage(t, bulletPNG(t, color.RGBA{G: 200, A: 255}), 1)

	t.Run("created", func(t *testing.T) {
		dst := New()
		snap, err := dst.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		appendNumbered(t, dst, src)
		dst.Restore(snap)
		if dst.NumPart != nil || dst.NumPath() != "" {
			t.Fatalf("numbering part %v at %q survived the restore", dst.NumPart, dst.NumPath())
		}
		if rels := dst.pkg.Rels(dst.DocPath()).ByType(opc.RelTypeNumbering); len(rels) != 0 {
			t.Errorf("numbering relationship survived: %+v", rels)
		}
		// The numbering part can be created again.
		dst.DocPart.Body().Children = nil
		appendNumbered(t, dst, src)
		_, re := saveReopen(t, dst, "")
		checkPackage(t, re)
		checkNumbering(t, re)
	})

	t.Run("existing", func(t *testing.T) {
		dst := picBulletPackage(t, bulletPNG(t, color.RGBA{B: 200, A: 255}), 1)
		before := marshalNumbering(t, dst)
		snap, err := dst.Snapshot()
		if err != nil {
			t.Fatal(err)
		}
		appendNumbered(t, dst, numberedPackage(t, abstractXML("0", "12345678", "")+numXML("1", "0", ""), "", 1))
		appendNumbered(t, dst, src)
		dst.Restore(snap)
		if got := marshalNumbering(t, dst); got != before {
			t.Errorf("numbering after restore:\n%s\nwant\n%s", got, before)
		}
	})
}
