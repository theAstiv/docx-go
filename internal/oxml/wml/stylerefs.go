package wml

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
)

// StyleRefs collects the style ids and list ids that content refers to, for
// copying content into another package (document append): every style and
// list the copy uses must exist in the target too.
//
// Scan reads an element's marshalled token stream, the same stream
// CloneFixup rewrites, so it finds every reference CloneFixup.StyleMap and
// NumMap remap: in typed and raw content alike (content controls, tracked
// changes, text boxes), and inside w:pPrChange / w:rPrChange.
//
// The zero value is ready to use.
type StyleRefs struct {
	// Styles holds the style ids of w:pStyle, w:rStyle, w:tblStyle,
	// w:styleLink and w:numStyleLink, each once, in the order found.
	Styles []string
	// NumIDs holds the w:numId values (other than 0, which means "no list"),
	// each once, in the order found.
	NumIDs []int64

	seenStyle map[string]bool
	seenNum   map[int64]bool
}

// styleRefNames are the elements whose w:val names a style: content
// references (pStyle, rStyle, tblStyle; pStyle also on a numbering level)
// and the links between a list definition and a numbering style.
var styleRefNames = map[xml.Name]bool{
	ns.Qn("w:pStyle"):       true,
	ns.Qn("w:rStyle"):       true,
	ns.Qn("w:tblStyle"):     true,
	ns.Qn("w:styleLink"):    true,
	ns.Qn("w:numStyleLink"): true,
}

// AddStyle records a style id; "" is ignored.
func (r *StyleRefs) AddStyle(id string) {
	if id == "" || r.seenStyle[id] {
		return
	}
	if r.seenStyle == nil {
		r.seenStyle = map[string]bool{}
	}
	r.seenStyle[id] = true
	r.Styles = append(r.Styles, id)
}

// AddNum records a list id; 0 is ignored.
func (r *StyleRefs) AddNum(id int64) {
	if id == 0 || r.seenNum[id] {
		return
	}
	if r.seenNum == nil {
		r.seenNum = map[int64]bool{}
	}
	r.seenNum[id] = true
	r.NumIDs = append(r.NumIDs, id)
}

// ScanBlocks records the references of every block.
func (r *StyleRefs) ScanBlocks(blocks []BlockElement) error {
	for _, b := range blocks {
		if err := r.Scan(b); err != nil {
			return err
		}
	}
	return nil
}

// Scan records the references el holds, at any depth. el may be any
// element with paired XML methods: a block, a style, a list definition.
func (r *StyleRefs) Scan(el Cloneable) error {
	var buf bytes.Buffer
	enc := xml.NewEncoder(&buf)
	if err := el.MarshalXML(enc, xml.StartElement{}); err != nil {
		return fmt.Errorf("wml: style refs: %w", err)
	}
	if err := enc.Flush(); err != nil {
		return fmt.Errorf("wml: style refs: %w", err)
	}
	dec := xml.NewDecoder(bytes.NewReader(buf.Bytes()))
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("wml: style refs: %w", err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch {
		case styleRefNames[se.Name]:
			r.AddStyle(attrNS(se.Attr, ns.W, "val"))
		case se.Name == ns.Qn("w:numId"):
			if n, err := strconv.ParseInt(strings.TrimSpace(attrNS(se.Attr, ns.W, "val")), 10, 64); err == nil {
				r.AddNum(n)
			}
		}
	}
}
