package docx_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/docx"
)

// badgeSVG reads the SVG test asset (testdata/images/badge.svg).
func badgeSVG(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "testdata", "images", "badge.svg"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// badgePNG draws the PNG fallback of badge.svg: the same shapes at its
// 120 x 60 pixel size.
func badgePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 120, 60))
	navy := color.RGBA{R: 0x1F, G: 0x4E, B: 0x79, A: 255}
	gold := color.RGBA{R: 0xF2, G: 0xC1, B: 0x4E, A: 255}
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	for y := range 60 {
		for x := range 120 {
			c := navy
			dx, dy := float64(x)+0.5-30, float64(y)+0.5-30
			switch {
			case dx*dx+dy*dy <= 400:
				c = gold
			case x >= 60 && x < 110 && y >= 20 && y < 40:
				c = white
			}
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// defaultNSDecl matches the default-namespace declarations encoding/xml
// writes on every DrawingML element.
var defaultNSDecl = regexp.MustCompile(` xmlns="[^"]*"`)

// savedDocXML returns the saved word/document.xml without default-namespace
// declarations, so tests can match element content.
func savedDocXML(t *testing.T, d *docx.Document) string {
	t.Helper()
	return defaultNSDecl.ReplaceAllString(string(zipEntries(t, d)["word/document.xml"]), "")
}

func TestFloatingImage_DefaultsAsWord(t *testing.T) {
	d := docx.New()
	run := d.Body().AddParagraph().AddRun("text")
	img, err := run.AddFloatingImage(bytes.NewReader(pngBytes(t, 40, 20, 1)), docx.FloatOptions{
		ImageOptions: docx.ImageOptions{AltText: "chart"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !img.Floating() {
		t.Error("Floating() = false")
	}
	if w, h := img.Size(); w != 40*emuPx || h != 20*emuPx {
		t.Errorf("Size = %d x %d", w, h)
	}
	x := savedDocXML(t, d)
	for _, want := range []string{
		`distT="0" distB="0" distL="114300" distR="114300" simplePos="0" relativeHeight="251658240" behindDoc="0" locked="0" layoutInCell="1" allowOverlap="1"`,
		`relativeFrom="column"><posOffset`, `>0</posOffset>`, `relativeFrom="paragraph"`,
		`<wrapSquare wrapText="bothSides"`, `descr="chart"`,
	} {
		if !strings.Contains(x, want) {
			t.Errorf("missing %s in %s", want, x)
		}
	}

	d2 := reopen(t, d)
	got := firstImage(d2)
	if got == nil || !got.Floating() || got.AltText() != "chart" {
		t.Fatalf("reopened image: %+v", got)
	}
	if w, _ := got.Size(); w != 40*emuPx {
		t.Errorf("reopened width %d", w)
	}
}

func TestFloatingImage_WrapModesAndPositions(t *testing.T) {
	cases := []struct {
		name string
		opts docx.FloatOptions
		want []string
	}{
		{"tight", docx.FloatOptions{Wrap: docx.WrapTight}, []string{`<wrapTight wrapText="bothSides"><wrapPolygon edited="0"><start x="0" y="0"`}},
		{"top and bottom", docx.FloatOptions{Wrap: docx.WrapTopAndBottom}, []string{`<wrapTopAndBottom`}},
		{"none", docx.FloatOptions{Wrap: docx.WrapNone}, []string{`<wrapNone`, `behindDoc="0"`}},
		{"in front", docx.FloatOptions{Wrap: docx.WrapInFront}, []string{`<wrapNone`, `behindDoc="0"`}},
		{"behind", docx.FloatOptions{Wrap: docx.WrapBehindText}, []string{`<wrapNone`, `behindDoc="1"`}},
		{"aligned to page", docx.FloatOptions{
			H: docx.Position{RelativeTo: docx.RelativeToPage, Align: docx.FloatAlignRight},
			V: docx.Position{RelativeTo: docx.RelativeToMargin, Align: docx.FloatAlignBottom},
		}, []string{`relativeFrom="page"><align`, `>right</align>`, `relativeFrom="margin"><align`, `>bottom</align>`}},
		{"offsets", docx.FloatOptions{
			H: docx.Position{RelativeTo: docx.RelativeToCharacter, Offset: -914400},
			V: docx.Position{RelativeTo: docx.RelativeToLine, Offset: 457200},
		}, []string{`relativeFrom="character"`, `>-914400</posOffset>`, `relativeFrom="line"`, `>457200</posOffset>`}},
		{"distance and flags", docx.FloatOptions{
			Distance:     &docx.WrapDistance{Top: 1, Bottom: 2, Left: 3, Right: 4},
			LayoutInCell: docx.Off(), AllowOverlap: docx.Off(),
		}, []string{`distT="1" distB="2" distL="3" distR="4"`, `layoutInCell="0" allowOverlap="0"`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := docx.New()
			c.opts.AltText = "x"
			if _, err := d.Body().AddParagraph().AddRun("").AddFloatingImage(bytes.NewReader(pngBytes(t, 4, 4, 1)), c.opts); err != nil {
				t.Fatal(err)
			}
			x := savedDocXML(t, d)
			for _, w := range c.want {
				if !strings.Contains(x, w) {
					t.Errorf("missing %s in %s", w, x)
				}
			}
		})
	}
}

func TestFloatingImage_InvalidOptions(t *testing.T) {
	for name, opts := range map[string]docx.FloatOptions{
		"line horizontally":   {H: docx.Position{RelativeTo: docx.RelativeToLine}},
		"column vertically":   {V: docx.Position{RelativeTo: docx.RelativeToColumn}},
		"left vertically":     {V: docx.Position{Align: docx.FloatAlignLeft}},
		"top horizontally":    {H: docx.Position{Align: docx.FloatAlignTop}},
		"unknown base":        {H: docx.Position{RelativeTo: "nowhere"}},
		"align and offset":    {H: docx.Position{Align: docx.FloatAlignCenter, Offset: 5}},
		"offset out of range": {V: docx.Position{Offset: 1 << 40}},
		"negative distance":   {Distance: &docx.WrapDistance{Left: -1}},
		"unknown wrap":        {Wrap: "sideways"},
	} {
		t.Run(name, func(t *testing.T) {
			d := docx.New()
			_, err := d.Body().AddParagraph().AddRun("").AddFloatingImage(bytes.NewReader(pngBytes(t, 4, 4, 1)), opts)
			if !errors.Is(err, docx.ErrInvalidPosition) {
				t.Fatalf("err = %v, want ErrInvalidPosition", err)
			}
			if n := len(mediaNames(zipEntries(t, d))); n != 0 {
				t.Errorf("a refused image stored %d media parts", n)
			}
		})
	}
	d := docx.New()
	run := d.Body().AddParagraph().AddRun("")
	if _, err := run.AddFloatingImage(bytes.NewReader([]byte("nope")), docx.FloatOptions{}); !errors.Is(err, docx.ErrUnsupportedImage) {
		t.Errorf("bad data: %v", err)
	}
	if _, err := run.AddFloatingImage(bytes.NewReader(pngBytes(t, 4, 4, 1)), docx.FloatOptions{ImageOptions: docx.ImageOptions{Width: -1}}); !errors.Is(err, docx.ErrInvalidImageSize) {
		t.Errorf("negative width: %v", err)
	}
}

var relHeightRe = regexp.MustCompile(`relativeHeight="(\d+)"`)

func relativeHeights(t *testing.T, x string) []int64 {
	t.Helper()
	var out []int64
	for _, m := range relHeightRe.FindAllStringSubmatch(x, -1) {
		n, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

// TestFloatingImage_RelativeHeightAboveDocument checks that each new
// floating image goes in front of every floating object already in the
// document, including ones in headers and in raw content the scan reaches.
func TestFloatingImage_RelativeHeightAboveDocument(t *testing.T) {
	d := docx.New()
	hdr := d.LastSection().SetHeader(docx.HeaderDefault)
	if _, err := hdr.AddParagraph().AddRun("").AddFloatingImage(bytes.NewReader(pngBytes(t, 4, 4, 1)), docx.FloatOptions{}); err != nil {
		t.Fatal(err)
	}
	run := d.Body().AddParagraph().AddRun("")
	for range 2 {
		if _, err := run.AddFloatingImage(bytes.NewReader(pngBytes(t, 4, 4, 2)), docx.FloatOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	got := relativeHeights(t, savedDocXML(t, d))
	if len(got) != 2 || got[0] != 251658241 || got[1] != 251658242 {
		t.Errorf("body relativeHeights = %v, want 251658241, 251658242 (header has 251658240)", got)
	}

	// A reopened document continues above its maximum; an anchor kept raw
	// (inside a content control) counts too.
	src, err := os.ReadFile(filepath.Join("..", "testdata", "fixtures", "word", "template_cover_sdt.docx"))
	if err != nil {
		t.Fatal(err)
	}
	d2, err := docx.OpenBytes(src)
	if err != nil {
		t.Fatal(err)
	}
	before := relativeHeights(t, savedDocXML(t, d2))
	maxBefore := int64(0)
	for _, h := range before {
		maxBefore = max(maxBefore, h)
	}
	if _, err := d2.Body().AddParagraph().AddRun("").AddFloatingImage(bytes.NewReader(pngBytes(t, 4, 4, 3)), docx.FloatOptions{}); err != nil {
		t.Fatal(err)
	}
	after := relativeHeights(t, savedDocXML(t, d2))
	if len(after) != len(before)+1 || after[len(after)-1] != maxBefore+1 {
		t.Errorf("relativeHeights %v → %v; the new one should be %d", before, after, maxBefore+1)
	}
}

func TestFloatingImage_DocPrIDsUniqueWithInline(t *testing.T) {
	d := docx.New()
	run := d.Body().AddParagraph().AddRun("")
	if _, err := run.AddImage(bytes.NewReader(pngBytes(t, 4, 4, 1)), docx.ImageOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := run.AddFloatingImage(bytes.NewReader(pngBytes(t, 4, 4, 2)), docx.FloatOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := run.AddImage(bytes.NewReader(pngBytes(t, 4, 4, 3)), docx.ImageOptions{}); err != nil {
		t.Fatal(err)
	}
	ids := extractDocPrIDs(savedDocXML(t, d))
	if strings.Join(ids, ",") != "1,2,3" {
		t.Errorf("docPr ids = %v", ids)
	}
}

func TestImage_ImagesYieldsAnchoredPicturesOnly(t *testing.T) {
	// template_cover_sdt.docx holds floating text boxes, which are not
	// pictures; poi/WithGIF.docx a floating picture.
	src, err := os.ReadFile(filepath.Join("..", "testdata", "fixtures", "poi", "WithGIF.docx"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := docx.OpenBytes(src)
	if err != nil {
		t.Fatal(err)
	}
	img := firstImage(d)
	if img == nil || !img.Floating() {
		t.Fatalf("WithGIF.docx: floating picture not yielded: %v", img)
	}
	if b, err := img.Bytes(); err != nil || len(b) == 0 {
		t.Errorf("Bytes: %v", err)
	}
	img.SetSize(914400, 914400)
	if w, h := img.Size(); w != 914400 || h != 914400 {
		t.Errorf("SetSize on an anchor: %d x %d", w, h)
	}
}

func TestImage_Crop(t *testing.T) {
	d := docx.New()
	img, err := d.Body().AddParagraph().AddRun("").AddImage(bytes.NewReader(pngBytes(t, 10, 10, 1)), docx.ImageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if img.Crop() != (docx.Crop{}) {
		t.Errorf("new image crop = %+v", img.Crop())
	}
	want := docx.Crop{Left: docx.PercentThousandths(10), Bottom: docx.PercentThousandths(25.5), Right: -5000}
	img.SetCrop(want)
	if img.Crop() != want {
		t.Errorf("Crop = %+v, want %+v", img.Crop(), want)
	}
	x := savedDocXML(t, d)
	if !strings.Contains(x, `<srcRect l="10000" r="-5000" b="25500"`) {
		t.Errorf("srcRect not written: %s", x)
	}
	if strings.Index(x, "<srcRect") > strings.Index(x, "<stretch") {
		t.Error("srcRect must come before stretch")
	}
	if got := firstImage(reopen(t, d)).Crop(); got != want {
		t.Errorf("reopened crop = %+v", got)
	}

	// Crops that leave nothing, or go beyond 100%, are ignored.
	img.SetCrop(docx.Crop{Left: 60000, Right: 40000})
	img.SetCrop(docx.Crop{Top: 100000})
	if img.Crop() != want {
		t.Errorf("invalid crop applied: %+v", img.Crop())
	}
	img.SetCrop(docx.Crop{})
	if strings.Contains(savedDocXML(t, d), "srcRect") {
		t.Error("zero crop should remove a:srcRect")
	}
}

func TestImage_SVGWithFallback(t *testing.T) {
	svg, fallback := badgeSVG(t), badgePNG(t)
	d := docx.New()
	run := d.Body().AddParagraph().AddRun("")
	if _, err := run.AddImage(bytes.NewReader(svg), docx.ImageOptions{AltText: "badge"}); !errors.Is(err, docx.ErrUnsupportedImage) || !strings.Contains(err.Error(), "FallbackPNG") {
		t.Fatalf("SVG without fallback: %v", err)
	}
	if _, err := run.AddImage(bytes.NewReader(svg), docx.ImageOptions{FallbackPNG: []byte("x")}); !errors.Is(err, docx.ErrUnsupportedImage) {
		t.Fatalf("bad fallback: %v", err)
	}
	img, err := run.AddImage(bytes.NewReader(svg), docx.ImageOptions{AltText: "badge", FallbackPNG: fallback})
	if err != nil {
		t.Fatal(err)
	}
	if w, h := img.Size(); w != 120*emuPx || h != 60*emuPx {
		t.Errorf("SVG size %d x %d, want its width and height", w, h)
	}
	entries := zipEntries(t, d)
	x := string(entries["word/document.xml"])
	if !strings.Contains(x, `uri="{96DAC541-7B7A-43D3-8B79-37D633B846F1}"`) || !strings.Contains(x, "svgBlip") {
		t.Errorf("no svgBlip extension: %s", x)
	}
	if ct := string(entries["[Content_Types].xml"]); !strings.Contains(ct, `Extension="svg" ContentType="image/svg+xml"`) {
		t.Errorf("content types lack svg: %s", ct)
	}

	got := firstImage(reopen(t, d))
	if b, err := got.Bytes(); err != nil || !bytes.Equal(b, fallback) {
		t.Errorf("Bytes should be the PNG fallback (err %v)", err)
	}
	if b, ok := got.SVG(); !ok || !bytes.Equal(b, svg) {
		t.Errorf("SVG() = %d bytes, %v", len(b), ok)
	}
	raster, err := run.AddImage(bytes.NewReader(pngBytes(t, 2, 2, 9)), docx.ImageOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := raster.SVG(); ok {
		t.Error("a raster image reports an SVG")
	}
}

func TestImage_SVGSizes(t *testing.T) {
	fallback := pngBytes(t, 30, 10, 1)
	for name, c := range map[string]struct {
		svg  string
		w, h int64
	}{
		"units":                 {`<svg xmlns="http://www.w3.org/2000/svg" width="1in" height="72pt"/>`, 96, 96},
		"viewBox only":          {`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 50 25"/>`, 50, 25},
		"percent uses viewBox":  {`<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="100%" viewBox="0,0,40,20"/>`, 40, 20},
		"one side and viewBox":  {`<svg xmlns="http://www.w3.org/2000/svg" width="80" viewBox="0 0 40 20"/>`, 80, 40},
		"nothing uses fallback": {`<svg xmlns="http://www.w3.org/2000/svg"/>`, 30, 10},
	} {
		t.Run(name, func(t *testing.T) {
			d := docx.New()
			img, err := d.Body().AddParagraph().AddRun("").AddImage(strings.NewReader(c.svg), docx.ImageOptions{FallbackPNG: fallback})
			if err != nil {
				t.Fatal(err)
			}
			if w, h := img.Size(); w != docx.EMU(c.w*emuPx) || h != docx.EMU(c.h*emuPx) {
				t.Errorf("size %d x %d px, want %d x %d", w/emuPx, h/emuPx, c.w, c.h)
			}
		})
	}
	d := docx.New()
	_, err := d.Body().AddParagraph().AddRun("").AddImage(strings.NewReader(`<?xml version="1.0"?><svgx/><svg/>`), docx.ImageOptions{FallbackPNG: fallback})
	if !errors.Is(err, docx.ErrUnsupportedImage) {
		t.Errorf("non-svg root: %v", err)
	}
}

func TestFloatingImage_SVGInCellAndHeader(t *testing.T) {
	d := docx.New()
	cell := slices1(d.Body().AddTable(1, 1, docx.TableOptions{}))
	img, err := cell.AddParagraph().AddRun("").AddFloatingImage(bytes.NewReader(badgeSVG(t)), docx.FloatOptions{
		ImageOptions: docx.ImageOptions{AltText: "badge", FallbackPNG: badgePNG(t)},
		Wrap:         docx.WrapTopAndBottom,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := img.SVG(); !ok || !img.Floating() {
		t.Error("floating SVG lost its SVG or its anchor")
	}
	x := savedDocXML(t, d)
	if !strings.Contains(x, `layoutInCell="1"`) {
		t.Error("layoutInCell should default to on")
	}
}

// slices1 returns the first cell of a table.
func slices1(tbl *docx.Table) *docx.Cell {
	for r := range tbl.Rows() {
		for c := range r.Cells() {
			return c
		}
	}
	return nil
}

func TestPercentThousandths(t *testing.T) {
	if docx.PercentThousandths(12.5) != 12500 || docx.ThousandthPercent(25000).Percent() != 25 {
		t.Error("ThousandthPercent conversions")
	}
}
