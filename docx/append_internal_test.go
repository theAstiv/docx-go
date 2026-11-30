package docx

import (
	"archive/zip"
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/parts"
)

func internalPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 200, G: 10, B: 10, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// docRelID returns the id of the main document's relationship whose type
// ends in suffix, read from the saved package.
func docRelID(t *testing.T, d *Document, suffix string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := d.Save(&buf); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		if f.Name != "word/_rels/document.xml.rels" {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		re := regexp.MustCompile(`<Relationship\b[^>]*>`)
		for _, tag := range re.FindAllString(string(data), -1) {
			typ := regexp.MustCompile(`Type="([^"]*)"`).FindStringSubmatch(tag)
			id := regexp.MustCompile(`Id="([^"]*)"`).FindStringSubmatch(tag)
			if typ != nil && id != nil && strings.HasSuffix(typ[1], suffix) {
				return id[1]
			}
		}
	}
	t.Fatalf("no relationship of type *%s", suffix)
	return ""
}

func TestMergeIssues(t *testing.T) {
	got := mergeIssues(&parts.MergeResult{
		EvenOddIgnored: true, DroppedNoteRefs: 1, DroppedComments: 2, DroppedRels: 3,
		MissingStyles: []string{"Gone", "Lost"},
		RenamedBookmarks: []parts.BookmarkRename{
			{Old: "_Toc1", New: "_Toc1_2"}, {Old: "Intro", New: "Intro_2"}, {Old: "_Ref9", New: "_Ref9_2"},
		},
	})
	want := []string{
		"2 comment(s)", "1 footnote or endnote", "3 reference(s)", "Gone, Lost",
		`bookmark "Intro" was renamed "Intro_2"`, "2 hidden bookmark(s)", "even pages",
	}
	if len(got) != len(want) {
		t.Fatalf("%d issues, want %d: %v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].Severity != "warning" || !strings.Contains(got[i].Message, w) {
			t.Errorf("issue %d = %+v, want a warning containing %q", i, got[i], w)
		}
	}
	if mergeIssues(&parts.MergeResult{}) != nil {
		t.Error("a clean merge reported issues")
	}
}

// A merge that fails part-way (here: body content whose link names a header
// relationship, which the copier refuses) leaves the target exactly as it
// was, although styles, lists, notes and header parts were already copied.
func TestAppendDocument_Atomic(t *testing.T) {
	for _, sections := range []SectionHandling{UseTargetSections, KeepSourceSections} {
		dst := New()
		dst.LastSection().SetHeader(HeaderDefault).SetText("target header")
		dp := dst.Body().AddParagraph()
		dp.AddRun("target")
		dp.AddFootnote("target note")
		if _, err := dst.Body().AddParagraph().AddBookmark("Mark"); err != nil {
			t.Fatal(err)
		}
		var before bytes.Buffer
		if err := dst.Save(&before); err != nil {
			t.Fatal(err)
		}

		src := New()
		src.Styles().AddParagraphStyle("Accent", "Accent", StyleOptions{}).Font().SetColor("00FF00")
		l := src.CreateList(ListOptions{Style: ListBullet})
		sec := src.LastSection()
		sec.SetHeader(HeaderDefault).SetText("source header")
		p := src.Body().AddParagraph()
		p.Format().SetStyle("Accent")
		p.SetList(l, 0)
		p.AddRun("source")
		p.AddFootnote("source note")
		if _, err := p.AddBookmark("Mark"); err != nil {
			t.Fatal(err)
		}
		if _, err := src.Body().AddParagraph().AddRun("").AddImage(bytes.NewReader(internalPNG(t)), ImageOptions{}); err != nil {
			t.Fatal(err)
		}
		link, err := src.Body().AddParagraph().AddHyperlink("https://example.com/", HyperlinkOptions{})
		if err != nil {
			t.Fatal(err)
		}
		link.AddRun("bad link")
		// A relationship to the footnotes part, which the copier refuses
		// (notes are merged through their typed model, never as bytes).
		link.h.RID = docRelID(t, src, "/footnotes")

		para := dst.Body().AddParagraph() // a proxy that must survive
		para.AddRun("tail")
		var mid bytes.Buffer
		if err := dst.Save(&mid); err != nil {
			t.Fatal(err)
		}
		_, err = dst.AppendDocument(src, AppendOptions{Sections: sections})
		if !errors.Is(err, parts.ErrUncopiedRelationship) {
			t.Fatalf("sections %d: AppendDocument = %v, want ErrUncopiedRelationship", sections, err)
		}
		var after bytes.Buffer
		if err := dst.Save(&after); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(mid.Bytes(), after.Bytes()) {
			t.Errorf("sections %d: a failed append changed the saved document", sections)
		}
		para.AddRun("!")
		if err := para.Remove(); err != nil {
			t.Errorf("sections %d: proxy after a failed append: %v", sections, err)
		}
		// The document still takes a good append afterwards.
		link.h.RID = ""
		if _, err := dst.AppendDocument(src, AppendOptions{Sections: sections}); err != nil {
			t.Fatalf("sections %d: append after a failure: %v", sections, err)
		}
	}
}
