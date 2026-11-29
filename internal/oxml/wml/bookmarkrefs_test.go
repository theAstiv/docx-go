package wml_test

import (
	"sort"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// field builds a complex field whose instruction is split across runs at
// each "|".
func field(instr string) string {
	var b strings.Builder
	b.WriteString(`<w:r><w:fldChar w:fldCharType="begin"/></w:r>`)
	for _, piece := range strings.Split(instr, "|") {
		b.WriteString(`<w:r><w:instrText xml:space="preserve">` + piece + `</w:instrText></w:r>`)
	}
	b.WriteString(`<w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>x</w:t></w:r>`)
	b.WriteString(`<w:r><w:fldChar w:fldCharType="end"/></w:r>`)
	return b.String()
}

func simple(instr string) string {
	return `<w:fldSimple w:instr="` + instr + `"><w:r><w:t>x</w:t></w:r></w:fldSimple>`
}

func refNames(t *testing.T, inner string) string {
	t.Helper()
	got := wml.ReferencedBookmarks(bodyFrom(t, inner).Children)
	names := make([]string, 0, len(got))
	for n := range got {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

func TestReferencedBookmarks(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"internal link", `<w:p><w:hyperlink w:anchor="Tgt"><w:r><w:t>a</w:t></w:r></w:hyperlink></w:p>`, "tgt"},
		{"REF", `<w:p>` + field(` REF tgt \h `) + `</w:p>`, "tgt"},
		{"REF split across runs", `<w:p>` + field(` PAGE|REF t|gt \h `) + `</w:p>`, "tgt"},
		{"REF switch before the name", `<w:p>` + field(` REF \h tgt `) + `</w:p>`, "tgt"},
		{"REF switches with argument", `<w:p>` + field(` REF \d "-" \* MERGEFORMAT tgt`) + `</w:p>`, "tgt"},
		{"REF quoted name", `<w:p>` + field(` REF "tgt" \h`) + `</w:p>`, "tgt"},
		{"lower-case field name", `<w:p>` + simple(` pageref tgt \h `) + `</w:p>`, "tgt"},
		{"NOTEREF", `<w:p>` + simple(` NOTEREF \f \h _Ref1 `) + `</w:p>`, "_ref1"},
		{"bare bookmark field", `<w:p>` + field(` _Ref123 \h `) + `</w:p>`, "_ref123"},
		{"bare bookmark, no switches", `<w:p>` + simple(`tgt`) + `</w:p>`, "tgt"},
		{"HYPERLINK \\l", `<w:p>` + field(` HYPERLINK \l "_Toc5" \h `) + `</w:p>`, "_toc5"},
		{"HYPERLINK \\l unquoted, after \\o", `<w:p>` + field(` HYPERLINK \o "tip \"q\"" \l tgt`) + `</w:p>`, "tgt"},
		{"HYPERLINK to another file", `<w:p>` + field(` HYPERLINK "other.docx" \l "tgt"`) + `</w:p>`, ""},
		{"HYPERLINK url only", `<w:p>` + field(` HYPERLINK "https://example.com/" `) + `</w:p>`, ""},
		{"other fields are not bookmarks", `<w:p>` + field(` PAGE `) + field(` NUMPAGES \* Arabic`) +
			field(` TOC \o "1-3" \h \z \u `) + field(` = 1 + 2 `) + simple(` MERGEFIELD tgt `) + `</w:p>`, ""},
		{"nested field inside an IF", `<w:p>` +
			`<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> IF </w:instrText></w:r>` +
			field(` REF a `) +
			`<w:r><w:instrText xml:space="preserve"> = 1 "y" "n" </w:instrText></w:r>` +
			`<w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`, "a"},
		{"two fields in one paragraph", `<w:p>` + field(` REF a `) + field(` PAGEREF b `) + `</w:p>`, "a,b"},
		{"field across paragraphs", `<w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r>` +
			`<w:r><w:instrText xml:space="preserve"> REF </w:instrText></w:r></w:p>` +
			`<w:p><w:r><w:instrText xml:space="preserve">tgt</w:instrText></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`, "tgt"},
		{"field in a content control", `<w:sdt><w:sdtContent><w:p>` + field(` REF \h Tgt `) + `</w:p></w:sdtContent></w:sdt>`, "tgt"},
		{"raw hyperlink", `<w:sdt><w:sdtContent><w:p><w:hyperlink w:anchor="TGT"/></w:p></w:sdtContent></w:sdt>`, "tgt"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := refNames(t, c.in); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestFoldBookmarkName(t *testing.T) {
	if wml.FoldBookmarkName("_Toc12AB") != wml.FoldBookmarkName("_toc12ab") {
		t.Error("bookmark names must compare case-insensitively")
	}
}
