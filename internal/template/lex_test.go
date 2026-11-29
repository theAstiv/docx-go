package template

import (
	"errors"
	"reflect"
	"testing"
)

func TestLexTags(t *testing.T) {
	cases := []struct {
		in   string
		want []tag // only kind, block, path and text are compared
	}{
		{"no tags", nil},
		{"{{name}}", []tag{{kind: tagValue, path: "name", text: "{{name}}"}}},
		{"Dear {{ client.name }},", []tag{{kind: tagValue, path: "client.name", text: "{{ client.name }}"}}},
		{"{{.}} and {{.field.sub}}", []tag{
			{kind: tagValue, path: ".", text: "{{.}}"},
			{kind: tagValue, path: ".field.sub", text: "{{.field.sub}}"},
		}},
		{"{{#each threats}}", []tag{{kind: tagOpen, block: "each", path: "threats", text: "{{#each threats}}"}}},
		{"{{#if  .has_fix }}{{/if}}", []tag{
			{kind: tagOpen, block: "if", path: ".has_fix", text: "{{#if  .has_fix }}"},
			{kind: tagClose, block: "if", text: "{{/if}}"},
		}},
		{"{{#unless x}}{{/unless}}", []tag{
			{kind: tagOpen, block: "unless", path: "x", text: "{{#unless x}}"},
			{kind: tagClose, block: "unless", text: "{{/unless}}"},
		}},
		{"{{image logo}}", []tag{{kind: tagImage, path: "logo", text: "{{image logo}}"}}},
		// image alone is the value of the key "image".
		{"{{image}}", []tag{{kind: tagValue, path: "image", text: "{{image}}"}}},
		{"{{ image }}", []tag{{kind: tagValue, path: "image", text: "{{ image }}"}}},
		{"{{image.src}}", []tag{{kind: tagValue, path: "image.src", text: "{{image.src}}"}}},
		{"{{else}}", []tag{{kind: tagElse, text: "{{else}}"}}},
		{"{{ else }}", []tag{{kind: tagElse, text: "{{ else }}"}}},
		{"{{.else}}", []tag{{kind: tagValue, path: ".else", text: "{{.else}}"}}},
		{"a }} b", nil},
		{"{{a}}}", []tag{{kind: tagValue, path: "a", text: "{{a}}"}}},
		{"{{kebab-case_2}}", []tag{{kind: tagValue, path: "kebab-case_2", text: "{{kebab-case_2}}"}}},
	}
	for _, c := range cases {
		got, bad := lexTags(c.in)
		if len(bad) != 0 {
			t.Errorf("lexTags(%q): unexpected bad tags %+v", c.in, bad)
			continue
		}
		if len(got) != len(c.want) {
			t.Errorf("lexTags(%q) = %d tags, want %d: %+v", c.in, len(got), len(c.want), got)
			continue
		}
		for i := range got {
			g, w := got[i], c.want[i]
			if g.kind != w.kind || g.block != w.block || g.path != w.path || g.text != w.text {
				t.Errorf("lexTags(%q)[%d] = %+v, want %+v", c.in, i, g, w)
			}
			if c.in[g.start:g.end] != g.text {
				t.Errorf("lexTags(%q)[%d]: offsets [%d,%d) give %q, want %q", c.in, i, g.start, g.end, c.in[g.start:g.end], g.text)
			}
		}
	}
}

func TestLexTags_Bad(t *testing.T) {
	cases := []struct {
		in   string
		want error
	}{
		{"{{name", ErrMalformedTag},
		{"{{}}", ErrMalformedTag},
		{"{{ }}", ErrMalformedTag},
		{"{{1abc}}", ErrMalformedTag},
		{"{{a..b}}", ErrMalformedTag},
		{"{{a.}}", ErrMalformedTag},
		{"{{#for x}}", ErrMalformedTag},
		{"{{#each}}", ErrMalformedTag},
		{"{{/while}}", ErrMalformedTag},
		{"{{a {{b}}", ErrMalformedTag},
		{"{{{x}}}", ErrMalformedTag},
		{"{{na" + string(barrierBreak) + "me}}", ErrMalformedTag},
		{"{{na" + string(barrierBoundary) + "me}}", ErrSplitAcrossBoundary},
		{`{{x | }}`, ErrMalformedTag},
		{`{{x || upper}}`, ErrMalformedTag},
		{`{{x | date "2006}}`, ErrMalformedTag},
		{`{{x | date “2006}}`, ErrMalformedTag},
		{`{{x | number two}}`, ErrMalformedTag},
		{`{{x | number NaN}}`, ErrMalformedTag},
		{`{{x | 9lives}}`, ErrMalformedTag},
		{`{{x | kebab-name}}`, ErrMalformedTag},
		{`{{x | date "a""b"}}`, ErrMalformedTag},
		{`{{#if x | upper}}`, ErrMalformedTag},
		{`{{image logo | upper}}`, ErrMalformedTag},
		{`{{ | upper}}`, ErrMalformedTag},
	}
	for _, c := range cases {
		tags, bad := lexTags(c.in)
		if len(tags) != 0 || len(bad) != 1 {
			t.Errorf("lexTags(%q) = %d tags, %d bad; want 0 and 1", c.in, len(tags), len(bad))
			continue
		}
		if !errors.Is(bad[0].err, c.want) {
			t.Errorf("lexTags(%q) error = %v, want %v", c.in, bad[0].err, c.want)
		}
	}
}

// "}}" inside a quoted formatter argument does not end the tag (review L7).
func TestLexTags_BracesInQuotes(t *testing.T) {
	cases := []struct {
		in   string
		args []any // of the first tag's only call
		n    int   // tags found
	}{
		{`{{x | default "}}"}}`, []any{"}}"}, 1},
		{`{{x | default "a}}b" | upper}} and {{y}}`, []any{"a}}b"}, 2},
		{"{{x | default “}}”}}", []any{"}}"}, 1},
		{"{{x | default „}}“}}", []any{"}}"}, 1},
		{"{{x | default «}}»}}", []any{"}}"}, 1},
		{`{{x | default 'it}}s'}}`, []any{"it}}s"}, 1},
		{`{{x | default "{"}}`, []any{"{"}, 1},
	}
	for _, c := range cases {
		tags, bad := lexTags(c.in)
		if len(bad) != 0 || len(tags) != c.n {
			t.Errorf("lexTags(%q) = %+v, bad %+v; want %d tags", c.in, tags, bad, c.n)
			continue
		}
		if got := tags[0].calls[0].args; !reflect.DeepEqual(got, c.args) {
			t.Errorf("lexTags(%q) args = %q, want %q", c.in, got, c.args)
		}
		if c.in[tags[0].start:tags[0].end] != tags[0].text {
			t.Errorf("lexTags(%q): offsets do not give the tag text", c.in)
		}
	}
}

// An unclosed quote is a malformed tag that ends at the first "}}", so it
// does not swallow the tags after it; quotes before the first "|" are not
// quotes at all (review L7).
func TestLexTags_UnclosedQuote(t *testing.T) {
	cases := []struct {
		in       string
		wantBad  string // the bad tag's text
		wantTags []string
	}{
		{`{{x | default "a}}`, `{{x | default "a}}`, nil},
		{`{{x | default "a}} then {{y}}`, `{{x | default "a}}`, []string{"y"}},
		{`{{x | default "a}} {{y | default "b}}`, `{{x | default "a}}`, nil},
		{`{{it's}} and {{y}}`, `{{it's}}`, []string{"y"}},
		{"{{x | default “a}} " + string(barrierBoundary) + "”}}", "{{x | default “a}}", nil},
		{`{{x | default "a {{y}}"}}`, `{{x | default "a {{y}}`, nil},
	}
	for _, c := range cases {
		tags, bad := lexTags(c.in)
		if len(bad) == 0 || bad[0].text != c.wantBad || !errors.Is(bad[0].err, ErrMalformedTag) {
			t.Errorf("lexTags(%q) bad = %+v, want first %q", c.in, bad, c.wantBad)
		}
		var paths []string
		for _, tg := range tags {
			paths = append(paths, tg.path)
		}
		if !reflect.DeepEqual(paths, c.wantTags) {
			t.Errorf("lexTags(%q) tags = %q, want %q", c.in, paths, c.wantTags)
		}
	}
}

// A malformed tag does not hide the well-formed tags after it.
func TestLexTags_ContinuesAfterBad(t *testing.T) {
	tags, bad := lexTags("{{1x}} then {{ok}}")
	if len(bad) != 1 || len(tags) != 1 || tags[0].path != "ok" {
		t.Errorf("got tags %+v, bad %+v", tags, bad)
	}
}
