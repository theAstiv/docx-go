package parts

import (
	"encoding/xml"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
)

const cxTestNS = `xmlns:w="` + ns.W + `" xmlns:w14="` + ns.W14 + `" xmlns:w15="` + ns.W15 + `"`

// A paraId a kept comment also uses is not reported: an entry keyed by it
// may be the kept comment's.
func TestCommentParaIDs_SharedParaIDKept(t *testing.T) {
	data := []byte(`<w:comments ` + cxTestNS + `>` +
		`<w:comment w:id="1"><w:p w14:paraId="0A"/><w:tbl><w:tr><w:tc><w:p w14:paraId=" 0b "/></w:tc></w:tr></w:tbl><w:p w14:paraId="0C"/></w:comment>` +
		`<w:comment w:id="2"><w:p w14:paraId="0c"/></w:comment>` +
		`</w:comments>`)
	got, err := commentParaIDs(data, map[int64]bool{1: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got["0a"] || !got["0b"] {
		t.Errorf("commentParaIDs = %v, want {0a, 0b}", got)
	}
}

func TestRootChildEdits_Attribute(t *testing.T) {
	parent := ns.Qn("w15:paraIdParent")
	for _, tc := range []struct{ name, in, want string }{
		{"cut", `<w15:commentEx w15:paraId="1" w15:paraIdParent="2"/>`, `<w15:commentEx w15:paraId="1"/>`},
		{"single quotes, spaces", `<w15:commentEx  w15:paraIdParent = '2' w15:done="0"></w15:commentEx>`, `<w15:commentEx w15:done="0"></w15:commentEx>`},
		{"look-alike in a value", `<w15:commentEx w15:x="a paraIdParent='3'" w15:paraIdParent="2"/>`, `<w15:commentEx w15:x="a paraIdParent='3'" w15:paraIdParent="2"/>`},
		{"other namespace", `<w15:commentEx w14:paraIdParent="2"/>`, `<w15:commentEx w14:paraIdParent="2"/>`},
	} {
		data := []byte(`<w15:commentsEx ` + cxTestNS + `>` + tc.in + `</w15:commentsEx>`)
		cuts, err := rootChildEdits(data, func(xml.StartElement) (bool, xml.Name) { return false, parent })
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		want := `<w15:commentsEx ` + cxTestNS + `>` + tc.want + `</w15:commentsEx>`
		if got := string(splice(data, cuts)); got != want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, want)
		}
	}
}
