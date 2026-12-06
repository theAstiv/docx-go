package template_test

import (
	"bytes"
	"errors"
	"image/color"
	"regexp"
	"strings"
	"testing"

	"github.com/theAstiv/docx-go/docx"
	"github.com/theAstiv/docx-go/docx/template"
)

// doc returns a new document whose body holds one paragraph per text.
func newDoc(texts ...string) *docx.Document {
	d := docx.New()
	paras(d, texts...)
	return d
}

func executeWith(t *testing.T, doc *docx.Document, data map[string]any, inc map[string]*docx.Document) []template.Issue {
	t.Helper()
	warnings, err := template.Execute(doc, data, template.Options{Includes: inc})
	if err != nil {
		t.Fatal(err)
	}
	return warnings
}

func TestInclude_Basic(t *testing.T) {
	doc := newDoc("Intro", "{{> terms}}", "End")
	terms := newDoc("Terms for {{client}}", "Second clause")
	executeWith(t, doc, map[string]any{"client": "ACME"}, map[string]*docx.Document{"terms": terms})
	if got, want := bodyText(t, doc), "Intro\nTerms for ACME\nSecond clause\nEnd"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// The included document is read, never changed.
	if got := strings.Join(texts(terms.Body()), "\n"); got != "Terms for {{client}}\nSecond clause" {
		t.Errorf("included document changed: %q", got)
	}
}

func TestInclude_SpacesAroundTag(t *testing.T) {
	doc := newDoc("  {{>  terms }} ")
	executeWith(t, doc, nil, map[string]*docx.Document{"terms": newDoc("T")})
	if got := bodyText(t, doc); got != "T" {
		t.Errorf("got %q", got)
	}
}

func TestInclude_InLoopUsesItemScope(t *testing.T) {
	doc := newDoc("{{#each items}}", "{{> row}}", "{{/each}}")
	row := newDoc("{{.name}} costs {{.price}}{{#if .sale}} (sale){{/if}}")
	executeWith(t, doc, map[string]any{"items": []any{
		map[string]any{"name": "Pen", "price": 2, "sale": true},
		map[string]any{"name": "Ink", "price": 5},
	}}, map[string]*docx.Document{"row": row})
	if got, want := bodyText(t, doc), "Pen costs 2 (sale)\nInk costs 5"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestInclude_DroppedBranchCopiesNothing(t *testing.T) {
	doc := newDoc("A", "{{#if show}}", "{{> extra}}", "{{/if}}", "B")
	extra := newDoc("styled")
	extra.Styles().AddParagraphStyle("ExtraStyle", "Extra Style", docx.StyleOptions{})
	for p := range extra.Body().Paragraphs() {
		p.Format().SetStyle("ExtraStyle")
	}
	executeWith(t, doc, map[string]any{"show": false}, map[string]*docx.Document{"extra": extra})
	out := reopen(t, doc)
	if got := strings.Join(texts(out.Body()), "\n"); got != "A\nB" {
		t.Errorf("got %q", got)
	}
	if out.Styles().ByID("ExtraStyle") != nil {
		t.Error("a dropped include copied its style")
	}

	// Rendered, the style comes along.
	doc = newDoc("{{> extra}}")
	executeWith(t, doc, nil, map[string]*docx.Document{"extra": extra})
	if reopen(t, doc).Styles().ByID("ExtraStyle") == nil {
		t.Error("the included content's style was not copied")
	}
}

func TestInclude_Nested(t *testing.T) {
	doc := newDoc("{{> a}}")
	a := newDoc("a1", "{{> b}}", "a2")
	b := newDoc("b {{x}}")
	executeWith(t, doc, map[string]any{"x": 1}, map[string]*docx.Document{"a": a, "b": b})
	if got := bodyText(t, doc); got != "a1\nb 1\na2" {
		t.Errorf("got %q", got)
	}
}

func TestInclude_InTableCell(t *testing.T) {
	doc := docx.New()
	table(doc, [][]string{{"{{> cell}}", "x"}})
	cell := docx.New()
	paras(cell, "in cell")
	cell.Body().AddTable(1, 1, docx.TableOptions{})
	executeWith(t, doc, nil, map[string]*docx.Document{"cell": cell})
	out := reopen(t, doc)
	got := cellText(out.Body(), 0, 0)
	if !strings.HasPrefix(got, "in cell") {
		t.Errorf("cell text %q", got)
	}
	// The included content ends with a table; the cell must still end with
	// a paragraph, or Word reports the file as unreadable.
	saved := documentXML(t, save(t, out))
	if !regexp.MustCompile(`</(w:)?tbl><(w:)?p\b[^>]*/?>(</(w:)?p>)?</(w:)?tc>`).MatchString(saved) {
		t.Errorf("the cell does not end with a paragraph:\n%s", saved)
	}
}

func TestInclude_Errors(t *testing.T) {
	cyc := map[string]*docx.Document{"a": newDoc("{{> b}}"), "b": newDoc("{{> a}}")}
	self := map[string]*docx.Document{}
	self["me"] = newDoc("x", "{{> me}}")
	deep := map[string]*docx.Document{}
	for i := range 10 {
		deep[string(rune('a'+i))] = newDoc("{{> " + string(rune('a'+i+1)) + "}}")
	}
	deep["k"] = newDoc("bottom")
	for _, tc := range []struct {
		name     string
		body     []string
		includes map[string]*docx.Document
		want     error
		detail   string
	}{
		{"missing", []string{"{{> nope}}"}, nil, template.ErrInclude, `no document named "nope"`},
		{"missing in dropped branch", []string{"{{#if no}}", "{{> nope}}", "{{/if}}"}, nil, template.ErrInclude, "nope"},
		{"cycle", []string{"{{> a}}"}, cyc, template.ErrInclude, "a > b > a"},
		{"self", []string{"{{> me}}"}, self, template.ErrInclude, "me > me"},
		{"too deep", []string{"{{> a}}"}, deep, template.ErrInclude, "more than 8 deep"},
		{"not alone", []string{"see {{> a}}"}, cyc, template.ErrMisplacedBlock, "alone in its paragraph"},
		{"bad name", []string{"{{> a b}}"}, nil, template.ErrMalformedTag, "invalid include name"},
		{"formatter", []string{"{{> a | upper}}"}, nil, template.ErrMalformedTag, "formatters"},
		{"empty", []string{"{{>}}"}, nil, template.ErrMalformedTag, "needs a name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, mode := range []template.Mode{template.Strict, template.Lenient} {
				doc := newDoc(tc.body...)
				before := save(t, doc)
				_, err := template.Execute(doc, map[string]any{}, template.Options{Mode: mode, Includes: tc.includes})
				if !errors.Is(err, tc.want) {
					t.Fatalf("mode %d: got %v, want %v", mode, err, tc.want)
				}
				if !strings.Contains(err.Error(), tc.detail) {
					t.Errorf("mode %d: %v does not mention %q", mode, err, tc.detail)
				}
				if !bytes.Equal(save(t, doc), before) {
					t.Errorf("mode %d: a failed Execute changed the document", mode)
				}
			}
		})
	}
}

func TestInclude_InHeaderIsUnsupported(t *testing.T) {
	doc := newDoc("body")
	doc.LastSection().SetHeader(docx.HeaderDefault).SetText("{{> h}}")
	_, err := template.Execute(doc, nil, template.Options{Includes: map[string]*docx.Document{"h": newDoc("x")}})
	if !errors.Is(err, template.ErrUnsupportedLocation) {
		t.Fatalf("got %v", err)
	}
}

func TestInclude_ParagraphWithSectionBreak(t *testing.T) {
	doc := docx.New()
	p := doc.Body().AddParagraph()
	p.AddRun("{{> x}}")
	p.AddSectionBreak()
	paras(doc, "after")
	_, err := template.Execute(doc, nil, template.Options{Includes: map[string]*docx.Document{"x": newDoc("x")}})
	if !errors.Is(err, template.ErrMisplacedBlock) {
		t.Fatalf("got %v", err)
	}
}

func TestInclude_FailureRestoresPackage(t *testing.T) {
	doc := newDoc("{{> rich}}", "{{missing}}")
	before := save(t, doc)
	rich := newDoc("styled")
	rich.Styles().AddParagraphStyle("RichStyle", "Rich Style", docx.StyleOptions{})
	for p := range rich.Body().Paragraphs() {
		p.Format().SetStyle("RichStyle")
		p.AddFootnote("note")
	}
	_, err := template.Execute(doc, nil, template.Options{Includes: map[string]*docx.Document{"rich": rich}})
	if !errors.Is(err, template.ErrMissingKey) {
		t.Fatalf("got %v", err)
	}
	if !bytes.Equal(save(t, doc), before) {
		t.Error("a failed Execute left the include's styles, notes or namespaces in the document")
	}
}

func TestInclude_Footnotes(t *testing.T) {
	doc := newDoc("{{#each people}}", "{{> card}}", "{{/each}}")
	card := docx.New()
	p := card.Body().AddParagraph()
	p.AddRun("{{.name}}")
	p.AddFootnote("born {{.year}}")
	executeWith(t, doc, map[string]any{"people": []any{
		map[string]any{"name": "Ada", "year": 1815},
		map[string]any{"name": "Alan", "year": 1912},
	}}, map[string]*docx.Document{"card": card})
	out := reopen(t, doc)
	var notes []string
	for n := range out.Footnotes() {
		notes = append(notes, n.Text())
	}
	got := strings.Join(notes, "|")
	if !strings.Contains(got, "born 1815") || !strings.Contains(got, "born 1912") {
		t.Errorf("footnotes %q: each copy should have its own note, filled from its item", got)
	}
}

func TestInclude_UniqueIDs(t *testing.T) {
	doc := newDoc("{{#each n}}", "{{> pic}}", "{{/each}}", "{{> pic}}")
	if _, err := doc.Body().AddParagraph().AddBookmark("Logo"); err != nil {
		t.Fatal(err)
	}
	pic := docx.New()
	p := pic.Body().AddParagraph()
	if _, err := p.AddBookmark("logo"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.AddRun("").AddImage(bytes.NewReader(pngBytes(t, 4, 4, color.Black)), docx.ImageOptions{AltText: "logo"}); err != nil {
		t.Fatal(err)
	}
	executeWith(t, doc, map[string]any{"n": []any{1, 2, 3}}, map[string]*docx.Document{"pic": pic})
	out := reopen(t, doc)
	xml := documentXML(t, save(t, out))
	ids := map[string]bool{}
	for _, m := range regexp.MustCompile(`<(\w+:)?docPr\b[^>]*\bid="(\d+)"`).FindAllStringSubmatch(xml, -1) {
		if ids[m[2]] {
			t.Errorf("duplicate wp:docPr id %s", m[2])
		}
		ids[m[2]] = true
	}
	if len(ids) != 4 {
		t.Errorf("%d pictures, want 4", len(ids))
	}
	names := map[string]bool{}
	for b := range out.Bookmarks() {
		k := strings.ToLower(b.Name())
		if names[k] {
			t.Errorf("duplicate bookmark name %q", b.Name())
		}
		names[k] = true
	}
	if len(names) != 5 {
		t.Errorf("bookmarks %v, want 5 (the template's and one per include)", names)
	}
}

func TestInclude_LenientMissingKeyInIncluded(t *testing.T) {
	doc := newDoc("{{> x}}")
	warnings, err := template.Execute(doc, nil, template.Options{Mode: template.Lenient,
		Includes: map[string]*docx.Document{"x": newDoc("v={{v}}")}})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || !errors.Is(warnings[0].Err, template.ErrMissingKey) {
		t.Fatalf("warnings %v", warnings)
	}
	if !strings.Contains(warnings[0].Location.Path, "include(x)") {
		t.Errorf("location %q does not name the include", warnings[0].Location)
	}
}

func TestInclude_StructureCheckedInDroppedBranch(t *testing.T) {
	doc := newDoc("{{#if no}}", "{{> broken}}", "{{/if}}")
	_, err := template.Execute(doc, nil, template.Options{
		Includes: map[string]*docx.Document{"broken": newDoc("{{#if x}}")}})
	if !errors.Is(err, template.ErrUnbalancedBlock) {
		t.Fatalf("got %v", err)
	}
}

func TestInclude_CountsTowardMaxCopies(t *testing.T) {
	doc := newDoc("{{#each n}}", "{{> three}}", "{{/each}}")
	_, err := template.Execute(doc, map[string]any{"n": []any{1, 2, 3, 4}}, template.Options{
		MaxCopies: 5, Includes: map[string]*docx.Document{"three": newDoc("1", "2", "3")}})
	if !errors.Is(err, template.ErrOutputLimit) {
		t.Fatalf("got %v", err)
	}
}

func TestInclude_Placeholders(t *testing.T) {
	ps, err := template.Placeholders(newDoc("{{> terms}}"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || ps[0].Kind != "include" || ps[0].Path != "terms" {
		t.Errorf("got %+v", ps)
	}
}

func TestInclude_DocumentIncludedTwice(t *testing.T) {
	doc := newDoc("{{> x}}", "{{> x}}")
	executeWith(t, doc, map[string]any{"v": "!"}, map[string]*docx.Document{"x": newDoc("x{{v}}")})
	if got := bodyText(t, doc); got != "x!\nx!" {
		t.Errorf("got %q", got)
	}
}
