package template

import (
	"encoding/xml"
	"errors"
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

// Stacked row ranges stay fast at realistic and worst-case sizes, wide rows
// included.
func TestNesting_StackedRowsWide(t *testing.T) {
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
