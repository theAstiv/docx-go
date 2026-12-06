package wml_test

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

func TestRenameFieldBookmark(t *testing.T) {
	names := map[string]string{"intro": "intro_2", "_ref1": "_Ref1_2"}
	for _, tc := range []struct{ in, want string }{
		{` REF intro \h `, ` REF intro_2 \h `},
		{` REF Intro \h `, ` REF intro_2 \h `}, // names compare ignoring case
		{`PAGEREF "intro" \h`, `PAGEREF "intro_2" \h`},
		{`PAGEREF “intro” \h`, `PAGEREF “intro_2” \h`},
		{` NOTEREF _Ref1 \f \h `, ` NOTEREF _Ref1_2 \f \h `},
		{` REF \d "-" intro `, ` REF \d "-" intro_2 `}, // \d takes an argument
		{` HYPERLINK \l "intro" `, ` HYPERLINK \l "intro_2" `},
		{` intro \h `, ` intro_2 \h `}, // a bare name reads as REF
		// Not a reference to the bookmark: unchanged.
		{` HYPERLINK "https://example.com/" \l "intro" `, ` HYPERLINK "https://example.com/" \l "intro" `},
		{` SEQ intro \* ARABIC `, ` SEQ intro \* ARABIC `},
		{` REF other \h `, ` REF other \h `},
		{` PAGE `, ` PAGE `},
		{``, ``},
	} {
		if got := wml.RenameFieldBookmark(tc.in, names); got != tc.want {
			t.Errorf("RenameFieldBookmark(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// BookmarkNames renames bookmarks and every reference to them in the copy;
// RenumberBookmarks gives starts and ends fresh, paired annotation ids.
func TestCloneWith_Bookmarks(t *testing.T) {
	src := `<w:p><w:bookmarkStart w:id="3" w:name="Intro"/><w:r><w:t>x</w:t></w:r><w:bookmarkEnd w:id="3"/>` +
		`<w:bookmarkStart w:id="4" w:name="Keep"/><w:bookmarkEnd w:id="4"/></w:p>` +
		`<w:p><w:hyperlink w:anchor="INTRO"><w:r><w:t>link</w:t></w:r></w:hyperlink>` +
		`<w:fldSimple w:instr=" REF Intro \h "><w:r><w:t>x</w:t></w:r></w:fldSimple>` +
		`<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> PAGEREF intro \h </w:instrText></w:r>` +
		`<w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>1</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>` +
		`<w:sdt><w:sdtContent><w:p><w:bookmarkStart w:id="9" w:name="intro"/><w:bookmarkEnd w:id="9"/></w:p></w:sdtContent></w:sdt>`
	blocks := bodyChildren(t, src)
	scan := &wml.IDScan{Annotations: []int64{0, 3, 4, 9, 20}}
	rev := wml.NewRevisionIDs(scan)
	fx := &wml.CloneFixup{
		Revisions:         func() *wml.RevisionIDs { return rev },
		RenumberBookmarks: true,
		BookmarkNames:     map[string]string{"intro": "Intro_2"},
	}
	out := localXML(t, cloneAll(t, blocks, fx))
	for _, want := range []string{
		`<bookmarkStart id="21" name="Intro_2">`, `<bookmarkEnd id="21">`,
		`<bookmarkStart id="22" name="Keep">`, `<bookmarkEnd id="22">`,
		`anchor="Intro_2"`, `instr=" REF Intro_2 \h "`, `> PAGEREF Intro_2 \h <`,
		`<bookmarkStart id="23" name="Intro_2">`, `<bookmarkEnd id="23">`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("copy lacks %s:\n%s", want, out)
		}
	}
	if strings.Contains(out, `"Intro"`) || strings.Contains(out, "INTRO") || strings.Contains(out, " intro ") {
		t.Errorf("an old name survived:\n%s", out)
	}

	// Without the options nothing changes.
	plain := localXML(t, cloneAll(t, blocks, &wml.CloneFixup{}))
	if !strings.Contains(plain, `<bookmarkStart id="3" name="Intro">`) || !strings.Contains(plain, `anchor="INTRO"`) {
		t.Errorf("a plain copy changed bookmarks:\n%s", plain)
	}
}

// An instruction Word split across w:instrText elements is read as a whole:
// the bookmark of a split PAGEREF is renamed, a MERGEFIELD argument that
// matches a renamed bookmark is not, and nested fields keep their own
// instructions.
func TestCloneWith_BookmarksSplitInstr(t *testing.T) {
	field := func(pieces ...string) string {
		s := `<w:r><w:fldChar w:fldCharType="begin"/></w:r>`
		for _, p := range pieces {
			s += `<w:r><w:instrText xml:space="preserve">` + p + `</w:instrText></w:r>`
		}
		return s + `<w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>x</w:t></w:r>` +
			`<w:r><w:fldChar w:fldCharType="end"/></w:r>`
	}
	src := `<w:p>` + field(" MERGEFIELD ", "Intro", " ") + `</w:p>` +
		`<w:p>` + field(" PAGEREF ", "Intro", ` \h `) + `</w:p>` +
		`<w:p>` + field(" Intro ") + `</w:p>` +
		// An IF whose condition holds a nested REF: the nested field's
		// instruction is read on its own.
		`<w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> IF </w:instrText></w:r>` +
		field(" REF ", "Intro") +
		`<w:r><w:instrText xml:space="preserve"> = "Intro" "a" "b" </w:instrText></w:r>` +
		`<w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`
	blocks := bodyChildren(t, src)
	fx := &wml.CloneFixup{BookmarkNames: map[string]string{"intro": "Intro_2"}}
	out := localXML(t, cloneAll(t, blocks, fx))
	want := []string{
		`<instrText space="preserve"> MERGEFIELD </instrText></r><r><instrText space="preserve">Intro</instrText>`,
		`<instrText space="preserve"> PAGEREF </instrText></r><r><instrText space="preserve">Intro_2</instrText>`,
		`<instrText space="preserve"> Intro_2 </instrText>`,
		`<instrText space="preserve"> REF </instrText></r><r><instrText space="preserve">Intro_2</instrText>`,
		`<instrText space="preserve"> = "Intro" "a" "b" </instrText>`,
	}
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("copy lacks %s:\n%s", w, out)
		}
	}
}

// localXML rewrites encoder output with local names only and without
// namespace declarations, for readable comparisons.
func localXML(t *testing.T, data []byte) string {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(data))
	var b strings.Builder
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return b.String()
		}
		if err != nil {
			t.Fatal(err)
		}
		switch x := tok.(type) {
		case xml.StartElement:
			b.WriteString("<" + x.Name.Local)
			for _, a := range x.Attr {
				if a.Name.Space == "xmlns" || a.Name.Local == "xmlns" {
					continue
				}
				b.WriteString(" " + a.Name.Local + `="` + a.Value + `"`)
			}
			b.WriteString(">")
		case xml.EndElement:
			b.WriteString("</" + x.Name.Local + ">")
		case xml.CharData:
			b.Write(x)
		}
	}
}
