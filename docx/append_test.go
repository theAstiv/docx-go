package docx_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/docx"
)

// ── helpers ──────────────────────────────────────────────────────────────────

func openFile(t *testing.T, path string) *docx.Document {
	t.Helper()
	data, err := os.ReadFile(path) // #nosec G304 -- test fixture path
	if err != nil {
		t.Fatal(err)
	}
	d, err := docx.OpenBytes(data)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	return d
}

var (
	reDocPr      = regexp.MustCompile(`<wp:docPr\b[^>]*?\bid="(\d+)"`)
	reBmStart    = regexp.MustCompile(`<w:bookmarkStart\b[^>]*>`)
	reBmEnd      = regexp.MustCompile(`<w:bookmarkEnd\b[^>]*>`)
	reAttrID     = regexp.MustCompile(`\bw:id="(-?\d+)"`)
	reAttrName   = regexp.MustCompile(`\bw:name="([^"]*)"`)
	reStoryParts = regexp.MustCompile(`^word/(document|header\d*|footer\d*|footnotes|endnotes)\.xml$`)
)

// checkMergedIDs saves d and checks, over every story part, that drawing
// ids are unique, that bookmark names are unique ignoring case, and that
// every bookmark id has one start and one end.
func checkMergedIDs(t *testing.T, d *docx.Document) {
	t.Helper()
	docPr := map[string]int{}
	names := map[string]string{}
	starts, ends := map[string]int{}, map[string]int{}
	for name, data := range zipEntries(t, d) {
		if !reStoryParts.MatchString(name) {
			continue
		}
		s := string(data)
		for _, m := range reDocPr.FindAllStringSubmatch(s, -1) {
			docPr[m[1]]++
		}
		for _, tag := range reBmStart.FindAllString(s, -1) {
			id := reAttrID.FindStringSubmatch(tag)
			nm := reAttrName.FindStringSubmatch(tag)
			if id == nil || nm == nil {
				t.Errorf("%s: bookmark start without id or name: %s", name, tag)
				continue
			}
			starts[name+"#"+id[1]]++
			if prev, dup := names[strings.ToLower(nm[1])]; dup {
				t.Errorf("bookmark name %q used twice (%s, %s)", nm[1], prev, name)
			}
			names[strings.ToLower(nm[1])] = name
		}
		for _, tag := range reBmEnd.FindAllString(s, -1) {
			if id := reAttrID.FindStringSubmatch(tag); id != nil {
				ends[name+"#"+id[1]]++
			}
		}
	}
	for id, n := range docPr {
		if n > 1 {
			t.Errorf("wp:docPr id %s used %d times", id, n)
		}
	}
	for id, n := range starts {
		if n != 1 || ends[id] != 1 {
			t.Errorf("bookmark %s: %d starts, %d ends", id, n, ends[id])
		}
	}
}

func hasWarning(issues []docx.ValidationIssue, sub string) bool {
	return slices.ContainsFunc(issues, func(i docx.ValidationIssue) bool {
		return i.Severity == "warning" && strings.Contains(i.Message, sub)
	})
}

// ── self-append ──────────────────────────────────────────────────────────────

// A document appended to itself (UseTargetSections) reads as its text
// twice, before and after a save, and its ids stay unique.
func TestAppendDocument_SelfText(t *testing.T) {
	files, err := filepath.Glob("../testdata/fixtures/*/*.docx")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 40 {
		t.Fatalf("only %d fixtures", len(files))
	}
	for _, f := range files {
		t.Run(filepath.Base(filepath.Dir(f))+"/"+filepath.Base(f), func(t *testing.T) {
			if filepath.Base(f) == "deep-table-cell.docx" {
				// 15,000 nested tables: a depth-limit test, not an append
				// case, and most of this test's time under -race.
				t.Skip("depth stress fixture")
			}
			t.Parallel()
			d := openFile(t, f)
			before := d.Text()
			if _, err := d.AppendDocument(d, docx.AppendOptions{}); err != nil {
				t.Fatalf("AppendDocument: %v", err)
			}
			if got := d.Text(); got != before+before {
				t.Fatalf("Text after self-append differs from the text twice (%d vs %d bytes)", len(got), 2*len(before))
			}
			re := reopen(t, d)
			if got := re.Text(); got != before+before {
				t.Fatalf("Text after save differs from the text twice (%d vs %d bytes)", len(got), 2*len(before))
			}
			checkMergedIDs(t, re)
		})
	}
}

// KeepSourceSections on a document appended to itself keeps every
// paragraph, and gives the copy sections and headers of its own.
func TestAppendDocument_SelfKeepSource(t *testing.T) {
	for _, f := range []string{
		"../testdata/fixtures/word/template_header_footer.docx",
		"../testdata/fixtures/word/template_sections.docx",
		"../testdata/fixtures/poi/DiffFirstPageHeadFoot.docx",
		"../testdata/fixtures/poi/headerPic.docx",
	} {
		t.Run(filepath.Base(f), func(t *testing.T) {
			d := openFile(t, f)
			before := d.Text()
			nh := len(zipNames(t, d, "word/header"))
			if _, err := d.AppendDocument(d, docx.AppendOptions{Sections: docx.KeepSourceSections, PageBreakBefore: true}); err != nil {
				t.Fatal(err)
			}
			re := reopen(t, d)
			got := re.Text()
			// A copy ending in a table gets an empty paragraph for its
			// section break.
			if !strings.HasPrefix(got, before) || !strings.Contains(got[len(before):], strings.TrimSpace(before)) {
				t.Errorf("text after self-append lost content")
			}
			if nh > 0 && len(zipNames(t, re, "word/header")) <= nh {
				t.Errorf("no header part was copied (%d before)", nh)
			}
			checkMergedIDs(t, re)
		})
	}
}

func zipNames(t *testing.T, d *docx.Document, prefix string) []string {
	t.Helper()
	var out []string
	for name := range zipEntries(t, d) {
		if strings.HasPrefix(name, prefix) && !strings.Contains(name, "_rels") {
			out = append(out, name)
		}
	}
	return out
}

// ── clash pairs ──────────────────────────────────────────────────────────────

func styledDoc(color string) *docx.Document {
	d := docx.New()
	st := d.Styles().AddParagraphStyle("Accent", "Accent", docx.StyleOptions{})
	st.Font().SetColor(color)
	p := d.Body().AddParagraph()
	p.Format().SetStyle("Accent")
	p.AddRun("accent " + color)
	return d
}

func TestAppendDocument_StyleClash(t *testing.T) {
	for _, tc := range []struct {
		conflict docx.StyleConflict
		wantID   string
		color    string
	}{
		{docx.KeepTargetStyles, "Accent", "FF0000"},
		{docx.RenameSourceStyles, "Accent_2", "0000FF"},
	} {
		dst, src := styledDoc("FF0000"), styledDoc("0000FF")
		if _, err := dst.AppendDocument(src, docx.AppendOptions{StyleConflict: tc.conflict}); err != nil {
			t.Fatal(err)
		}
		re := reopen(t, dst)
		var paras []*docx.Paragraph
		for p := range re.Body().Paragraphs() {
			if p.Text() != "" {
				paras = append(paras, p)
			}
		}
		if len(paras) != 2 {
			t.Fatalf("%d paragraphs with text, want 2", len(paras))
		}
		if got := paras[1].Format().Style(); got != tc.wantID {
			t.Errorf("conflict %d: appended paragraph has style %q, want %q", tc.conflict, got, tc.wantID)
		}
		st := re.Styles().ByID(tc.wantID)
		if st == nil {
			t.Fatalf("no style %q", tc.wantID)
		}
		if got := st.Font().Color(); got != tc.color {
			t.Errorf("style %q colour %q, want %q", tc.wantID, got, tc.color)
		}
		if re.Styles().ByID("Accent").Font().Color() != "FF0000" {
			t.Error("the target's own style changed")
		}
	}
}

func listDoc(items ...string) *docx.Document {
	d := docx.New()
	l := d.CreateList(docx.ListOptions{Style: docx.ListDecimal})
	for _, it := range items {
		p := d.Body().AddParagraph()
		p.AddRun(it)
		p.SetList(l, 0)
	}
	return d
}

// The appended list is a list of its own (new numId, new abstractNum with
// another nsid): it restarts at 1 instead of continuing the target's.
func TestAppendDocument_NumberingClash(t *testing.T) {
	dst, src := listDoc("a", "b"), listDoc("c", "d")
	if _, err := dst.AppendDocument(src, docx.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	re := reopen(t, dst)
	var ids []int64
	for p := range re.Body().Paragraphs() {
		if n := p.Format().NumID(); n != nil {
			ids = append(ids, *n)
		}
	}
	if len(ids) != 4 || ids[0] != ids[1] || ids[2] != ids[3] || ids[0] == ids[2] {
		t.Fatalf("numIds %v: want two items of one list, then two of another", ids)
	}
	num := string(partXML(t, re, "word/numbering.xml"))
	nsids := regexp.MustCompile(`<w:nsid w:val="([0-9A-Fa-f]+)"`).FindAllStringSubmatch(num, -1)
	seen := map[string]bool{}
	for _, m := range nsids {
		if seen[strings.ToUpper(m[1])] {
			t.Errorf("nsid %s used twice", m[1])
		}
		seen[strings.ToUpper(m[1])] = true
	}
}

func imageDoc(t *testing.T, shades ...uint8) *docx.Document {
	t.Helper()
	d := docx.New()
	for _, s := range shades {
		if _, err := d.Body().AddParagraph().AddRun("").AddImage(bytes.NewReader(pngBytes(t, 8, 8, s)), docx.ImageOptions{AltText: "img"}); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

// Both documents store their first image as word/media/image1.png; the
// copy's distinct image gets a new name and the shared one is stored once.
func TestAppendDocument_ImageClash(t *testing.T) {
	dst, src := imageDoc(t, 10), imageDoc(t, 20, 10)
	if _, err := dst.AppendDocument(src, docx.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	re := reopen(t, dst)
	media := zipNames(t, re, "word/media/")
	if len(media) != 2 {
		t.Errorf("media parts %v, want 2 (one shared image, one new)", media)
	}
	var n int
	for p := range re.Body().Paragraphs() {
		for r := range p.Runs() {
			for range r.Images() {
				n++
			}
		}
	}
	if n != 3 {
		t.Errorf("%d pictures, want 3", n)
	}
	checkMergedIDs(t, re)
}

// ── bookmarks ────────────────────────────────────────────────────────────────

func bookmarkDoc(t *testing.T, name, text string) *docx.Document {
	t.Helper()
	d := docx.New()
	b := d.Body()
	p := b.AddParagraph()
	p.AddRun(text)
	if _, err := p.AddBookmark(name); err != nil {
		t.Fatal(err)
	}
	q := b.AddParagraph()
	link, err := q.AddInternalLink(name, docx.HyperlinkOptions{})
	if err != nil {
		t.Fatal(err)
	}
	link.AddRun("go to " + text)
	b.AddParagraph().AddField(`PAGEREF `+name+` \h`, "1")
	b.AddParagraph().AddField(`REF "`+name+`" \h`, text)
	return d
}

// A bookmark whose name the target uses (ignoring case) is renamed, and the
// copy's link and fields follow it; the target's own keep the old name.
func TestAppendDocument_BookmarkClash(t *testing.T) {
	dst := bookmarkDoc(t, "Intro", "target")
	src := bookmarkDoc(t, "intro", "source")
	issues, err := dst.AppendDocument(src, docx.AppendOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasWarning(issues, `"intro" was renamed "intro_2"`) {
		t.Errorf("no rename warning in %v", issues)
	}
	re := reopen(t, dst)
	if re.Bookmark("intro_2") == nil || re.Bookmark("Intro") == nil {
		t.Fatal("bookmarks Intro and intro_2 not both present")
	}
	var anchors, instrs []string
	for p := range re.Body().Paragraphs() {
		for h := range p.Hyperlinks() {
			anchors = append(anchors, h.Anchor())
		}
		for f := range p.Fields() {
			instrs = append(instrs, f.Instruction())
		}
	}
	if want := []string{"Intro", "intro_2"}; !slices.Equal(anchors, want) {
		t.Errorf("link anchors %v, want %v", anchors, want)
	}
	want := []string{`PAGEREF Intro \h`, `REF "Intro" \h`, `PAGEREF intro_2 \h`, `REF "intro_2" \h`}
	if !slices.Equal(instrs, want) {
		t.Errorf("field instructions %q, want %q", instrs, want)
	}
	checkMergedIDs(t, re)

	// Appending again takes the next free suffix.
	if _, err := re.AppendDocument(src, docx.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	if re.Bookmark("intro_3") == nil {
		t.Error("second append: no bookmark intro_3")
	}
	checkMergedIDs(t, re)
}

// Bookmarks in copied headers and notes clash with the target's too.
func TestAppendDocument_BookmarkInHeaderAndNote(t *testing.T) {
	mk := func() *docx.Document {
		d := docx.New()
		h := d.LastSection().SetHeader(docx.HeaderDefault)
		hp := h.AddParagraph()
		hp.AddRun("header")
		if _, err := hp.AddBookmark("Head"); err != nil {
			t.Fatal(err)
		}
		p := d.Body().AddParagraph()
		p.AddRun("body")
		f := p.AddFootnote("note")
		for np := range f.Paragraphs() {
			if _, err := np.AddBookmark("Note"); err != nil {
				t.Fatal(err)
			}
		}
		return d
	}
	dst, src := mk(), mk()
	issues, err := dst.AppendDocument(src, docx.AppendOptions{Sections: docx.KeepSourceSections})
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`"Head" was renamed "Head_2"`, `"Note" was renamed "Note_2"`} {
		if !hasWarning(issues, w) {
			t.Errorf("missing warning %s in %v", w, issues)
		}
	}
	checkMergedIDs(t, reopen(t, dst))
}

// ── insert in the middle, proxies ────────────────────────────────────────────

func paraTexts(d *docx.Document) []string {
	var out []string
	for p := range d.Body().Paragraphs() {
		out = append(out, p.Text())
	}
	return out
}

func TestInsertDocument_Middle(t *testing.T) {
	d := docx.New()
	b := d.Body()
	pa, pb := b.AddParagraph(), b.AddParagraph()
	pa.AddRun("A")
	pb.AddRun("B")
	pc := b.AddParagraph()
	pc.AddRun("C")
	gone := b.AddParagraph()
	gone.AddRun("gone")
	if err := gone.Remove(); err != nil {
		t.Fatal(err)
	}
	src := docx.New()
	src.Body().AddParagraph().AddRun("S1")
	src.Body().AddParagraph().AddRun("S2")

	if _, err := b.InsertDocument(pb, src, docx.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	if got, want := paraTexts(d), []string{"A", "B", "S1", "S2", "C"}; !slices.Equal(got, want) {
		t.Fatalf("paragraphs %q, want %q", got, want)
	}
	// Proxies taken before the call still work.
	pb.AddRun("+")
	if err := pc.Remove(); err != nil {
		t.Errorf("Remove of a paragraph taken before the insert: %v", err)
	}
	if err := gone.Remove(); !errors.Is(err, docx.ErrNotInDocument) {
		t.Errorf("Remove of a removed paragraph = %v, want ErrNotInDocument", err)
	}
	if got, want := paraTexts(d), []string{"A", "B+", "S1", "S2"}; !slices.Equal(got, want) {
		t.Fatalf("paragraphs %q, want %q", got, want)
	}

	// nil inserts at the start.
	if _, err := b.InsertDocument(nil, src, docx.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := paraTexts(d); got[0] != "S1" || got[2] != "A" {
		t.Errorf("insert at start: paragraphs %q", got)
	}
	// A document inserted into itself, after its first paragraph.
	before := paraTexts(d)
	if _, err := b.InsertDocument(pa, d, docx.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	got := paraTexts(d)
	want := slices.Concat(before[:3], before, before[3:])
	if !slices.Equal(got, want) {
		t.Errorf("self-insert: paragraphs %q, want %q", got, want)
	}
	checkMergedIDs(t, reopen(t, d))
}

func TestInsertDocument_Errors(t *testing.T) {
	d := docx.New()
	d.Body().AddParagraph().AddRun("x")
	tbl := d.Body().AddTable(1, 1, docx.TableOptions{})
	var cellPara *docx.Paragraph
	for row := range tbl.Rows() {
		for cell := range row.Cells() {
			cellPara = cell.SetText("cell")
		}
	}
	other := docx.New()
	otherPara := other.Body().AddParagraph()
	before := saveBytes(t, d)

	if _, err := d.AppendDocument(nil, docx.AppendOptions{}); err == nil {
		t.Error("nil document: no error")
	}
	if _, err := d.Body().InsertDocument(otherPara, other, docx.AppendOptions{}); !errors.Is(err, docx.ErrNotInDocument) {
		t.Errorf("paragraph of another document: %v, want ErrNotInDocument", err)
	}
	if _, err := d.Body().InsertDocument(cellPara, other, docx.AppendOptions{}); !errors.Is(err, docx.ErrNotInBody) {
		t.Errorf("paragraph in a cell: %v, want ErrNotInBody", err)
	}
	if _, err := d.AppendDocument(other, docx.AppendOptions{StyleConflict: 7}); err == nil {
		t.Error("unknown StyleConflict: no error")
	}
	if _, err := d.AppendDocument(other, docx.AppendOptions{Sections: 7}); err == nil {
		t.Error("unknown Sections: no error")
	}
	if !bytes.Equal(saveBytes(t, d), before) {
		t.Error("a refused call changed the document")
	}
}

// ── sections, notes, warnings ────────────────────────────────────────────────

func TestAppendDocument_SectionsAndNotes(t *testing.T) {
	src := docx.New()
	src.SetEvenAndOddHeaders(true)
	sec := src.LastSection()
	sec.SetHeader(docx.HeaderDefault).SetText("source header")
	sec.SetHeader(docx.HeaderEven).SetText("source even header")
	p := src.Body().AddParagraph()
	p.AddRun("source text")
	p.AddFootnote("source footnote")
	p.AddEndnote("source endnote")

	for _, mode := range []docx.SectionHandling{docx.UseTargetSections, docx.KeepSourceSections} {
		dst := docx.New()
		dst.LastSection().SetHeader(docx.HeaderDefault).SetText("target header")
		q := dst.Body().AddParagraph()
		q.AddRun("target text")
		q.AddFootnote("target footnote")
		issues, err := dst.AppendDocument(src, docx.AppendOptions{Sections: mode, PageBreakBefore: true})
		if err != nil {
			t.Fatal(err)
		}
		re := reopen(t, dst)
		var notes []string
		for f := range re.Footnotes() {
			notes = append(notes, strings.TrimSpace(f.Text()))
		}
		if !slices.Contains(notes, "source footnote") || !slices.Contains(notes, "target footnote") {
			t.Errorf("mode %d: footnotes %q", mode, notes)
		}
		var ends []string
		for e := range re.Endnotes() {
			ends = append(ends, strings.TrimSpace(e.Text()))
		}
		if !slices.Contains(ends, "source endnote") {
			t.Errorf("mode %d: endnotes %q", mode, ends)
		}
		headers := 0
		for name, data := range zipEntries(t, re) {
			if strings.HasPrefix(name, "word/header") && bytes.Contains(data, []byte("source header")) {
				headers++
			}
		}
		even := hasWarning(issues, "even pages")
		if mode == docx.KeepSourceSections {
			if headers != 1 {
				t.Errorf("KeepSource: %d copies of the source header, want 1", headers)
			}
			if !even {
				t.Errorf("KeepSource: no even-page warning in %v", issues)
			}
			if got := re.LastSection().Header(docx.HeaderDefault); got == nil || got.Text() != "source header\n" {
				t.Errorf("KeepSource: last section's header %v", got)
			}
		} else {
			if headers != 0 || even {
				t.Errorf("UseTarget: %d source headers, even warning %v", headers, even)
			}
		}
		checkMergedIDs(t, re)
	}
}

// ── sample documents ─────────────────────────────────────────────────────────

// mergeSampleDoc builds one of a clash pair for append tests: both variants
// define Heading1 and an "Accent" style in their own colour, a numbered
// list, a bookmark "Results" with an internal link, a PAGEREF and a REF
// field pointing at it, a footnote and an endnote, an image of their own and
// one both share, and two sections (the first with a first-page header) with
// headers and a page-number footer. Variant "b" also shows even-page
// headers.
func mergeSampleDoc(t *testing.T, variant, color string, shade uint8) *docx.Document {
	t.Helper()
	d := docx.New()
	even := variant == "b"
	if even {
		d.SetEvenAndOddHeaders(true)
	}
	st := d.Styles()
	h1 := st.EnsureBuiltin(docx.StyleHeading1)
	h1.Font().SetColor(color)
	acc := st.AddParagraphStyle("Accent", "Accent", docx.StyleOptions{})
	acc.Font().SetColor(color)
	acc.Font().SetBold(docx.On())

	b := d.Body()
	title := b.AddParagraph()
	title.Format().SetStyle(h1.ID())
	title.AddRun("Results of " + variant)
	if _, err := title.AddBookmark("Results"); err != nil {
		t.Fatal(err)
	}
	p := b.AddParagraph()
	p.Format().SetStyle("Accent")
	p.AddRun("Accent paragraph of " + variant + ".")
	p.AddFootnote("Footnote of " + variant + ".")
	p.AddEndnote("Endnote of " + variant + ".")
	l := d.CreateList(docx.ListOptions{Style: docx.ListDecimal})
	for _, it := range []string{"first", "second", "third"} {
		q := b.AddParagraph()
		q.AddRun(variant + " item " + it)
		q.SetList(l, 0)
	}
	for _, s := range []uint8{shade, 0x80} {
		if _, err := b.AddParagraph().AddRun("").AddImage(bytes.NewReader(pngBytes(t, 24, 12, s)), docx.ImageOptions{AltText: "picture " + variant}); err != nil {
			t.Fatal(err)
		}
	}
	link, err := b.AddParagraph().AddInternalLink("Results", docx.HyperlinkOptions{})
	if err != nil {
		t.Fatal(err)
	}
	link.AddRun("Back to the results of " + variant)
	ref := b.AddParagraph()
	ref.AddRun("The results of " + variant + " are on page ")
	ref.AddField(`PAGEREF Results \h`, "1")
	ref.AddRun(", under ")
	ref.AddField(`REF Results \h`, "Results of "+variant)
	ref.AddRun(".")

	end1 := b.AddParagraph()
	end1.AddRun("End of section 1 of " + variant + ".")
	sec1 := end1.AddSectionBreak()
	sec1.EnableTitlePage(true)
	sec1.SetHeader(docx.HeaderFirst).SetText(variant + ": first-page header")
	sec1.SetHeader(docx.HeaderDefault).SetText(variant + ": header of section 1")
	if even {
		sec1.SetHeader(docx.HeaderEven).SetText(variant + ": even-page header of section 1")
	}

	b.AddParagraph().AddRun("Section 2 of " + variant + ".")
	tbl := b.AddTable(2, 2, docx.TableOptions{})
	i := 0
	for row := range tbl.Rows() {
		for cell := range row.Cells() {
			i++
			cell.SetText(variant + " cell " + strconv.Itoa(i))
		}
	}
	b.AddParagraph().AddRun("Last paragraph of " + variant + ".")
	last := d.LastSection()
	last.SetHeader(docx.HeaderDefault).SetText(variant + ": header of section 2")
	last.SetFooter(docx.FooterDefault).AddParagraph().AddPageNumber()
	return d
}

// appendValidationDoc is the generated append document (P3c.11): sample
// "a", with sample "b" appended keeping its sections (headers, first-page
// and even-page headers, page break), then again flowing into a's last
// section with its styles renamed (bookmarks clash twice), then a inserted
// into itself after its title.
func appendValidationDoc(t *testing.T) *docx.Document {
	t.Helper()
	d := mergeSampleDoc(t, "a", "C00000", 0x20)
	src := mergeSampleDoc(t, "b", "0070C0", 0xE0)
	if _, err := d.AppendDocument(src, docx.AppendOptions{Sections: docx.KeepSourceSections, PageBreakBefore: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.AppendDocument(src, docx.AppendOptions{StyleConflict: docx.RenameSourceStyles, PageBreakBefore: true}); err != nil {
		t.Fatal(err)
	}
	var first *docx.Paragraph
	for p := range d.Body().Paragraphs() {
		first = p
		break
	}
	if _, err := d.Body().InsertDocument(first, d, docx.AppendOptions{}); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestAppendValidationDoc(t *testing.T) {
	d := appendValidationDoc(t)
	if dir := os.Getenv("DOCX_APPEND_DIR"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, "gen-append.docx"), saveBytes(t, d), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	re := reopen(t, d)
	checkMergedIDs(t, re)
	n := 0
	for range re.Bookmarks() {
		n++
	}
	if n < 4 {
		t.Errorf("%d bookmarks, want at least 4", n)
	}
}

// TestWriteMergeFixtures writes the docx-go-made merge fixtures
// (testdata/fixtures/merge/gen-clash-*.docx) to the directory named by
// DOCX_MERGE_FIXTURES_DIR. The Word-made ones come from
// scripts/make-merge-fixtures.ps1.
func TestWriteMergeFixtures(t *testing.T) {
	dir := os.Getenv("DOCX_MERGE_FIXTURES_DIR")
	if dir == "" {
		t.Skip("DOCX_MERGE_FIXTURES_DIR not set")
	}
	for name, d := range map[string]*docx.Document{
		"gen-clash-a.docx": mergeSampleDoc(t, "a", "C00000", 0x20),
		"gen-clash-b.docx": mergeSampleDoc(t, "b", "0070C0", 0xE0),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), saveBytes(t, d), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// ── fixture pairs ────────────────────────────────────────────────────────────

// Word-made fixtures appended to each other in both section modes and both
// style rules, and written to DOCX_APPEND_DIR (when set) for a validator and
// Word check.
func TestAppendDocument_FixturePairs(t *testing.T) {
	dir := os.Getenv("DOCX_APPEND_DIR")
	pairs := []struct{ dst, src string }{
		{"word/heading_styles.docx", "poi/ComplexNumberedLists.docx"},
		{"poi/NumberingWOverrides.docx", "poi/Numbering.docx"},
		{"word/template_header_footer.docx", "poi/DiffFirstPageHeadFoot.docx"},
		{"word/template_images.docx", "python-docx/having-images.docx"},
		{"poi/FieldCodes.docx", "poi/FieldCodes.docx"},
		{"word/template_rich.docx", "word/template_sections.docx"},
	}
	if matches, _ := filepath.Glob("../testdata/fixtures/merge/*.docx"); len(matches) > 1 {
		for i := 0; i+1 < len(matches); i++ {
			pairs = append(pairs, struct{ dst, src string }{
				"merge/" + filepath.Base(matches[i]), "merge/" + filepath.Base(matches[i+1]),
			})
		}
	}
	for _, pr := range pairs {
		for _, opts := range []docx.AppendOptions{
			{StyleConflict: docx.KeepTargetStyles, Sections: docx.UseTargetSections, PageBreakBefore: false},
			{StyleConflict: docx.RenameSourceStyles, Sections: docx.KeepSourceSections, PageBreakBefore: true},
		} {
			mode := "use"
			if opts.Sections == docx.KeepSourceSections {
				mode = "keep"
			}
			name := "append-" + mode + "-" + strings.TrimSuffix(filepath.Base(pr.src), ".docx") +
				"-to-" + strings.TrimSuffix(filepath.Base(pr.dst), ".docx") + ".docx"
			t.Run(name, func(t *testing.T) {
				dst := openFile(t, "../testdata/fixtures/"+pr.dst)
				src := openFile(t, "../testdata/fixtures/"+pr.src)
				if pr.src == pr.dst {
					src = dst
				}
				dstText, srcText := dst.Text(), src.Text()
				if _, err := dst.AppendDocument(src, opts); err != nil {
					t.Fatal(err)
				}
				data := saveBytes(t, dst)
				re, err := docx.OpenBytes(data)
				if err != nil {
					t.Fatal(err)
				}
				got := re.Text()
				if !strings.HasPrefix(got, dstText) || !strings.Contains(got[len(dstText):], strings.TrimSpace(srcText)) {
					t.Error("merged text does not hold both texts in order")
				}
				checkMergedIDs(t, re)
				if dir != "" {
					if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
						t.Fatal(err)
					}
				}
			})
		}
	}
}
