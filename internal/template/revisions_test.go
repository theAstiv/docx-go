package template

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// revisionTemplate holds tracked changes of every kind inside two loops: a
// paragraph loop (property changes, insertions, deletions, a formatting
// change and a move whose source and destination both repeat) and a row
// loop (row insertion, cell insertion, cell property change). A bookmark
// outside the loops holds annotation id 10; Options.UsedAnnotations adds
// 11, as a comment in the comments part would.
const revisionTemplate = `<w:p><w:bookmarkStart w:id="10" w:name="top"/><w:r><w:t>head</w:t></w:r><w:bookmarkEnd w:id="10"/></w:p>` +
	`<w:p><w:r><w:t>{{#each items}}</w:t></w:r></w:p>` +
	`<w:p><w:pPr><w:jc w:val="center"/><w:rPr><w:ins w:id="2" w:author="a" w:date="2026-01-01T00:00:00Z"/></w:rPr>` +
	`<w:pPrChange w:id="1" w:author="a" w:date="2026-01-01T00:00:00Z"><w:pPr/></w:pPrChange></w:pPr>` +
	`<w:ins w:id="3" w:author="a" w:date="2026-01-01T00:00:00Z"><w:r><w:t>{{.}}</w:t></w:r></w:ins>` +
	`<w:del w:id="4" w:author="a" w:date="2026-01-01T00:00:00Z"><w:r><w:delText>gone</w:delText></w:r></w:del>` +
	`<w:r><w:rPr><w:b/><w:rPrChange w:id="5" w:author="a" w:date="2026-01-01T00:00:00Z"><w:rPr/></w:rPrChange></w:rPr><w:t>bold</w:t></w:r>` +
	`<w:moveFromRangeStart w:id="6" w:name="move1" w:author="a" w:date="2026-01-01T00:00:00Z"/>` +
	`<w:moveFrom w:id="7" w:author="a" w:date="2026-01-01T00:00:00Z"><w:r><w:t>moved</w:t></w:r></w:moveFrom>` +
	`<w:moveFromRangeEnd w:id="6"/>` +
	`<w:moveToRangeStart w:id="8" w:name="move1" w:author="a" w:date="2026-01-01T00:00:00Z"/>` +
	`<w:moveTo w:id="9" w:author="a" w:date="2026-01-01T00:00:00Z"><w:r><w:t>moved</w:t></w:r></w:moveTo>` +
	`<w:moveToRangeEnd w:id="8"/></w:p>` +
	`<w:p><w:r><w:t>{{/each}}</w:t></w:r></w:p>` +
	`<w:tbl><w:tblPr/><w:tblGrid><w:gridCol w:w="2000"/></w:tblGrid>` +
	`<w:tr><w:trPr><w:ins w:id="20" w:author="a" w:date="2026-01-01T00:00:00Z"/></w:trPr>` +
	`<w:tc><w:tcPr><w:tcW w:w="2000" w:type="dxa"/><w:cellIns w:id="21" w:author="a" w:date="2026-01-01T00:00:00Z"/>` +
	`<w:tcPrChange w:id="22" w:author="a" w:date="2026-01-01T00:00:00Z"><w:tcPr/></w:tcPrChange></w:tcPr>` +
	`<w:p><w:r><w:t>{{#each rows}}{{.}}{{/each}}</w:t></w:r></w:p></w:tc></w:tr></w:tbl>` +
	`<w:p/>`

// annotation is one element carrying an annotation id (w:id).
type annotation struct {
	local, id, name string
}

// annotations returns, in document order, every element in the W namespace
// that carries a w:id: revisions, range marks and bookmarks.
func annotations(t *testing.T, blocks []wml.BlockElement) []annotation {
	t.Helper()
	var buf bytes.Buffer
	enc := xml.NewEncoder(&buf)
	for _, b := range blocks {
		if err := enc.Encode(b); err != nil {
			t.Fatal(err)
		}
	}
	if err := enc.Flush(); err != nil {
		t.Fatal(err)
	}
	var out []annotation
	d := xml.NewDecoder(&buf)
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Space != ns.W {
			continue
		}
		a := annotation{local: se.Name.Local}
		has := false
		for _, at := range se.Attr {
			switch at.Name.Local {
			case "id":
				a.id, has = at.Value, true
			case "name":
				a.name = at.Value
			}
		}
		if has {
			out = append(out, a)
		}
	}
}

// checkAnnotations verifies that every annotation id is unique (a range end
// repeats its own start's id and nothing else), that every range end has its
// start, and that move names pair one source with one destination.
func checkAnnotations(t *testing.T, anns []annotation, used []string) {
	t.Helper()
	owner := map[string]string{}
	for _, id := range used {
		owner[id] = "used"
	}
	starts := map[string]string{} // id -> start element
	for _, a := range anns {
		if strings.HasSuffix(a.local, "RangeEnd") || a.local == "bookmarkEnd" {
			continue
		}
		if prev, dup := owner[a.id]; dup {
			t.Errorf("w:%s reuses id %s of %s", a.local, a.id, prev)
		}
		owner[a.id] = a.local
		starts[a.id] = a.local
	}
	for _, a := range anns {
		want := ""
		switch {
		case a.local == "bookmarkEnd":
			want = "bookmarkStart"
		case strings.HasSuffix(a.local, "RangeEnd"):
			want = strings.TrimSuffix(a.local, "End") + "Start"
		default:
			continue
		}
		if starts[a.id] != want {
			t.Errorf("w:%s id %s has no %s (found %q)", a.local, a.id, want, starts[a.id])
		}
	}
	from, to := map[string]int{}, map[string]int{}
	for _, a := range anns {
		switch a.local {
		case "moveFromRangeStart":
			from[a.name]++
		case "moveToRangeStart":
			to[a.name]++
		}
	}
	for name, n := range from {
		if n != 1 || to[name] != 1 {
			t.Errorf("move %q: %d sources, %d destinations, want 1 and 1", name, n, to[name])
		}
	}
	for name, n := range to {
		if from[name] == 0 {
			t.Errorf("move %q: %d destinations, no source", name, n)
		}
	}
}

// Copies made by {{#each}} repeat the template's tracked changes; each copy
// needs its own revision ids, fresh across every annotation (bookmarks,
// comments, other revisions), with range marks still paired and moves still
// matched (review M4 follow-up). The first copy keeps the template's ids.
func TestExecute_CopiesRenumberRevisions(t *testing.T) {
	for _, mode := range []Mode{Strict, Lenient} {
		t.Run(fmt.Sprintf("mode%d", mode), func(t *testing.T) {
			var body wml.CT_Body
			src := `<w:body ` + testNS + `>` + revisionTemplate + `</w:body>`
			if err := xml.Unmarshal([]byte(src), &body); err != nil {
				t.Fatal(err)
			}
			opts := Options{Mode: mode, UsedAnnotations: []int64{11}}
			data := map[string]any{"items": []any{"a", "b", "c"}, "rows": []any{"x", "y"}}
			if _, err := Execute([]Story{{Part: "word/document.xml", Blocks: &body.Children}}, data, opts); err != nil {
				t.Fatal(err)
			}
			anns := annotations(t, body.Children)
			counts := map[string]int{}
			for _, a := range anns {
				counts[a.local]++
			}
			// Three paragraph copies, two row copies: every revision repeats.
			for local, want := range map[string]int{
				"pPrChange": 3, "rPrChange": 3, "moveFrom": 3, "moveTo": 3,
				"moveFromRangeStart": 3, "moveFromRangeEnd": 3, "moveToRangeStart": 3, "moveToRangeEnd": 3,
				"ins": 3*2 + 2, "del": 3, "cellIns": 2, "tcPrChange": 2,
			} {
				if counts[local] != want {
					t.Errorf("%d w:%s, want %d", counts[local], local, want)
				}
			}
			checkAnnotations(t, anns, []string{"11"})

			// The first copy keeps the template's ids.
			ids := map[string]bool{}
			for _, a := range anns {
				ids[a.id] = true
			}
			for _, id := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "20", "21", "22"} {
				if !ids[id] {
					t.Errorf("template id %s is gone", id)
				}
			}
		})
	}
}

// A move whose destination lies outside the loop: the copies' sources have
// no destination of their own, so they are renamed apart and keep their
// range marks paired; the template's own source keeps its name.
func TestExecute_CopiesRenameMovesApart(t *testing.T) {
	src := `<w:body ` + testNS + `>` +
		`<w:p><w:r><w:t>{{#each items}}</w:t></w:r></w:p>` +
		`<w:p><w:moveFromRangeStart w:id="1" w:name="m"/><w:moveFrom w:id="2"><w:r><w:t>{{.}}</w:t></w:r></w:moveFrom><w:moveFromRangeEnd w:id="1"/></w:p>` +
		`<w:p><w:r><w:t>{{/each}}</w:t></w:r></w:p>` +
		`<w:p><w:moveToRangeStart w:id="3" w:name="m"/><w:moveTo w:id="4"><w:r><w:t>x</w:t></w:r></w:moveTo><w:moveToRangeEnd w:id="3"/></w:p>` +
		`</w:body>`
	var body wml.CT_Body
	if err := xml.Unmarshal([]byte(src), &body); err != nil {
		t.Fatal(err)
	}
	data := map[string]any{"items": []any{"a", "b"}}
	if _, err := Execute([]Story{{Part: "word/document.xml", Blocks: &body.Children}}, data, Options{}); err != nil {
		t.Fatal(err)
	}
	names := map[string]int{}
	anns := annotations(t, body.Children)
	for _, a := range anns {
		if a.local == "moveFromRangeStart" {
			names[a.name]++
		}
	}
	if len(names) != 2 || names["m"] != 1 {
		t.Errorf("move source names %v, want \"m\" once and one other", names)
	}
	seen := map[string]bool{}
	for _, a := range anns {
		if strings.HasSuffix(a.local, "RangeEnd") {
			continue
		}
		if seen[a.id] {
			t.Errorf("id %s repeats", a.id)
		}
		seen[a.id] = true
	}
}
