package template

import (
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// wideStackedRows is stackedRows with wide rows: cells cells per row, and
// the edge paragraphs holding runs runs of text after (or before) the stacked
// tags, so each level's edge lexing has a long row to read.
func wideStackedRows(n, cells, runs int) string {
	run := func(s string) string { return `<w:r><w:t>` + s + `</w:t></w:r>` }
	cell := func(s string) string { return `<w:tc><w:p>` + s + `</w:p></w:tc>` }
	filler := strings.Repeat(run("some cell text {{v}} "), runs)
	middle := strings.Repeat(cell(run("m")), cells-2)
	return `<w:tbl>` +
		`<w:tr>` + cell(run(strings.Repeat("{{#if a}}", n))+filler) + middle + cell(run("p")) + `</w:tr>` +
		`<w:tr>` + cell(run("{{else}}y")) + middle + cell(filler+run(strings.Repeat("{{/if}}", n))) + `</w:tr>` +
		`</w:tbl><w:p/>`
}

// Every test of the package checks the row edges stripRowEdge works out
// without lexing (afterStrip) against the row's edges lexed again.
func init() { edgeCheck = checkDerivedEdges }

func checkDerivedEdges(en *engine, row *wml.CT_Tr, derived rowEdges, _ bool) {
	fresh := en.lexEdges(row)
	if d, f := edgesView(derived), edgesView(fresh); d != f {
		panic(fmt.Sprintf("row edges after a strip differ from the row's edges lexed again:\nderived %s\nlexed   %s", d, f))
	}
}

// edgesView prints what the rest of the engine reads from row edges: the
// visible tags (with their offsets) and the hidden tags' kinds and texts.
func edgesView(e rowEdges) string {
	var sb strings.Builder
	put := func(name string, t tag, ok bool) {
		fmt.Fprintf(&sb, "%s=%v:%+v ", name, ok, t)
	}
	put("open", e.open, e.hasOpen)
	put("else", e.els, e.hasElse)
	put("close", e.close, e.hasClose)
	for _, side := range [][]tag{e.lead, e.trail} {
		sb.WriteString("[")
		for _, t := range side {
			fmt.Fprintf(&sb, "%d:%s:%s:%s ", t.kind, t.block, t.path, t.text)
		}
		sb.WriteString("] ")
	}
	return sb.String()
}

// withoutEdgeCheck turns the check off for a benchmark or a time-bounded
// test. The check lexes the row again at every level, the cost afterStrip
// removes, so with it on a timed test measures the check (several times the
// engine's own time, and past nestTimeLimit under the race detector on a slow
// runner). No test of the package runs in parallel, so the global is safe to
// swap.
func withoutEdgeCheck(tb testing.TB) {
	saved := edgeCheck
	edgeCheck = nil
	tb.Cleanup(func() { edgeCheck = saved })
}

// executeTB is executeBody for benchmarks and time-bounded tests.
func executeTB(tb testing.TB, inner string, data map[string]any) error {
	tb.Helper()
	var body wml.CT_Body
	if err := xml.Unmarshal([]byte(`<w:body `+testNS+`>`+inner+`</w:body>`), &body); err != nil {
		tb.Fatal(err)
	}
	_, err := Execute([]Story{{Part: "word/document.xml", Blocks: &body.Children}}, data, Options{})
	return err
}

var stackedRowCases = []struct {
	name string
	body string
	fail bool // the stack is deeper than maxNesting
}{
	{"depth=10", stackedRows(10), false},
	{"depth=100", stackedRows(maxNesting), false},
	{"depth=100,wide", wideStackedRows(maxNesting, 20, 200), false},
	{"depth=1000", stackedRows(1000), true},
	{"depth=1000,wide", wideStackedRows(1000, 20, 200), true},
}

// BenchmarkStackedRows measures row ranges stacked in one row, which are
// revealed one level at a time: each level strips the outermost edge tags
// and looks at the row's edges again.
func BenchmarkStackedRows(b *testing.B) {
	withoutEdgeCheck(b)
	data := map[string]any{"a": true, "v": "x"}
	for _, tc := range stackedRowCases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				err := executeTB(b, tc.body, data)
				if tc.fail != errors.Is(err, ErrOutputLimit) {
					b.Fatalf("err = %v", err)
				}
			}
		})
	}
}

// The edges of a row with stacked tags are worked out from the previous
// level's after a strip, on both sides, and match the row lexed again; a
// paragraph holding a field is lexed again instead.
func TestStackedRows_EdgesNotLexedAgain(t *testing.T) {
	saved := edgeCheck
	t.Cleanup(func() { edgeCheck = saved })
	var lead, trail int
	edgeCheck = func(en *engine, row *wml.CT_Tr, d rowEdges, open bool) {
		checkDerivedEdges(en, row, d, open)
		if open {
			lead++
		} else {
			trail++
		}
	}
	const n = 10
	for _, a := range []bool{true, false} {
		lead, trail = 0, 0
		if err := executeTB(t, stackedRows(n), map[string]any{"a": a}); err != nil {
			t.Fatal(err)
		}
		// The structure check and execution each strip n-1 stacked tags on
		// each side after the first (execution only while a holds).
		if lead == 0 || trail == 0 {
			t.Errorf("a=%v: %d lead and %d trail derivations, want some of each", a, lead, trail)
		}
	}
	lead, trail = 0, 0
	field := `<w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText>PAGE</w:instrText></w:r>` +
		`<w:r><w:fldChar w:fldCharType="end"/></w:r>`
	body := strings.Replace(stackedRows(n), "x</w:t></w:r>", "x</w:t></w:r>"+field, 1)
	if err := executeTB(t, body, map[string]any{"a": true}); err != nil {
		t.Fatal(err)
	}
	if lead != 0 {
		t.Errorf("%d lead derivations in a paragraph with a field, want 0", lead)
	}
}

// Stacked row ranges stay fast at realistic and worst-case sizes, wide rows
// included.
func TestNesting_StackedRowsWide(t *testing.T) {
	withoutEdgeCheck(t)
	data := map[string]any{"a": true, "v": "x"}
	for _, tc := range stackedRowCases {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			err := executeTB(t, tc.body, data)
			if tc.fail != errors.Is(err, ErrOutputLimit) {
				t.Fatalf("err = %v", err)
			}
			if d := time.Since(start); d > nestTimeLimit {
				t.Errorf("took %v", d)
			}
		})
	}
}
