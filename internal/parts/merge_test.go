package parts

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

func refsNamed(names ...string) []wml.BookmarkRef {
	out := make([]wml.BookmarkRef, 0, len(names))
	for i, n := range names {
		out = append(out, wml.BookmarkRef{ID: int64(i), Name: n, Start: nil})
	}
	return out
}

func TestBookmarkRenames(t *testing.T) {
	long := strings.Repeat("x", 40)
	target := refsNamed("Intro", "A", "A_2", long)
	source := refsNamed("intro", "A", "A_3", "Keep", "INTRO", strings.ToUpper(long))
	m, got := bookmarkRenames(target, source)
	want := []BookmarkRename{
		{Old: "intro", New: "intro_2"},
		{Old: "A", New: "A_4"}, // A_2 is the target's, A_3 the source's
		{Old: strings.ToUpper(long), New: strings.ToUpper(long[:38]) + "_2"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("renames %v, want %v", got, want)
	}
	if m["intro"] != "intro_2" || m["a"] != "A_4" || m[long] != strings.ToUpper(long[:38])+"_2" || len(m) != 3 {
		t.Errorf("map %v", m)
	}
	if m, got := bookmarkRenames(refsNamed("x"), refsNamed("y")); m != nil || got != nil {
		t.Errorf("no clash: %v %v", m, got)
	}
}

// A merge refused before any change, and one failing part-way, leave the
// target as it was.
func TestMerge_Refused(t *testing.T) {
	dst := New()
	src := New()
	var before bytes.Buffer
	if err := dst.Save(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := dst.Merge(src, 5, MergeOptions{}); err == nil {
		t.Error("index outside the body: no error")
	}
	if _, err := dst.Merge(nil, 0, MergeOptions{}); err == nil {
		t.Error("nil source: no error")
	}
	if _, err := dst.Merge(src, 0, MergeOptions{Styles: 9}); err == nil {
		t.Error("unknown style rule: no error")
	}
	if _, err := dst.Merge(src, 0, MergeOptions{Sections: SectionOptions{Mode: 9, PageBreakBefore: false}}); err == nil {
		t.Error("unknown section mode: no error")
	}
	var after bytes.Buffer
	if err := dst.Save(&after); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before.Bytes(), after.Bytes()) {
		t.Error("a refused merge changed the target")
	}
}

// Merge on fixture pairs, through the same checks the step tests use.
func TestMerge_Fixtures(t *testing.T) {
	for _, pr := range []struct{ dst, src string }{
		{"poi/headerFooter.docx", "word/template_header_footer.docx"},
		{"poi/NumberingWOverrides.docx", "poi/ComplexNumberedLists.docx"},
		{"word/template_rich.docx", "word/template_rich.docx"},
	} {
		for _, mode := range []SectionMode{UseTarget, KeepSource} {
			t.Run(pr.src+"-"+modeName(mode), func(t *testing.T) {
				dst := openFixture(t, pr.dst)
				src := openFixture(t, pr.src)
				if pr.src == pr.dst {
					src = dst
				}
				n := len(dst.DocPart.Body().Children)
				res, err := dst.Merge(src, n, MergeOptions{Styles: RenameSource, Sections: SectionOptions{Mode: mode, PageBreakBefore: true}})
				if err != nil {
					t.Fatal(err)
				}
				if len(dst.DocPart.Body().Children) <= n {
					t.Error("nothing was placed")
				}
				if pr.src == pr.dst {
					var scan wml.IDScan
					wml.ScanBlocks(src.DocPart.Body().Children[:n], &scan)
					if len(scan.Bookmarks) > 0 && len(res.RenamedBookmarks) == 0 {
						t.Error("self-merge renamed no bookmark")
					}
				}
				_, re := saveReopen(t, dst, "merge-"+modeName(mode)+"-"+strings.ReplaceAll(pr.src, "/", "-"))
				checkPackage(t, re)
				checkNumbering(t, re)
				checkNoteRefs(t, re)
				checkUniqueStyles(t, re)
			})
		}
	}
}
