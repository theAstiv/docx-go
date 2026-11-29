package template_test

import (
	"errors"
	"fmt"
	"image/color"
	"slices"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/docx"
	"github.com/theAstiv/docx-go/docx/template"
)

// Conditions see values as value tags do (review M8): a nil *Image or *Rich
// is falsy, so {{#if logo}}{{image logo}}{{/if}} is the way to make an image
// optional, and a rich value with no text is falsy like "".
func TestConditions_SeeAdaptedValues(t *testing.T) {
	img := template.Image{Data: pngBytes(t, 2, 2, color.Black), AltText: "logo"}
	cases := []struct {
		name string
		v    any
		want string
	}{
		{"nil *Image", (*template.Image)(nil), "no"},
		{"*Image", &img, "yes"},
		{"Image", img, "yes"},
		{"nil *Rich", (*template.Rich)(nil), "no"},
		{"empty Rich", template.Rich{}, "no"},
		{"Rich without text", &template.Rich{Runs: []template.RichRun{{Text: ""}}}, "no"},
		{"Rich", template.Rich{Runs: []template.RichRun{{Text: "x"}}}, "yes"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := docx.New()
			paras(doc, "{{#if v}}", "yes", "{{else}}", "no", "{{/if}}",
				"{{#if v}}yes{{else}}no{{/if}}", "{{#unless v}}no{{else}}yes{{/unless}}")
			mustExecute(t, doc, map[string]any{"v": c.v})
			if got, want := bodyText(t, doc), c.want+"\n"+c.want+"\n"+c.want; got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// The motivating case: an optional logo.
func TestConditions_OptionalImage(t *testing.T) {
	for _, logo := range []any{(*template.Image)(nil), nil} {
		doc := docx.New()
		paras(doc, "{{#if logo}}", "{{image logo}}", "{{/if}}", "[{{#if logo}}{{image logo}}{{/if}}]")
		mustExecute(t, doc, map[string]any{"logo": logo})
		if got := bodyText(t, doc); got != "[]" {
			t.Errorf("%T: got %q", logo, got)
		}
		if n := len(images(reopen(t, doc))); n != 0 {
			t.Errorf("%T: %d images placed", logo, n)
		}
	}
}

// Truthiness and {{#each}} agree on typed slices: any slice is a list, and
// it is truthy when it has items.
func TestConditions_TypedSlices(t *testing.T) {
	cases := []struct {
		name string
		v    any
		want string
	}{
		{"empty []int", []int{}, "none"},
		{"nil []int", []int(nil), "none"},
		{"[]int", []int{1, 2}, "1\n2"},
		{"[]float64", []float64{1.5}, "1.5"},
		{"[]map[string]string", []map[string]string{{"n": "a"}}, "map"},
		{"[]any", []any{"a"}, "a"},
		{"empty []string", []string{}, "none"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			doc := docx.New()
			item := "{{.}}"
			if c.want == "map" {
				item = "{{.n}}"
			}
			paras(doc, "{{#if v}}", "{{#each v}}", item, "{{/each}}", "{{else}}", "none", "{{/if}}")
			mustExecute(t, doc, map[string]any{"v": c.v})
			want := c.want
			if want == "map" {
				want = "a"
			}
			if got := bodyText(t, doc); got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}

// A caller's formatter sees and returns the public value types (review M9):
// it receives a template.Rich or *template.Image as written in the data, and
// a Rich it returns is written as formatted runs.
func TestFormatters_PublicValueTypes(t *testing.T) {
	var seen []string
	typeOf := func(v any, _ []any) (any, error) {
		seen = append(seen, fmt.Sprintf("%T", v))
		return "ok", nil
	}
	emph := func(v any, _ []any) (any, error) {
		return template.Rich{Runs: []template.RichRun{{Text: fmt.Sprint(v), Bold: docx.On()}}}, nil
	}
	emphPtr := func(v any, _ []any) (any, error) {
		return &template.Rich{Runs: []template.RichRun{{Text: fmt.Sprint(v), Italic: docx.On()}}}, nil
	}
	none := func(any, []any) (any, error) { return (*template.Rich)(nil), nil }
	doc := docx.New()
	paras(doc, "{{r | typeof}} {{rp | typeof}} {{img | typeof}}", "[{{name | emph}}]", "[{{name | emphptr}}]",
		"[{{name | none}}]", `[{{name | none | default "—"}}]`, "[{{name | upper | emph}}]")
	_, err := template.Execute(doc, map[string]any{
		"r":    template.Rich{},
		"rp":   &template.Rich{},
		"img":  &template.Image{},
		"name": "acme",
	}, template.Options{Funcs: map[string]template.Formatter{
		"typeof": typeOf, "emph": emph, "emphptr": emphPtr, "none": none,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"template.Rich", "*template.Rich", "*template.Image"}; !slices.Equal(seen, want) {
		t.Errorf("formatters saw %v, want %v", seen, want)
	}
	got := reopen(t, doc)
	if text, want := strings.Join(texts(got.Body()), "\n"), "ok ok ok\n[acme]\n[acme]\n[]\n[—]\n[ACME]"; text != want {
		t.Errorf("got %q, want %q", text, want)
	}
	var ps []*docx.Paragraph
	for p := range got.Body().Paragraphs() {
		ps = append(ps, p)
	}
	if r := runsByText(ps[1])["acme"]; r == nil || !isOn(r.Font().Bold()) {
		t.Errorf("emph: no bold run in %v", runsByText(ps[1]))
	}
	if r := runsByText(ps[2])["acme"]; r == nil || !isOn(r.Font().Italic()) {
		t.Errorf("emphptr: no italic run in %v", runsByText(ps[2]))
	}
	if r := runsByText(ps[5])["ACME"]; r == nil || !isOn(r.Font().Bold()) {
		t.Errorf("upper | emph: no bold run in %v", runsByText(ps[5]))
	}
}

// A default later in the pipe absorbs a formatter's failure on null or ""
// (review L4): it supplies its argument, and the formatters after it run on
// that.
func TestFormatters_DefaultAbsorbsEmpty(t *testing.T) {
	strict := func(v any, _ []any) (any, error) {
		if v == nil {
			return nil, errors.New("nil")
		}
		return v, nil
	}
	tags := []string{
		`[{{x | number 2 | default "—"}}]`,
		`[{{x | currency "€" | upper | default "n/a"}}]`,
		`[{{x | date "2006" | default "?"}}]`,
		`[{{x | number 2 | default "none" | upper}}]`,
		`[{{x | number 2 | default 0 | number 1}}]`,
		`[{{x | strict | default "s"}}]`,
	}
	want := "[—]\n[n/a]\n[?]\n[NONE]\n[0.0]\n[s]"
	for _, x := range []any{nil, ""} {
		doc := docx.New()
		paras(doc, tags...)
		_, err := template.Execute(doc, map[string]any{"x": x}, template.Options{
			Funcs: map[string]template.Formatter{"strict": strict},
		})
		if err != nil {
			t.Fatalf("x=%#v: %v", x, err)
		}
		if got := bodyText(t, doc); got != want {
			t.Errorf("x=%#v: got %q, want %q", x, got, want)
		}
	}
}

// default absorbs only a failure on null or "": a bad value is still an
// error, and without a later default null still fails.
func TestFormatters_DefaultDoesNotHideBadValues(t *testing.T) {
	cases := []struct {
		tag  string
		x    any
		hint bool // the message points at default
	}{
		{`{{x | number 2 | default "—"}}`, "abc", false},
		{`{{x | date "2006" | default "—"}}`, "yesterday", false},
		{`{{x | number 2}}`, nil, true},
		{`{{x | number 2}}`, "", true},
		{`{{x | date "2006"}}`, nil, true},
		{`{{x | default "" | number 2}}`, nil, true},
	}
	for _, c := range cases {
		doc := docx.New()
		paras(doc, c.tag)
		_, err := template.Execute(doc, map[string]any{"x": c.x}, template.Options{})
		var te *template.Error
		if !errors.Is(err, template.ErrFormat) || !errors.As(err, &te) || len(te.Issues) != 1 {
			t.Errorf("%s with %#v: err = %v, want one ErrFormat", c.tag, c.x, err)
			continue
		}
		msg := te.Issues[0].Err.Error()
		if got := strings.Contains(msg, "default"); got != c.hint {
			t.Errorf("%s with %#v: message %q mentions default = %v, want %v", c.tag, c.x, msg, got, c.hint)
		}
	}
}

// A "." path outside every {{#each}} is a template error (review L9): it
// fails in both modes, wherever the tag is, whether or not the data renders
// it, and is reported once.
func TestDotPathOutsideLoop(t *testing.T) {
	cases := []struct {
		name  string
		build func(doc *docx.Document)
	}{
		{"value", func(d *docx.Document) { paras(d, "{{.name}}") }},
		{"item", func(d *docx.Document) { paras(d, "a {{.}} b") }},
		{"dropped branch", func(d *docx.Document) { paras(d, "{{#if x}}", "{{.name}}", "{{/if}}") }},
		{"rendered branch", func(d *docx.Document) { paras(d, "{{#if yes}}", "{{.name}}", "{{/if}}") }},
		{"else branch", func(d *docx.Document) { paras(d, "{{#if yes}}", "a", "{{else}}", "{{.name}}", "{{/if}}") }},
		{"with formatters", func(d *docx.Document) { paras(d, "{{#if x}}", `{{.n | number 2 | default "—"}}`, "{{/if}}") }},
		{"image", func(d *docx.Document) { paras(d, "{{#if x}}", "{{image .logo}}", "{{/if}}") }},
		{"paragraph condition", func(d *docx.Document) { paras(d, "{{#if .x}}", "a", "{{/if}}") }},
		{"unless", func(d *docx.Document) { paras(d, "{{#unless .x}}", "a", "{{/unless}}") }},
		{"loop list", func(d *docx.Document) { paras(d, "{{#each .items}}", "a", "{{/each}}") }},
		{"inline condition", func(d *docx.Document) { paras(d, "x {{#if .x}}a{{else}}b{{/if}} y") }},
		{"nested in dropped inline", func(d *docx.Document) { paras(d, "x {{#if x}}{{#if .y}}a{{/if}}{{/if}} y") }},
		{"row range", func(d *docx.Document) { table(d, [][]string{{"{{#if .x}}a", "b{{/if}}"}}) }},
		{"cell", func(d *docx.Document) { table(d, [][]string{{"{{#if x}}", "b{{/if}}"}, {"{{.c}}", "d"}}) }},
		{"header", func(d *docx.Document) {
			paras(d, "body")
			d.LastSection().SetHeader(docx.HeaderDefault).AddParagraph().AddRun("{{.h}}")
		}},
		{"core properties", func(d *docx.Document) {
			paras(d, "body")
			d.CoreProperties().SetTitle("{{.title}}")
		}},
	}
	for _, c := range cases {
		for _, mode := range []template.Mode{template.Strict, template.Lenient} {
			t.Run(fmt.Sprintf("%s/%v", c.name, mode), func(t *testing.T) {
				doc := docx.New()
				c.build(doc)
				_, err := template.Execute(doc, map[string]any{"yes": true}, template.Options{Mode: mode})
				var te *template.Error
				if !errors.As(err, &te) {
					t.Fatalf("err = %v, want a *template.Error", err)
				}
				if len(te.Issues) != 1 || !errors.Is(te.Issues[0].Err, template.ErrUnsupportedLocation) ||
					errors.Is(te.Issues[0].Err, template.ErrMissingKey) {
					t.Errorf("issues = %v, want one ErrUnsupportedLocation", te.Issues)
				}
			})
		}
	}
}

// "." paths inside loops are still fine, nested loops and loop-relative
// lists included.
func TestDotPathInsideLoop(t *testing.T) {
	doc := docx.New()
	paras(doc, "{{#each groups}}", "{{#if .show}}", "{{.name}}:", "{{#each .items}}", "{{.}} {{#if .}}+{{/if}}", "{{/each}}",
		"{{/if}}", "{{/each}}")
	mustExecute(t, doc, map[string]any{"groups": []any{
		map[string]any{"show": true, "name": "g", "items": []any{"a"}},
		map[string]any{"show": false},
	}})
	if got, want := bodyText(t, doc), "g:\na +"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A typed slice of images repeats a picture per item.
func TestConditions_ImageSlice(t *testing.T) {
	img := template.Image{Data: pngBytes(t, 2, 2, color.Black), AltText: "x"}
	doc := docx.New()
	paras(doc, "{{#each pics}}", "{{image .}}", "{{/each}}")
	mustExecute(t, doc, map[string]any{"pics": []template.Image{img, img}})
	if n := len(images(reopen(t, doc))); n != 2 {
		t.Errorf("%d images placed, want 2", n)
	}
}
