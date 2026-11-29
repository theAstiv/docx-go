package template_test

import (
	"image/color"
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
