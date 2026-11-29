package docx_test

import (
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/docx"
)

// Removing a comment also removes its entries in the Word 2012+ comment
// parts (commentsExtended, commentsIds, commentsExtensible), which would
// otherwise point at a paragraph that no longer exists.

const (
	relCommentsEx  = `http://schemas.microsoft.com/office/2011/relationships/commentsExtended`
	relCommentsIDs = `http://schemas.microsoft.com/office/2016/09/relationships/commentsIds`
	relCommentsExt = `http://schemas.microsoft.com/office/2018/08/relationships/commentsExtensible`

	cxNS = pathsWNS + ` xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml"`

	// Comment 5 has two paragraphs; its entries are keyed by the last one's
	// paraId. Comment 6 is a reply to 5, comment 7 stands alone.
	cxComments = `<w:comments ` + cxNS + `>` +
		`<w:comment w:id="5" w:author="A"><w:p w14:paraId="0000AAAA"><w:r><w:t>five a</w:t></w:r></w:p>` +
		`<w:p w14:paraId="00000A05"><w:r><w:t>five b</w:t></w:r></w:p></w:comment>` +
		`<w:comment w:id="6" w:author="B"><w:p w14:paraId="00000A06"><w:r><w:t>six</w:t></w:r></w:p></w:comment>` +
		`<w:comment w:id="7" w:author="C"><w:p w14:paraId="00000A07"><w:r><w:t>seven</w:t></w:r></w:p></w:comment>` +
		`</w:comments>`

	cxEx5     = `<w15:commentEx w15:paraId="00000a05" w15:done="0"/>`
	cxEx6     = `<w15:commentEx w15:paraId="00000A06" w15:paraIdParent="00000A05" w15:done="0"/>`
	cxEx6Free = `<w15:commentEx w15:paraId="00000A06" w15:done="0"/>`
	cxEx7     = `<w15:commentEx w15:paraId="00000A07" w15:done="1"/>`
	cxExHead  = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\r\n" +
		`<w15:commentsEx xmlns:w15="http://schemas.microsoft.com/office/word/2012/wordml">`
	cxExTail = `</w15:commentsEx>`

	cxID5    = `<w16cid:commentId w16cid:paraId="00000A05" w16cid:durableId="11111111"/>`
	cxID6    = `<w16cid:commentId w16cid:paraId="00000A06" w16cid:durableId="22222222"/>`
	cxID7    = `<w16cid:commentId w16cid:paraId="00000A07" w16cid:durableId="33333333"/>`
	cxIDHead = `<w16cid:commentsIds xmlns:w16cid="http://schemas.microsoft.com/office/word/2016/wordml/cid">`
	cxIDTail = `</w16cid:commentsIds>`

	cxExt5    = `<w16cex:commentExtensible w16cex:durableId="11111111" w16cex:dateUtc="2026-01-01T00:00:00Z"/>`
	cxExt6    = `<w16cex:commentExtensible w16cex:durableId="22222222" w16cex:dateUtc="2026-01-02T00:00:00Z"></w16cex:commentExtensible>`
	cxExt7    = `<w16cex:commentExtensible w16cex:durableId="33333333" w16cex:dateUtc="2026-01-03T00:00:00Z"/>`
	cxExtHead = `<w16cex:commentsExtensible xmlns:w16cex="http://schemas.microsoft.com/office/word/2018/wordml/cex">`
	cxExtTail = `</w16cex:commentsExtensible>`

	// The parts sit under names Word does not use, and one target differs in
	// case from the stored name: they must be found through the
	// relationships.
	cxExPath  = "word/ext/cex.xml"
	cxIDPath  = "word/ext/cids.xml"
	cxExtPath = "word/ext/cext.xml"
)

func commentRef(id string) string {
	return `<w:commentRangeStart w:id="` + id + `"/><w:r><w:t>t` + id + `</w:t></w:r><w:commentRangeEnd w:id="` + id + `"/>` +
		`<w:r><w:commentReference w:id="` + id + `"/></w:r>`
}

func cxDoc(t *testing.T, body string) *docx.Document {
	t.Helper()
	data := zipFiles(t, map[string]string{
		"[Content_Types].xml": contentTypes,
		"_rels/.rels":         rels(rel("rId1", relDoc, "word/document.xml")),
		"word/_rels/document.xml.rels": rels(
			rel("rId1", relComments, "comments.xml"),
			rel("rId2", relCommentsEx, "Ext/CEx.xml"),
			rel("rId3", relCommentsIDs, "ext/cids.xml"),
			rel("rId4", relCommentsExt, "/word/ext/cext.xml")),
		"word/document.xml": `<w:document ` + cxNS + `><w:body>` + body + `<w:sectPr/></w:body></w:document>`,
		"word/comments.xml": cxComments,
		cxExPath:            cxExHead + cxEx5 + "\n" + cxEx6 + "\n" + cxEx7 + cxExTail,
		cxIDPath:            cxIDHead + cxID5 + cxID6 + cxID7 + cxIDTail,
		cxExtPath:           cxExtHead + cxExt5 + cxExt6 + cxExt7 + cxExtTail,
	})
	d, err := docx.OpenBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func checkPart(t *testing.T, parts map[string][]byte, name, want string) {
	t.Helper()
	if got := string(parts[name]); got != want {
		t.Errorf("%s:\n got %s\nwant %s", name, got, want)
	}
}

func TestCommentsExt_RemovedCommentLeavesNoEntries(t *testing.T) {
	// The reply (6) is anchored in its own paragraph, so it survives the
	// removal of its parent and becomes a top-level comment.
	d := cxDoc(t, `<w:p>`+commentRef("5")+`</w:p><w:p>`+commentRef("6")+`</w:p><w:p>`+commentRef("7")+`</w:p>`)
	if err := nthParagraph(d, 0).Remove(); err != nil {
		t.Fatal(err)
	}
	parts := savedParts(t, d)
	if c := string(parts["word/comments.xml"]); strings.Contains(c, "five") || !strings.Contains(c, "six") {
		t.Fatalf("comments.xml after removal:\n%s", c)
	}
	checkPart(t, parts, cxExPath, cxExHead+"\n"+cxEx6Free+"\n"+cxEx7+cxExTail)
	checkPart(t, parts, cxIDPath, cxIDHead+cxID6+cxID7+cxIDTail)
	checkPart(t, parts, cxExtPath, cxExtHead+cxExt6+cxExt7+cxExtTail)
}

func TestCommentsExt_RemovedThreadLeavesNoEntries(t *testing.T) {
	// Parent and reply anchored together, as Word writes them: both go.
	d := cxDoc(t, `<w:p>`+commentRef("5")+commentRef("6")+`</w:p><w:p>`+commentRef("7")+`</w:p>`)
	if err := nthParagraph(d, 0).Remove(); err != nil {
		t.Fatal(err)
	}
	parts := savedParts(t, d)
	checkPart(t, parts, cxExPath, cxExHead+"\n\n"+cxEx7+cxExTail)
	checkPart(t, parts, cxIDPath, cxIDHead+cxID7+cxIDTail)
	checkPart(t, parts, cxExtPath, cxExtHead+cxExt7+cxExtTail)
}

func TestCommentsExt_UntouchedWhenCommentStays(t *testing.T) {
	// Removing a paragraph without comments changes none of the parts.
	d := cxDoc(t, `<w:p><w:r><w:t>plain</w:t></w:r></w:p><w:p>`+commentRef("5")+commentRef("6")+commentRef("7")+`</w:p>`)
	if err := nthParagraph(d, 0).Remove(); err != nil {
		t.Fatal(err)
	}
	parts := savedParts(t, d)
	checkPart(t, parts, "word/comments.xml", cxComments)
	checkPart(t, parts, cxExPath, cxExHead+cxEx5+"\n"+cxEx6+"\n"+cxEx7+cxExTail)
	checkPart(t, parts, cxIDPath, cxIDHead+cxID5+cxID6+cxID7+cxIDTail)
	checkPart(t, parts, cxExtPath, cxExtHead+cxExt5+cxExt6+cxExt7+cxExtTail)
}
