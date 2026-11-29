package parts

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"

	"github.com/theAstiv/docx-go/internal/opc"
	"github.com/theAstiv/docx-go/internal/oxml/ns"
)

// Word 2012+ keeps data about each comment outside word/comments.xml
// ([MS-DOCX] 2.3.4, 2.3.6, 2.3.7, 2.5.3):
//
//   - commentsExtended: w15:commentEx, keyed by w15:paraId (the w14:paraId
//     of the comment's last paragraph); w15:paraIdParent makes it a reply
//     to the comment with that paraId; w15:done marks it resolved.
//   - commentsIds: w16cid:commentId, keyed by w16cid:paraId, giving the
//     comment's w16cid:durableId.
//   - commentsExtensible: w16cex:commentExtensible, keyed by
//     w16cex:durableId.
//
// These parts stay bytes like the comments part. When comments are
// removed, their entries are cut out and the rest of each part is kept as
// it was.

// commentParaIDs returns the w14:paraId values (lower case) of the
// paragraphs of the comments in data whose w:id is in ids, less any value a
// kept comment's paragraph also uses: an entry keyed by a shared paraId may
// belong to the kept comment.
func commentParaIDs(data []byte, ids map[int64]bool) (map[string]bool, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	gone, kept := map[string]bool{}, map[string]bool{}
	var cur map[string]bool
	depth := 0
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch {
			case depth == 2 && t.Name == ns.Qn("w:comment"):
				cur = kept
				if id, ok := noteID(t.Attr); ok && ids[id] {
					cur = gone
				}
			case depth > 2 && cur != nil && t.Name == ns.Qn("w:p"):
				if v, ok := hexAttr(t.Attr, ns.Qn("w14:paraId")); ok {
					cur[v] = true
				}
			}
		case xml.EndElement:
			if depth == 2 {
				cur = nil
			}
			depth--
		}
	}
	for v := range kept {
		delete(gone, v)
	}
	return gone, nil
}

// hexAttr returns the value of attribute name, trimmed and in lower case
// (ST_LongHexNumber compares without regard to case), and whether it is
// present and not empty.
func hexAttr(attrs []xml.Attr, name xml.Name) (string, bool) {
	for _, a := range attrs {
		if a.Name == name {
			v := strings.ToLower(strings.TrimSpace(a.Value))
			return v, v != ""
		}
	}
	return "", false
}

// removeCommentExtras cuts the commentsExtended, commentsIds and
// commentsExtensible entries of removed comments, given the paraIds of
// their paragraphs. Each part is found through the main document's
// relationships; a missing or malformed part is left alone.
//
// A reply whose parent is removed but which is itself still referenced
// stays: deleting its w:comment would leave a dangling commentReference.
// Its w15:paraIdParent is cut, so it becomes a top-level comment: MS-DOCX
// has paraIdParent name the paraId of another commentEx, and none is left.
// Replies Word writes are anchored where their parent is, so they are
// usually removed with it.
func (p *Package) removeCommentExtras(paraIDs map[string]bool) {
	paraID, parent := ns.Qn("w15:paraId"), ns.Qn("w15:paraIdParent")
	p.editDocRelPart(opc.RelTypeCommentsExtended, func(t xml.StartElement) (bool, xml.Name) {
		if t.Name != ns.Qn("w15:commentEx") {
			return false, xml.Name{}
		}
		if v, ok := hexAttr(t.Attr, paraID); ok && paraIDs[v] {
			return true, xml.Name{}
		}
		if v, ok := hexAttr(t.Attr, parent); ok && paraIDs[v] {
			return false, parent
		}
		return false, xml.Name{}
	})

	// The durable ids of the removed entries, less any a kept entry also
	// has, key the commentsExtensible entries.
	gone, kept := map[string]bool{}, map[string]bool{}
	cidPara, cidDurable := ns.Qn("w16cid:paraId"), ns.Qn("w16cid:durableId")
	read := p.editDocRelPart(opc.RelTypeCommentsIDs, func(t xml.StartElement) (bool, xml.Name) {
		if t.Name != ns.Qn("w16cid:commentId") {
			return false, xml.Name{}
		}
		v, ok := hexAttr(t.Attr, cidPara)
		drop := ok && paraIDs[v]
		if id, ok := hexAttr(t.Attr, cidDurable); ok {
			if drop {
				gone[id] = true
			} else {
				kept[id] = true
			}
		}
		return drop, xml.Name{}
	})
	for id := range kept {
		delete(gone, id)
	}
	// A malformed commentsIds part may hide kept entries past the error.
	if !read || len(gone) == 0 {
		return
	}
	cexDurable := ns.Qn("w16cex:durableId")
	p.editDocRelPart(opc.RelTypeCommentsExtensible, func(t xml.StartElement) (bool, xml.Name) {
		if t.Name != ns.Qn("w16cex:commentExtensible") {
			return false, xml.Name{}
		}
		v, ok := hexAttr(t.Attr, cexDurable)
		return ok && gone[v], xml.Name{}
	})
}

// editDocRelPart applies rootChildEdits with edit to the part of type
// relType the main document names, and stores the result if anything was
// cut. It does nothing when the part is missing or not well-formed, and
// reports whether the part was there and read to the end. edit is called
// for every child of the root even when nothing is cut.
func (p *Package) editDocRelPart(relType string, edit func(xml.StartElement) (bool, xml.Name)) bool {
	path := p.docRelPath(relType)
	if path == "" {
		return false
	}
	data := p.pkg.Part(path)
	cuts, err := rootChildEdits(data, edit)
	if err != nil {
		return false
	}
	if len(cuts) > 0 {
		p.pkg.SetPart(path, splice(data, cuts))
	}
	return true
}
