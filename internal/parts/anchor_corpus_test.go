package parts

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/canon"
	"github.com/theAstiv/docx-go/internal/nsfix"
	"github.com/theAstiv/docx-go/internal/oxml/dml"
	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/raw"
	"github.com/theAstiv/docx-go/internal/oxml/roundtrip"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// TestAnchorCorpusFidelity reads every floating drawing (wp:anchor) in the
// fixture corpus, in every part (body, headers, footers, notes) and at any
// depth (inside content controls and text boxes), through the typed
// dml.CT_Anchor and wml.CT_Drawing, and requires the output to equal the
// input under canonicalisation. It then opens and saves each file holding
// an anchor and requires every anchor of the saved file to equal the
// original's. Typing wp:anchor must not change any of them.
func TestAnchorCorpusFidelity(t *testing.T) {
	files := corpusFiles(t)
	anchors, withAnchors := 0, 0
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		before := anchorsByPart(t, f, src)
		if len(before) == 0 {
			continue
		}
		withAnchors++
		for part, list := range before {
			for i, a := range list {
				anchors++
				if err := roundtrip.Fidelity(new(dml.CT_Anchor), a.anchor); err != nil {
					t.Errorf("%s!%s anchor %d: %v", f, part, i, err)
				}
				d := new(wml.CT_Drawing)
				if err := roundtrip.Fidelity(d, a.drawing); err != nil {
					t.Errorf("%s!%s drawing %d: %v", f, part, i, err)
				}
				if !d.IsAnchor() {
					t.Errorf("%s!%s drawing %d: anchor not typed", f, part, i)
				}
			}
		}

		pkg, err := Open(bytes.NewReader(src), int64(len(src)))
		if err != nil {
			t.Fatalf("%s: open: %v", f, err)
		}
		var out bytes.Buffer
		if err := pkg.Save(&out); err != nil {
			t.Fatalf("%s: save: %v", f, err)
		}
		after := anchorsByPart(t, f+" (saved)", out.Bytes())
		for part, list := range before {
			got := after[part]
			if len(got) != len(list) {
				t.Errorf("%s!%s: %d anchors after save, %d before", f, part, len(got), len(list))
				continue
			}
			for i := range list {
				eq, err := canon.Equal(list[i].anchor, got[i].anchor)
				if err != nil {
					t.Fatalf("%s!%s anchor %d: %v", f, part, i, err)
				}
				if !eq {
					ci, _ := canon.XML(list[i].anchor)
					co, _ := canon.XML(got[i].anchor)
					t.Errorf("%s!%s anchor %d changed on save\nbefore: %s\nafter:  %s", f, part, i, ci, co)
				}
			}
		}
	}
	// The corpus held 4 anchors in 3 files when this test was written
	// (poi/drawing.docx, poi/WithGIF.docx, word/template_cover_sdt.docx).
	if anchors < 4 || withAnchors < 3 {
		t.Fatalf("found %d anchors in %d files; the corpus should hold at least 4 in 3", anchors, withAnchors)
	}
	t.Logf("%d anchors in %d of %d files", anchors, withAnchors, len(files))
}

func corpusFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	root := filepath.Join("..", "..", "testdata", "fixtures")
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".docx") && !strings.HasPrefix(d.Name(), "~$") {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no fixtures found")
	}
	return files
}

// anchorSample is one wp:anchor and its enclosing w:drawing, each encoded on
// its own with the namespace declarations it needs.
type anchorSample struct {
	anchor, drawing []byte
}

// anchorsByPart returns the anchors of every XML part under word/, in
// document order.
func anchorsByPart(t *testing.T, from string, data []byte) map[string][]anchorSample {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("%s: %v", from, err)
	}
	out := map[string][]anchorSample{}
	for _, zf := range zr.File {
		if !strings.HasPrefix(zf.Name, "word/") || !strings.HasSuffix(zf.Name, ".xml") {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		part, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(part, []byte("anchor")) {
			continue
		}
		dec := xml.NewDecoder(bytes.NewReader(part))
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			se, ok := tok.(xml.StartElement)
			if !ok {
				continue
			}
			re := new(raw.RawElement)
			if err := re.UnmarshalXML(dec, se); err != nil {
				t.Fatalf("%s!%s: %v", from, zf.Name, err)
			}
			collectAnchors(t, from, re, out, strings.ToLower(zf.Name))
		}
	}
	return out
}

func collectAnchors(t *testing.T, from string, re *raw.RawElement, out map[string][]anchorSample, part string) {
	t.Helper()
	if re.QName == ns.Qn("w:drawing") {
		for _, c := range re.Children {
			if k, ok := c.(*raw.RawElement); ok && k.QName == ns.Qn("wp:anchor") {
				out[part] = append(out[part], anchorSample{
					anchor:  encodeRaw(t, from, k),
					drawing: encodeRaw(t, from, re),
				})
			}
		}
	}
	for _, c := range re.Children {
		if k, ok := c.(*raw.RawElement); ok {
			collectAnchors(t, from, k, out, part)
		}
	}
}

func encodeRaw(t *testing.T, from string, re *raw.RawElement) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := xml.NewEncoder(&buf)
	if err := re.MarshalXML(enc, xml.StartElement{}); err != nil {
		t.Fatalf("%s: encode %v: %v", from, re.QName, err)
	}
	if err := enc.Flush(); err != nil {
		t.Fatal(err)
	}
	fixed, err := nsfix.Fix(buf.Bytes())
	if err != nil {
		t.Fatalf("%s: nsfix: %v", from, err)
	}
	return fixed
}
