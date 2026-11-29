package wml

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
)

// Annotation ids: ECMA-376 Part 1 §17.13 gives comments, bookmarks and
// tracked changes one kind of identifier (w:id, "a unique identifier for an
// annotation within a WordprocessingML document"). Copies of tracked
// changes get fresh ids from this whole space, not only from the other
// revisions, so they collide with nothing.

// revisionNames are the tracked-change elements whose w:id a copy must
// renumber: run-level and property-level insertions, deletions and moves,
// property changes, cell revisions, and the move and custom-XML range marks
// (a range end shares its start's id, so both map to the same fresh id).
var revisionNames = map[xml.Name]bool{
	ns.Qn("w:ins"):                         true,
	ns.Qn("w:del"):                         true,
	ns.Qn("w:moveFrom"):                    true,
	ns.Qn("w:moveTo"):                      true,
	ns.Qn("w:rPrChange"):                   true,
	ns.Qn("w:pPrChange"):                   true,
	ns.Qn("w:sectPrChange"):                true,
	ns.Qn("w:tblPrChange"):                 true,
	ns.Qn("w:tblPrExChange"):               true,
	ns.Qn("w:tblGridChange"):               true,
	ns.Qn("w:trPrChange"):                  true,
	ns.Qn("w:tcPrChange"):                  true,
	ns.Qn("w:numberingChange"):             true,
	ns.Qn("w:cellIns"):                     true,
	ns.Qn("w:cellDel"):                     true,
	ns.Qn("w:cellMerge"):                   true,
	ns.Qn("w:moveFromRangeStart"):          true,
	ns.Qn("w:moveFromRangeEnd"):            true,
	ns.Qn("w:moveToRangeStart"):            true,
	ns.Qn("w:moveToRangeEnd"):              true,
	ns.Qn("w:customXmlInsRangeStart"):      true,
	ns.Qn("w:customXmlInsRangeEnd"):        true,
	ns.Qn("w:customXmlDelRangeStart"):      true,
	ns.Qn("w:customXmlDelRangeEnd"):        true,
	ns.Qn("w:customXmlMoveFromRangeStart"): true,
	ns.Qn("w:customXmlMoveFromRangeEnd"):   true,
	ns.Qn("w:customXmlMoveToRangeStart"):   true,
	ns.Qn("w:customXmlMoveToRangeEnd"):     true,
}

// isAnnotation reports whether name's w:id is an annotation id: the
// revisions, bookmarks, comment anchors and references, and the comments
// themselves (in the comments part).
func isAnnotation(name xml.Name) bool {
	if revisionNames[name] {
		return true
	}
	switch name {
	case ns.Qn("w:bookmarkStart"), ns.Qn("w:bookmarkEnd"),
		ns.Qn("w:commentRangeStart"), ns.Qn("w:commentRangeEnd"),
		ns.Qn("w:commentReference"), ns.Qn("w:comment"):
		return true
	}
	return false
}

// isMoveRangeStart reports whether name is a move range start, the element
// that carries the move's w:name.
func isMoveRangeStart(name xml.Name) bool {
	return name == ns.Qn("w:moveFromRangeStart") || name == ns.Qn("w:moveToRangeStart")
}

// ScanAnnotations adds to s the annotation ids and move names in blocks,
// wherever they are, property elements included (w:pPrChange, the paragraph
// mark's w:ins, w:trPr, w:tcPr), which ScanBlocks does not walk. It reads
// the blocks' marshalled form, so it costs a save of the content; callers
// run it once, and only when a copy holds a tracked change.
func ScanAnnotations(blocks []BlockElement, s *IDScan) error {
	var buf bytes.Buffer
	enc := xml.NewEncoder(&buf)
	for _, b := range blocks {
		if err := b.MarshalXML(enc, xml.StartElement{}); err != nil {
			return fmt.Errorf("wml: scan annotations: %w", err)
		}
	}
	if err := enc.Flush(); err != nil {
		return fmt.Errorf("wml: scan annotations: %w", err)
	}
	d := xml.NewDecoder(&buf)
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("wml: scan annotations: %w", err)
		}
		if se, ok := tok.(xml.StartElement); ok {
			scanAnnotation(se.Name, se.Attr, s)
		}
	}
}

// scanAnnotation records one element's annotation id and move name.
func scanAnnotation(name xml.Name, attrs []xml.Attr, s *IDScan) {
	if !isAnnotation(name) {
		return
	}
	if n := parseInt64Ptr(attrNS(attrs, ns.W, "id")); n != nil {
		s.Annotations = append(s.Annotations, *n)
	}
	if isMoveRangeStart(name) {
		if v := attrNS(attrs, ns.W, "name"); v != "" {
			s.MoveNames = append(s.MoveNames, v)
		}
	}
}

// RevisionIDs hands out annotation ids and move names that nothing in the
// document uses, for copies of tracked changes.
type RevisionIDs struct {
	next  func() int64
	names map[string]bool
}

// NewRevisionIDs returns an allocator above every annotation id in s
// (within [0, MaxBookmarkID]: w:id is ST_DecimalNumber, which Word reads as
// a 32-bit signed integer) and avoiding every move name in s.
func NewRevisionIDs(s *IDScan) *RevisionIDs {
	names := make(map[string]bool, len(s.MoveNames))
	for _, n := range s.MoveNames {
		names[n] = true
	}
	return &RevisionIDs{next: NewIDAllocator(s.Annotations, 0, MaxBookmarkID), names: names}
}

// ID returns a fresh annotation id.
func (r *RevisionIDs) ID() int64 { return r.next() }

// MoveName returns a name based on old that no move uses yet, and reserves
// it.
func (r *RevisionIDs) MoveName(old string) string {
	for n := 2; ; n++ {
		name := old + "_" + strconv.Itoa(n)
		if !r.names[name] {
			r.names[name] = true
			return name
		}
	}
}
