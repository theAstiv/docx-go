package template_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/docx"
	"github.com/theAstiv/docx-go/docx/template"
)

func TestElse_Paragraphs(t *testing.T) {
	tests := []struct {
		name  string
		paras []string
		data  map[string]any
		want  string
	}{
		{
			name:  "if true",
			paras: []string{"a", "{{#if x}}", "then", "{{else}}", "else", "{{/if}}", "z"},
			data:  map[string]any{"x": true},
			want:  "a\nthen\nz",
		},
		{
			name:  "if false",
			paras: []string{"a", "{{#if x}}", "then", "{{else}}", "else", "{{/if}}", "z"},
			data:  map[string]any{"x": false},
			want:  "a\nelse\nz",
		},
		{
			name:  "if missing key is false",
			paras: []string{"{{#if x}}", "then", "{{ else }}", "else", "{{/if}}"},
			data:  map[string]any{},
			want:  "else",
		},
		{
			name:  "unless",
			paras: []string{"{{#unless x}}", "then", "{{else}}", "else", "{{/unless}}"},
			data:  map[string]any{"x": true},
			want:  "else",
		},
		{
			name:  "empty then branch",
			paras: []string{"{{#if x}}", "{{else}}", "else", "{{/if}}"},
			data:  map[string]any{"x": false},
			want:  "else",
		},
		{
			name:  "each with items",
			paras: []string{"{{#each items}}", "- {{.}}", "{{else}}", "none", "{{/each}}"},
			data:  map[string]any{"items": []any{"a", "b"}},
			want:  "- a\n- b",
		},
		{
			name:  "each empty",
			paras: []string{"{{#each items}}", "- {{.}}", "{{else}}", "none", "{{/each}}"},
			data:  map[string]any{"items": []any{}},
			want:  "none",
		},
		{
			name:  "each null",
			paras: []string{"{{#each items}}", "- {{.}}", "{{else}}", "none", "{{/each}}"},
			data:  map[string]any{"items": nil},
			want:  "none",
		},
		{
			// With an else, a missing list is "no items", not a missing key.
			name:  "each missing",
			paras: []string{"{{#each items}}", "- {{.}}", "{{else}}", "none for {{who}}", "{{/each}}"},
			data:  map[string]any{"who": "me"},
			want:  "none for me",
		},
		{
			// An inner else belongs to the inner block; the outer block has none.
			name: "nested",
			paras: []string{
				"{{#each threats}}", "{{.id}}",
				"{{#if .high}}", "high", "{{else}}", "low", "{{/if}}",
				"{{#each .fixes}}", "fix {{.}}", "{{else}}", "no fix", "{{/each}}",
				"{{/each}}",
			},
			data: map[string]any{"threats": threats},
			want: "T1\nhigh\nfix MFA\nfix Signed tokens\nT2\nlow\nno fix\nT3\nhigh\nfix Audit log",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := docx.New()
			paras(doc, tt.paras...)
			mustExecute(t, doc, tt.data)
			if got := bodyText(t, doc); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// Without an else, a missing list is still a missing key in Strict mode.
func TestElse_EachMissingWithoutElse(t *testing.T) {
	doc := docx.New()
	paras(doc, "{{#each items}}", "- {{.}}", "{{/each}}")
	if _, err := template.Execute(doc, map[string]any{}, template.Options{}); !errors.Is(err, template.ErrMissingKey) {
		t.Errorf("err = %v, want ErrMissingKey", err)
	}
}

// A list that is not a list fails even with an else.
func TestElse_EachNotAList(t *testing.T) {
	doc := docx.New()
	paras(doc, "{{#each items}}", "- {{.}}", "{{else}}", "none", "{{/each}}")
	if _, err := template.Execute(doc, map[string]any{"items": "x"}, template.Options{}); !errors.Is(err, template.ErrUnsupportedValue) {
		t.Errorf("err = %v, want ErrUnsupportedValue", err)
	}
}

func TestElse_Rows(t *testing.T) {
	rows := [][]string{
		{"ID", "Title"},
		{"{{#each items}}{{.id}}", "{{.title}}"},
		{"{{else}}No items", "—{{/each}}"},
		{"Total", "{{n}}"},
	}
	tests := []struct {
		name  string
		items any
		want  []string
	}{
		{"items", []any{map[string]any{"id": "1", "title": "One"}, map[string]any{"id": "2", "title": "Two"}},
			[]string{"ID | Title", "1 | One", "2 | Two", "Total | 0"}},
		{"empty", []any{}, []string{"ID | Title", "No items | —", "Total | 0"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := docx.New()
			table(doc, rows)
			mustExecute(t, doc, map[string]any{"items": tt.items, "n": 0})
			got := tableTexts(reopen(t, doc).Body())
			if len(got) != 1 || strings.Join(got[0], "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

// The else branch may span several rows, and the close may sit in a later
// row than the else.
func TestElse_RowsMultiRowBranches(t *testing.T) {
	rows := [][]string{
		{"{{#if ok}}A", "a"},
		{"B", "b"},
		{"{{else}}C", "c"},
		{"D", "d{{/if}}"},
	}
	for _, tt := range []struct {
		ok   bool
		want string
	}{
		{true, "A | a\nB | b"},
		{false, "C | c\nD | d"},
	} {
		doc := docx.New()
		table(doc, rows)
		mustExecute(t, doc, map[string]any{"ok": tt.ok})
		got := tableTexts(reopen(t, doc).Body())
		if len(got) != 1 || strings.Join(got[0], "\n") != tt.want {
			t.Errorf("ok=%v: got %q, want %q", tt.ok, got, tt.want)
		}
	}
}

// A paragraph range with an else inside one cell, at the cell's edges, is a
// range of that cell, not a row range.
func TestElse_ParagraphRangeInsideCell(t *testing.T) {
	doc := docx.New()
	tbl := doc.Body().AddTable(1, 1, docx.TableOptions{})
	for row := range tbl.Rows() {
		for cell := range row.Cells() {
			cell.SetText("{{#if x}}")
			cell.AddParagraph().AddRun("yes")
			cell.AddParagraph().AddRun("{{else}}")
			cell.AddParagraph().AddRun("no")
			cell.AddParagraph().AddRun("{{/if}}")
		}
	}
	mustExecute(t, doc, map[string]any{"x": false})
	got := tableTexts(reopen(t, doc).Body())
	if len(got) != 1 || len(got[0]) != 1 || got[0][0] != "no" {
		t.Errorf("got %q, want [[no]]", got)
	}
}

func TestElse_Errors(t *testing.T) {
	tests := []struct {
		name  string
		paras []string
		want  error
	}{
		{"stray else", []string{"a", "{{else}}", "b"}, template.ErrMisplacedBlock},
		{"second else", []string{"{{#if x}}", "a", "{{else}}", "b", "{{else}}", "c", "{{/if}}"}, template.ErrUnbalancedBlock},
		{"else inside text", []string{"{{#if x}}", "a {{else}} b", "{{/if}}"}, template.ErrMisplacedBlock},
		{"else after close", []string{"{{#if x}}", "a", "{{/if}}", "{{else}}"}, template.ErrMisplacedBlock},
		{"misplaced else in else branch", []string{"{{#if x}}", "a", "{{else}}", "c {{else}} d", "{{/if}}"}, template.ErrMisplacedBlock},
		{"misplaced open in else branch", []string{"{{#if x}}", "a", "{{else}}", "c {{#if y}} d", "{{/if}}"}, template.ErrMisplacedBlock},
		{"unbalanced in loop body", []string{"{{#each items}}", "{{#if y}}", "{{/each}}"}, template.ErrUnbalancedBlock},
	}
	// Template errors must not depend on which branch the data selects.
	for _, tt := range tests {
		for _, x := range []bool{true, false} {
			for _, items := range []any{[]any{}, []any{"i"}} {
				t.Run(fmt.Sprintf("%s/x=%v/items=%d", tt.name, x, len(items.([]any))), func(t *testing.T) {
					doc := docx.New()
					paras(doc, tt.paras...)
					data := map[string]any{"x": x, "items": items}
					if _, err := template.Execute(doc, data, template.Options{}); !errors.Is(err, tt.want) {
						t.Errorf("err = %v, want %v", err, tt.want)
					}
				})
			}
		}
	}
}

// An else in the row that opens a row range is in the middle of the row's
// text, so it is misplaced, whichever branch the data selects.
func TestElse_RowElseInOpenRow(t *testing.T) {
	for _, x := range []bool{true, false} {
		doc := docx.New()
		table(doc, [][]string{{"{{#if x}}a", "{{else}}b{{/if}}"}})
		if _, err := template.Execute(doc, map[string]any{"x": x}, template.Options{}); !errors.Is(err, template.ErrMisplacedBlock) {
			t.Errorf("x=%v: err = %v, want ErrMisplacedBlock", x, err)
		}
	}
}

// An {{else}} or close tag at a row edge belongs to the innermost block open
// there, even when that block opens in the same row as the one around it and
// is only seen once the outer tag is stripped (v0.5.0 review M7: the else
// went to the outer range and both ranges were reported unbalanced).
func TestElse_RowsNestedInSameRow(t *testing.T) {
	tests := []struct {
		name string
		rows [][]string
		data map[string]any
		want string
	}{
		{"inner if takes the else",
			[][]string{
				{"{{#each a}}{{#if .x}}X{{.n}}", "1"},
				{"{{else}}Y{{.n}}", "2{{/if}}{{/each}}"},
			},
			map[string]any{"a": []any{
				map[string]any{"x": true, "n": "a"},
				map[string]any{"x": false, "n": "b"},
			}},
			"Xa | 1\nYb | 2"},
		{"outer each takes the else when the inner if is inline",
			[][]string{
				{"{{#each a}}{{#if .x}}X{{/if}}{{.n}}", "1"},
				{"{{else}}none", "—{{/each}}"},
			},
			map[string]any{"a": []any{map[string]any{"x": true, "n": "a"}, map[string]any{"x": false, "n": "b"}}},
			"Xa | 1\nb | 1"},
		{"outer each else, empty list",
			[][]string{
				{"{{#each a}}{{#if .x}}X{{/if}}{{.n}}", "1"},
				{"{{else}}none", "—{{/each}}"},
			},
			map[string]any{"a": []any{}},
			"none | —"},
		{"inner range closes in an earlier row than the outer, outer else taken",
			[][]string{
				{"{{#if ok}}{{#each a}}{{.}}", "r"},
				{"z", "{{/each}}"},
				{"{{else}}none", "{{/if}}"},
			},
			map[string]any{"ok": false, "a": []any{"1"}},
			"none | "},
		{"inner range closes in an earlier row than the outer, then taken",
			[][]string{
				{"{{#if ok}}{{#each a}}{{.}}", "r"},
				{"z", "{{/each}}"},
				{"{{else}}none", "{{/if}}"},
			},
			map[string]any{"ok": true, "a": []any{"1", "2"}},
			"1 | r\nz | \n2 | r\nz | "},
		{"three levels",
			[][]string{
				{"{{#each a}}{{#if .x}}{{#if .y}}XY", "1"},
				{"{{else}}X", "2{{/if}}"},
				{"{{else}}N", "3{{/if}}{{/each}}"},
			},
			map[string]any{"a": []any{
				map[string]any{"x": true, "y": true},
				map[string]any{"x": true, "y": false},
				map[string]any{"x": false},
			}},
			"XY | 1\nX | 2\nN | 3"},
	}
	for _, tt := range tests {
		for _, mode := range []template.Mode{template.Strict, template.Lenient} {
			t.Run(fmt.Sprintf("%s/mode=%d", tt.name, mode), func(t *testing.T) {
				doc := docx.New()
				table(doc, tt.rows)
				if _, err := template.Execute(doc, tt.data, template.Options{Mode: mode}); err != nil {
					t.Fatal(err)
				}
				got := tableTexts(reopen(t, doc).Body())
				if len(got) != 1 || strings.Join(got[0], "\n") != tt.want {
					t.Errorf("got %q, want %q", got, tt.want)
				}
			})
		}
	}
}

// A block tag after a row's open tag that becomes a paragraph range of the
// cell once the open tag is stripped does not take a later row's else.
func TestElse_RowsElseAfterCellParagraphRange(t *testing.T) {
	build := func() *docx.Document {
		doc := docx.New()
		tbl := doc.Body().AddTable(2, 2, docx.TableOptions{})
		texts := [][]string{{"{{#each a}}{{#if .x}}", "1"}, {"{{else}}none", "—{{/each}}"}}
		r := 0
		for row := range tbl.Rows() {
			c := 0
			for cell := range row.Cells() {
				cell.SetText(texts[r][c])
				if r == 0 && c == 0 {
					cell.AddParagraph().AddRun("X")
					cell.AddParagraph().AddRun("{{/if}}")
				}
				c++
			}
			r++
		}
		return doc
	}
	for _, tt := range []struct {
		a    []any
		want string
	}{
		{[]any{map[string]any{"x": true}, map[string]any{"x": false}}, "X | 1\n | 1"},
		{[]any{}, "none | —"},
	} {
		for _, mode := range []template.Mode{template.Strict, template.Lenient} {
			doc := build()
			if _, err := template.Execute(doc, map[string]any{"a": tt.a}, template.Options{Mode: mode}); err != nil {
				t.Fatalf("a=%d mode=%d: %v", len(tt.a), mode, err)
			}
			got := tableTexts(reopen(t, doc).Body())
			if len(got) != 1 || strings.Join(got[0], "\n") != tt.want {
				t.Errorf("a=%d mode=%d: got %q, want %q", len(tt.a), mode, got, tt.want)
			}
		}
	}
}

// Nested row ranges that open in one row keep the else placement rules:
// these stay errors whatever the data and mode.
func TestElse_RowsNestedInSameRowErrors(t *testing.T) {
	tests := []struct {
		name string
		rows [][]string
		want error
	}{
		{"stray row else",
			[][]string{{"a", "b"}, {"{{else}}c", "d"}},
			template.ErrMisplacedBlock},
		{"second else for the inner block",
			[][]string{
				{"{{#each a}}{{#if .x}}X", "1"},
				{"{{else}}Y", "2"},
				{"{{else}}Z", "3{{/if}}{{/each}}"},
			},
			template.ErrUnbalancedBlock},
		{"else inside the text of a row",
			[][]string{
				{"{{#each a}}{{#if .x}}X", "1"},
				{"Y {{else}}", "2{{/if}}{{/each}}"},
			},
			template.ErrMisplacedBlock},
		{"else in the inner range's opening row",
			[][]string{
				{"{{#each a}}{{#if .x}}X", "{{else}}1"},
				{"Y", "2{{/if}}{{/each}}"},
			},
			template.ErrMisplacedBlock},
		{"crossed closes",
			[][]string{
				{"{{#each a}}{{#if .x}}X", "1"},
				{"{{else}}Y", "2{{/each}}{{/if}}"},
			},
			template.ErrUnbalancedBlock},
	}
	for _, tt := range tests {
		for _, mode := range []template.Mode{template.Strict, template.Lenient} {
			for _, x := range []bool{true, false} {
				for _, n := range []int{0, 1} {
					t.Run(fmt.Sprintf("%s/mode=%d/x=%v/n=%d", tt.name, mode, x, n), func(t *testing.T) {
						a := []any{}
						if n > 0 {
							a = append(a, map[string]any{"x": x})
						}
						doc := docx.New()
						table(doc, tt.rows)
						_, err := template.Execute(doc, map[string]any{"a": a}, template.Options{Mode: mode})
						if !errors.Is(err, tt.want) {
							t.Errorf("err = %v, want %v", err, tt.want)
						}
					})
				}
			}
		}
	}
}

// Each structural error is reported once, even when the branch holding it
// is also rendered (the structure check and execution both see it) or
// repeated by a loop.
func TestElse_ErrorsReportedOnce(t *testing.T) {
	doc := docx.New()
	paras(doc, "{{#each items}}", "a {{else}} b", "{{/each}}")
	_, err := template.Execute(doc, map[string]any{"items": []any{1, 2, 3}}, template.Options{})
	var te *template.Error
	if !errors.As(err, &te) {
		t.Fatalf("err = %v, want *template.Error", err)
	}
	if len(te.Issues) != 1 {
		t.Errorf("got %d issues, want 1:\n%v", len(te.Issues), err)
	}
}

// The structure check looks up no data: a value tag in an untaken branch
// is not a missing key, in Strict mode too.
func TestElse_UntakenBranchValuesNotRequired(t *testing.T) {
	doc := docx.New()
	paras(doc, "{{#if x}}", "{{only_when_x}}", "{{else}}", "{{only_when_not_x}}", "{{/if}}")
	mustExecute(t, doc, map[string]any{"x": false, "only_when_not_x": "ok"})
	if got := bodyText(t, doc); got != "ok" {
		t.Errorf("got %q, want %q", got, "ok")
	}
}

// {{.else}} still names a data key inside a loop.
func TestElse_DotElseIsAValue(t *testing.T) {
	doc := docx.New()
	paras(doc, "{{#each items}}", "{{.else}}", "{{/each}}")
	mustExecute(t, doc, map[string]any{"items": []any{map[string]any{"else": "kept"}}})
	if got := bodyText(t, doc); got != "kept" {
		t.Errorf("got %q, want %q", got, "kept")
	}
}

func TestElse_Placeholders(t *testing.T) {
	doc := docx.New()
	paras(doc, "{{#if x}}", "a", "{{else}}", "b", "{{/if}}")
	ps, err := template.Placeholders(doc)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, p := range ps {
		kinds = append(kinds, p.Kind+":"+p.Path)
	}
	if got, want := strings.Join(kinds, " "), "if:x else: end:"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
