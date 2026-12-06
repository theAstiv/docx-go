package parts

import (
	"bytes"
	"encoding/xml"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/theAstiv/docx-go/internal/opc"
	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// The tests here exercise the cross-package copy machinery the way document
// append will (P3c.11e): appendBody is a minimal block append, for tests only.

func openFixture(t *testing.T, name string) *Package {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../testdata/fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Open(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("open %s: %v", name, err)
	}
	return p
}

// appendBody appends a copy of src's body blocks to dst's body: parts and
// relationships through a Copier, prefixes through the root merge, fresh
// drawing ids, no paraIds, bookmarks or comment anchors (as {{#each}}
// copies), and no paragraph-level section breaks (their header and footer
// references are dropped; sections are P3c.11d).
func appendBody(t *testing.T, dst, src *Package) *wml.CloneFixup {
	t.Helper()
	c := NewCopier(dst, src)
	m := dst.MergeRootNamespaces(src)
	var scan wml.IDScan
	wml.ScanBlocks(dst.DocPart.Body().Children, &scan)
	relMap := c.RelMap(src.DocPath(), dst.DocPath())
	fx := &wml.CloneFixup{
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
	body := dst.DocPart.Body()
	for _, b := range append([]wml.BlockElement(nil), src.DocPart.Body().Children...) {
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
	return fx
}

func saveReopen(t *testing.T, p *Package, name string) ([]byte, *Package) {
	t.Helper()
	var buf bytes.Buffer
	if err := p.Save(&buf); err != nil {
		t.Fatal(err)
	}
	// DOCX_COPY_DIR collects the outputs for the schema validator; name ""
	// marks a package holding synthetic placeholder parts, left out.
	if dir := os.Getenv("DOCX_COPY_DIR"); dir != "" && name != "" {
		if err := os.WriteFile(filepath.Join(dir, name), buf.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	re, err := Open(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	return buf.Bytes(), re
}

// checkPackage checks that every internal relationship of every part names a
// stored part, that every part has a content type, and that every
// relationship reference in the main document names a relationship of it.
func checkPackage(t *testing.T, p *Package) {
	t.Helper()
	for _, src := range p.pkg.RelsParts() {
		for _, r := range p.pkg.Rels(src).All() {
			if strings.EqualFold(r.TargetMode, targetModeExternal) {
				continue
			}
			if _, ok := p.findTarget(src, r); !ok {
				t.Errorf("relationship %s %s of %q names no part (%q)", r.ID, path.Base(r.Type), src, r.Target)
			}
		}
	}
	for _, name := range p.pkg.PartPaths() {
		if p.pkg.ContentTypes.ContentTypeFor("/"+name) == "" {
			t.Errorf("part %q has no content type", name)
		}
	}
	rels := p.pkg.Rels(p.DocPath())
	for _, id := range relRefs(t, p.pkg.Part(p.DocPath())) {
		if _, ok := rels.ByID(id); !ok {
			t.Errorf("document refers to relationship %q, which it does not have", id)
		}
	}
}

// relRefs returns every relationship id an XML part refers to.
func relRefs(t *testing.T, data []byte) []string {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(data))
	var ids []string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		if se, ok := tok.(xml.StartElement); ok {
			for _, a := range se.Attr {
				if a.Name.Space == ns.R || (a.Name.Space == ns.O && a.Name.Local == "relid") {
					ids = append(ids, a.Value)
				}
			}
		}
	}
	return ids
}

// blocksXML marshals blocks.
func blocksXML(t *testing.T, blocks []wml.BlockElement) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := xml.NewEncoder(&buf)
	for _, b := range blocks {
		if err := b.MarshalXML(enc, xml.StartElement{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := enc.Flush(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func countParts(p *Package, dir string) int {
	n := 0
	for _, name := range p.pkg.PartPaths() {
		if strings.HasPrefix(strings.ToLower(name), dir) {
			n++
		}
	}
	return n
}

// Content with pictures (DrawingML, VML, EMF/WMF), hyperlinks, charts with
// embedded workbooks and their own relationships, and an OLE object is
// appended to a Word document; the result keeps every reference resolvable.
func TestCopier_AppendFixtures(t *testing.T) {
	for _, name := range []string{
		"poi/drawing.docx",         // OLE object, VML, WMF, external hyperlinks, MC bound to "ve"
		"poi/61745.docx",           // charts → embedded workbooks, chart styles and colours
		"poi/VariousPictures.docx", // EMF and WMF pictures
		"python-docx/having-images.docx",
		"word/template_images.docx", // Word 2019 root: w14 … w16du in mc:Ignorable
	} {
		for _, target := range []string{"word/plain_paragraph.docx", ""} {
			t.Run(name+"→"+target, func(t *testing.T) {
				appendFixture(t, name, target)
			})
		}
	}
}

// appendFixture appends fixture name to fixture target, or to a new package
// when target is "", and checks the result.
func appendFixture(t *testing.T, name, target string) {
	t.Helper()
	src := openFixture(t, name)
	dst, out := New(), "copy-new-"+path.Base(name)
	if target != "" {
		dst, out = openFixture(t, target), "copy-"+path.Base(name)
	}
	before := len(dst.DocPart.Body().Children)
	refsBefore := 0
	if raw := dst.pkg.Part(dst.DocPath()); raw != nil {
		refsBefore = len(relRefs(t, raw))
	}
	fx := appendBody(t, dst, src)
	if got, want := len(dst.DocPart.Body().Children), before+len(src.DocPart.Body().Children); got != want {
		t.Errorf("body has %d blocks, want %d", got, want)
	}
	if fx.DroppedRels != 0 {
		t.Errorf("DroppedRels = %d, want 0", fx.DroppedRels)
	}
	_, re := saveReopen(t, dst, out)
	checkPackage(t, re)

	// Every relationship the source content refers to was carried over.
	want := len(relRefs(t, blocksXML(t, src.DocPart.Body().Children))) + refsBefore
	if got := len(relRefs(t, re.pkg.Part(re.DocPath()))); got != want {
		t.Errorf("target refers to %d relationships, want %d", got, want)
	}
}

func TestCopier_ChartsAndEmbeddings(t *testing.T) {
	src := openFixture(t, "poi/61745.docx")
	dst := New()
	appendBody(t, dst, src)
	_, re := saveReopen(t, dst, "copy-charts-new.docx")
	checkPackage(t, re)
	for dir, want := range map[string]int{"word/charts/": 6, "word/embeddings/": 2} {
		if got := countParts(re, dir); got != want {
			t.Errorf("%s holds %d parts, want %d", dir, got, want)
		}
	}
	// The chart keeps its own relationships under the same ids.
	chart := re.pkg.Rels("word/charts/chart1.xml")
	if r, ok := chart.ByID("rId3"); !ok || r.Target != "../embeddings/Microsoft_Excel_Worksheet1.xlsx" {
		t.Errorf("chart1 rId3 = %+v, %v", r, ok)
	}
	ct := re.pkg.ContentTypes.ContentTypeFor("/word/charts/chart1.xml")
	if ct != "application/vnd.openxmlformats-officedocument.drawingml.chart+xml" {
		t.Errorf("chart content type %q", ct)
	}
	if got := re.pkg.ContentTypes.ContentTypeFor("/word/embeddings/Microsoft_Excel_Worksheet1.xlsx"); got == "" {
		t.Error("embedded workbook has no content type")
	}
}

// Appending a document to itself copies charts beside the originals under
// new names and reuses its images.
func TestCopier_SelfAppend(t *testing.T) {
	p := openFixture(t, "poi/61745.docx")
	media := countParts(p, "word/media/")
	appendBody(t, p, p)
	_, re := saveReopen(t, p, "copy-self-61745.docx")
	checkPackage(t, re)
	if got := countParts(re, "word/charts/"); got != 12 {
		t.Errorf("word/charts/ holds %d parts, want 12", got)
	}
	if got := countParts(re, "word/embeddings/"); got != 4 {
		t.Errorf("word/embeddings/ holds %d parts, want 4", got)
	}
	if got := countParts(re, "word/media/"); got != media {
		t.Errorf("word/media/ holds %d parts, want %d (reused)", got, media)
	}
}

// Images are stored once: appending the same content twice adds no media
// part and no image relationship the second time.
func TestCopier_ImageDedup(t *testing.T) {
	src := openFixture(t, "python-docx/having-images.docx")
	dst := New()
	appendBody(t, dst, src)
	media := countParts(dst, "word/media/")
	imgRels := len(dst.pkg.Rels(dst.DocPath()).ByType(opc.RelTypeImage))
	if media == 0 || imgRels == 0 {
		t.Fatalf("first append copied %d media parts, %d image relationships", media, imgRels)
	}
	appendBody(t, dst, src)
	if got := countParts(dst, "word/media/"); got != media {
		t.Errorf("second append: %d media parts, want %d", got, media)
	}
	if got := len(dst.pkg.Rels(dst.DocPath()).ByType(opc.RelTypeImage)); got != imgRels {
		t.Errorf("second append: %d image relationships, want %d", got, imgRels)
	}
	// An image the target already holds (added with AddImage) is reused.
	other := New()
	img := src.pkg.Part("word/media/image1.png")
	if img == nil {
		t.Fatal("fixture has no word/media/image1.png")
	}
	if _, _, err := other.AddImage(other.DocPath(), img, "png"); err != nil {
		t.Fatal(err)
	}
	n := countParts(other, "word/media/")
	appendBody(t, other, src)
	if got := countParts(other, "word/media/"); got != n+media-1 {
		t.Errorf("target holding one of the images: %d media parts, want %d", got, n+media-1)
	}
	_, re := saveReopen(t, other, "copy-dedup.docx")
	checkPackage(t, re)
}

func TestCopier_ExternalAndMissing(t *testing.T) {
	src := New()
	srcRels := src.pkg.Rels(src.DocPath())
	srcRels.AddWithID("rId10", opc.RelTypeHyperlink, "https://example.com/a", "External")
	srcRels.AddWithID("rId11", opc.RelTypeImage, "media/missing.png", "")
	srcRels.AddWithID("rId12", opc.RelTypeImage, "../../escape.png", "")
	srcRels.AddWithID("rId13", opc.RelTypeHeader, "header1.xml", "")
	dst := New()
	link := dst.AddExternalHyperlink(dst.DocPath(), "https://example.com/a")
	c := NewCopier(dst, src)

	id, ok, err := c.CopyRel(src.DocPath(), dst.DocPath(), "rId10")
	if err != nil || !ok || id != link {
		t.Errorf("external link: %q, %v, %v; want the existing %q", id, ok, err, link)
	}
	for _, missing := range []string{"rId11", "rId12", "rId99"} {
		if id, ok, err := c.CopyRel(src.DocPath(), dst.DocPath(), missing); ok || err != nil {
			t.Errorf("%s: %q, %v, %v; want not ok, no error", missing, id, ok, err)
		}
	}
	if _, _, err := c.CopyRel(src.DocPath(), dst.DocPath(), "rId13"); !errors.Is(err, ErrUncopiedRelationship) {
		t.Errorf("header relationship: err = %v, want ErrUncopiedRelationship", err)
	}
	c.MapRel(src.DocPath(), dst.DocPath(), "rId13", "rId7")
	if id, ok, err := c.CopyRel(src.DocPath(), dst.DocPath(), "rId13"); id != "rId7" || !ok || err != nil {
		t.Errorf("mapped header relationship: %q, %v, %v", id, ok, err)
	}
	// Nothing was written for the relationships that were not copied.
	for _, r := range dst.pkg.Rels(dst.DocPath()).All() {
		if r.Type == opc.RelTypeImage || r.Type == opc.RelTypeHeader {
			t.Errorf("unexpected relationship %+v", r)
		}
	}
}

// A copied part takes a free name and the content type of its source: a
// default when the target has none for the extension, else an override.
func TestCopier_NamesAndContentTypes(t *testing.T) {
	const chartCT = "application/vnd.openxmlformats-officedocument.drawingml.chart+xml"
	src := New()
	src.pkg.SetPart("word/charts/chart1.xml", []byte("<c/>"))
	src.pkg.ContentTypes.SetOverride("/word/charts/chart1.xml", chartCT)
	src.pkg.SetPart("word/media/pic.tiff", []byte("tiff bytes"))
	src.pkg.ContentTypes.SetDefault("tiff", "image/tiff")
	src.pkg.SetPart("word/media/pic.bmp", []byte("bmp bytes"))
	src.pkg.ContentTypes.SetDefault("bmp", "image/bmp")
	rels := src.pkg.Rels(src.DocPath())
	rels.AddWithID("rId1", "http://schemas.openxmlformats.org/officeDocument/2006/relationships/chart", "charts/chart1.xml", "")
	rels.AddWithID("rId2", opc.RelTypeImage, "media/pic.tiff", "")
	rels.AddWithID("rId3", opc.RelTypeImage, "media/pic.bmp", "")

	dst := New()
	dst.pkg.SetPart("word/charts/Chart1.xml", []byte("<other/>")) // taken, ignoring case
	dst.pkg.ContentTypes.SetOverride("/word/charts/Chart1.xml", chartCT)
	dst.pkg.ContentTypes.SetDefault("bmp", "image/x-ms-bmp") // a different default
	c := NewCopier(dst, src)
	for _, id := range []string{"rId1", "rId2", "rId3"} {
		if _, ok, err := c.CopyRel(src.DocPath(), dst.DocPath(), id); !ok || err != nil {
			t.Fatalf("%s: %v, %v", id, ok, err)
		}
	}
	if string(dst.pkg.Part("word/charts/chart2.xml")) != "<c/>" {
		t.Errorf("chart not copied to chart2.xml: %v", dst.pkg.PartPaths())
	}
	if string(dst.pkg.Part("word/charts/Chart1.xml")) != "<other/>" {
		t.Error("existing chart overwritten")
	}
	cts := dst.pkg.ContentTypes
	if got := cts.ContentTypeFor("/word/charts/chart2.xml"); got != chartCT {
		t.Errorf("chart content type %q", got)
	}
	if !hasOverride(cts, "/word/charts/chart2.xml") {
		t.Error("chart typed by a default; the source used an override")
	}
	if got := defaultFor(cts, "tiff"); got != "image/tiff" {
		t.Errorf("tiff default %q, want image/tiff", got)
	}
	var bmp string
	for _, name := range dst.pkg.PartPaths() {
		if strings.HasSuffix(name, ".bmp") {
			bmp = name
		}
	}
	if got := cts.ContentTypeFor("/" + bmp); got != "image/bmp" || !hasOverride(cts, "/"+bmp) {
		t.Errorf("bmp %q: content type %q, override %v; want image/bmp by override", bmp, got, hasOverride(cts, "/"+bmp))
	}
	if got := defaultFor(cts, "bmp"); got != "image/x-ms-bmp" {
		t.Errorf("target's bmp default changed to %q", got)
	}
	_, re := saveReopen(t, dst, "")
	checkPackage(t, re)
}

// A target part named like the folder a copy goes to (an opaque entry
// "word/charts", "word/media") blocks every name in it: copying fails with
// ErrMalformedPart instead of searching forever or writing nested names.
func TestCopier_FolderNamedPart(t *testing.T) {
	const chartCT = "application/vnd.openxmlformats-officedocument.drawingml.chart+xml"
	for _, tc := range []struct{ name, blocker, relType, target, part, ct string }{
		{"chart", "word/charts", "http://schemas.openxmlformats.org/officeDocument/2006/relationships/chart",
			"charts/chart1.xml", "word/charts/chart1.xml", chartCT},
		{"image", "word/media", opc.RelTypeImage, "media/pic.png", "word/media/pic.png", "image/png"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := New()
			src.pkg.SetPart(tc.part, []byte("<c/>"))
			src.pkg.ContentTypes.SetOverride("/"+tc.part, tc.ct)
			src.pkg.Rels(src.DocPath()).AddWithID("rId1", tc.relType, tc.target, "")
			dst := New()
			dst.pkg.SetPart(tc.blocker, []byte("x"))
			done := make(chan error, 1)
			go func() {
				_, _, err := NewCopier(dst, src).CopyRel(src.DocPath(), dst.DocPath(), "rId1")
				done <- err
			}()
			select {
			case err := <-done:
				if !errors.Is(err, ErrMalformedPart) {
					t.Errorf("CopyRel: %v, want ErrMalformedPart", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("CopyRel did not return")
			}
			for _, p := range dst.pkg.PartPaths() {
				if strings.HasPrefix(strings.ToLower(p), tc.blocker+"/") {
					t.Errorf("part %q nests under the part %q", p, tc.blocker)
				}
			}
		})
	}
	// AddImage refuses the same way.
	dst := New()
	dst.pkg.SetPart("word/media", []byte("x"))
	if _, _, err := dst.AddImage(dst.DocPath(), []byte("png"), "png"); !errors.Is(err, ErrMalformedPart) {
		t.Errorf("AddImage: %v, want ErrMalformedPart", err)
	}
}

// Everything the copier writes is undone by Restore, so a failed merge can
// leave the target as it was.
func TestCopier_SnapshotRestore(t *testing.T) {
	src := openFixture(t, "poi/61745.docx")
	dst := openFixture(t, "python-docx/having-images.docx")
	var before bytes.Buffer
	if err := dst.Save(&before); err != nil {
		t.Fatal(err)
	}
	snap, err := dst.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	c := NewCopier(dst, src)
	for _, r := range src.pkg.Rels(src.DocPath()).All() {
		if typedRelTypes[r.Type] {
			continue
		}
		if _, _, err := c.CopyRel(src.DocPath(), dst.DocPath(), r.ID); err != nil {
			t.Fatal(err)
		}
	}
	if countParts(dst, "word/charts/") == 0 {
		t.Fatal("nothing copied")
	}
	dst.Restore(snap)
	var after bytes.Buffer
	if err := dst.Save(&after); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before.Bytes(), after.Bytes()) {
		t.Error("restored package saves differently")
	}
}

// A part reached twice, and parts that refer to each other, are copied once.
func TestCopier_SharedAndCyclicParts(t *testing.T) {
	const ct = "application/vnd.example+xml"
	const relType = "http://example.com/rel"
	src := New()
	for _, n := range []string{"word/x/a.xml", "word/x/b.xml"} {
		src.pkg.SetPart(n, []byte("<x/>"))
		src.pkg.ContentTypes.SetOverride("/"+n, ct)
	}
	src.pkg.Rels("word/x/a.xml").AddWithID("rId1", relType, "b.xml", "")
	src.pkg.Rels("word/x/b.xml").AddWithID("rId1", relType, "a.xml", "")
	src.pkg.Rels("word/x/b.xml").AddWithID("rId2", opc.RelTypeHyperlink, "https://example.com", "External")
	rels := src.pkg.Rels(src.DocPath())
	rels.AddWithID("rId1", relType, "x/a.xml", "")
	rels.AddWithID("rId2", relType, "x/b.xml", "")

	dst := New()
	c := NewCopier(dst, src)
	for _, id := range []string{"rId1", "rId2", "rId1"} {
		if _, ok, err := c.CopyRel(src.DocPath(), dst.DocPath(), id); !ok || err != nil {
			t.Fatalf("%s: %v, %v", id, ok, err)
		}
	}
	if got := countParts(dst, "word/x/"); got != 2 {
		t.Errorf("copied %d parts, want 2", got)
	}
	if got := len(dst.pkg.Rels(dst.DocPath()).ByType(relType)); got != 2 {
		t.Errorf("document has %d relationships to the copies, want 2", got)
	}
	if r, ok := dst.pkg.Rels("word/x/b.xml").ByID("rId2"); !ok || r.TargetMode != "External" {
		t.Errorf("b.xml's external link: %+v, %v", r, ok)
	}
	_, re := saveReopen(t, dst, "")
	checkPackage(t, re)
}

// docXML builds a main document part with the given root declarations and
// body content.
func docXML(decls, body string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
		`<w:document xmlns:w="` + ns.W + `" xmlns:mc="` + ns.MC + `" ` + decls + `><w:body>` + body +
		`<w:sectPr><w:pgSz w:w="12240" w:h="15840"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720" w:gutter="0"/></w:sectPr>` +
		`</w:body></w:document>`)
}

// rootDecls returns the prefix → URI declarations and mc:Ignorable of a
// saved main document's root.
func rootDecls(t *testing.T, data []byte) (map[string]string, string) {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		decls := map[string]string{}
		ign := ""
		for _, a := range se.Attr {
			if a.Name.Space == "xmlns" {
				decls[a.Name.Local] = a.Value
			}
			if a.Name.Space == ns.MC && a.Name.Local == "Ignorable" {
				ign = a.Value
			}
		}
		return decls, ign
	}
}

// Appended content keeps the meaning of the prefixes it names: a prefix the
// target binds to another namespace is renamed in the content, one the
// target lacks is declared, and mc:Ignorable gains the source's prefixes.
func TestCopier_RootNamespaces(t *testing.T) {
	const choice = `<w:p><w:r><mc:AlternateContent><mc:Choice Requires="x"><w:t>new</w:t></mc:Choice>` +
		`<mc:Fallback><w:t>old</w:t></mc:Fallback></mc:AlternateContent></w:r></w:p>`
	dst := New()
	if err := dst.DocPart.Parse(docXML(`xmlns:x="urn:target" mc:Ignorable="x"`,
		`<w:p><w:r><mc:AlternateContent><mc:Choice Requires="x"><w:t>mine</w:t></mc:Choice><mc:Fallback/></mc:AlternateContent></w:r></w:p>`)); err != nil {
		t.Fatal(err)
	}
	src := New()
	if err := src.DocPart.Parse(docXML(`xmlns:x="urn:source" xmlns:w14="`+ns.W14+`" mc:Ignorable="x w14"`,
		strings.Replace(choice, "<w:p>", `<w:p xmlns:w14="`+ns.W14+`" w14:paraId="12345678">`, 1))); err != nil {
		t.Fatal(err)
	}
	fx := appendBody(t, dst, src)
	if fx.Prefixes["x"] != "x_2" {
		t.Fatalf("Prefixes = %v, want x → x_2", fx.Prefixes)
	}
	data, re := saveReopen(t, dst, "copy-prefixes.docx")
	doc := zipEntry(t, data, re.DocPath())
	decls, ign := rootDecls(t, doc)
	if decls["x"] != "urn:target" || decls["x_2"] != "urn:source" || decls["w14"] != ns.W14 {
		t.Errorf("root declarations %v", decls)
	}
	for _, p := range []string{"x", "x_2", "w14"} {
		if !strings.Contains(" "+ign+" ", " "+p+" ") {
			t.Errorf("mc:Ignorable %q lacks %s", ign, p)
		}
	}
	if !bytes.Contains(doc, []byte(`Requires="x"`)) || !bytes.Contains(doc, []byte(`Requires="x_2"`)) {
		t.Errorf("Requires attributes not as expected:\n%s", doc)
	}
}

// A document built from scratch, whose root declares nothing extra, takes
// a Word 2019 root's declarations and mc:Ignorable with appended content.
func TestCopier_RootNamespacesIntoNew(t *testing.T) {
	src := openFixture(t, "word/template_images.docx")
	_, srcIgn := rootDecls(t, src.pkg.Part(src.DocPath()))
	dst := New()
	appendBody(t, dst, src)
	data, re := saveReopen(t, dst, "copy-ns-template_images.docx")
	checkPackage(t, re)
	decls, ign := rootDecls(t, zipEntry(t, data, re.DocPath()))
	if ign != srcIgn {
		t.Errorf("mc:Ignorable = %q, want the source's %q", ign, srcIgn)
	}
	for _, p := range strings.Fields(ign) {
		if decls[p] == "" {
			t.Errorf("mc:Ignorable names %s, which the root does not declare", p)
		}
	}
}
