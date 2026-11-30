# Architecture

## Three-layer model

```
┌─────────────────────────────────────────┐
│  docx/                                  │  Public proxy layer
│  Paragraph, Run, Font, Table, …         │  No encoding/xml
└────────────────┬────────────────────────┘
                 │ refs
┌────────────────▼────────────────────────┐
│  internal/parts/                        │  Part + package layer
│  DocumentPart, StylesPart, …            │  OPC graph, ZIP
└────────────────┬────────────────────────┘
                 │ refs
┌────────────────▼────────────────────────┐
│  internal/oxml/                         │  Element layer
│  CT_P, CT_R, CT_PPr, CT_RPr, …         │  XSD mirror
│  MarshalXML / UnmarshalXML              │
└─────────────────────────────────────────┘
```

### `internal/oxml/` — element layer

Pure XSD mirror.  One file per OOXML complex type.  Owns `MarshalXML` /
`UnmarshalXML`.  Knows nothing about files, ZIPs, or the public API.

Sub-packages:

| Package | Purpose |
|---|---|
| `wml/` | WordprocessingML `CT_*` types |
| `dml/` | DrawingML `CT_*` types |
| `common/` | Shared simple types (`OnOff`, measures) |
| `ns/` | Namespace URI → prefix table; `Qn()` helper |
| `registry/` | `Register` / `New` dispatcher |
| `raw/` | `RawElement` token-stream passthrough |
| `order/` | `InsertAt`, `RemoveAt`, `FindByQName` |
| `roundtrip/` | Generic `Verify[T]` test helper |
| `internal/nsfix/` | `encoding/xml` namespace bug workaround |

### `internal/parts/` — part + package layer

Owns the OPC graph: which parts exist, their content types, their
relationships, the ZIP.  One type per part (`DocumentPart`, `StylesPart`,
`HeaderPart`, …).

### `internal/opc/` — OPC primitives

ZIP read/write, `[Content_Types].xml`, `.rels` files.  Imports only stdlib.

### `docx/` — public proxy layer

Holds refs to oxml elements via parts.  Property-style getters/setters.
**Zero `encoding/xml` imports** — enforced by `forbidigo` lint.

---

## Extensibility primitives

### Element registry

```go
registry.Register(ns.Qn("w14:foo"), func() registry.Element { return &CT_Foo{} })
```

Adding a new element = one struct + one `Register` call.  No core changes.

### Unknown-element passthrough (`RawElement`)

Every container holds:

```go
Extras []*raw.RawElement
```

`RawElement` captures the token stream on unmarshal and replays it on
marshal.  This closes the class of "open, save unchanged, file is now broken"
bugs found in godocx.

### Ordered-insertion helpers

The schema is `xs:sequence`.  Per-`CT_*` schema-position maps live next to
each type:

```go
// in internal/oxml/wml/ppr.go
var pPrChildOrder = map[xml.Name]int{
    ns.Qn("w:pStyle"):        0,
    ns.Qn("w:keepNext"):      1,
    // ...
}
```

`order.InsertAt` uses these maps to insert children at the correct position.

---

## Round-trip safety rule

Every `oxml` type ships **all three** in the same PR:

1. `MarshalXML`
2. `UnmarshalXML`
3. A round-trip test (`roundtrip.Verify[T]`)

CI enforces this with `go test -tags=roundtripaudit`.

---

## Import boundary enforcement

`depguard` in `.golangci.yml` machine-enforces:

- `internal/opc/**` must not import `internal/oxml`, `internal/parts` or `docx`
- `internal/oxml/**` must not import `internal/parts`, `internal/opc` or `docx`
- `docx/**` may import `internal/parts`, `internal/oxml/wml` (element
  construction only), `internal/oxml/docprops` (core property names) and
  `internal/textmerge` (`Document.Replace`); it must not import any other
  `internal/oxml` sub-package, `internal/opc` or `encoding/xml`
- `internal/template/**` must not import `internal/parts`, `internal/opc` or
  `docx` (see [Templating](#templating))
- `internal/textmerge/**` must not import `internal/parts`, `internal/opc`,
  `docx` or `internal/template`: it works on wml trees and is shared by the
  template engine and `docx`

`forbidigo` additionally bans `encoding/xml` from `docx/**`.

Without these guards the architecture is social, not mechanical.  Each rule
is checked by planting a violation: a glob that matches no files fails
silently (the `docx/` rule once never fired because `**/docx/**/*.go` needs a
directory below `docx/`).

---

## Templating

```
docx/template/          public API: Execute, Options, Issue, Error
   │
   ├── docx/internal/bridge/   function variables set by docx in init():
   │                           the document's stories, the unparsed note parts
   └── internal/template/      engine over []wml.BlockElement
          └── internal/textmerge/   merges text Word split across runs;
                                    finds TOC field results (shared with docx)
```

The engine works on WordprocessingML block trees only, so it cannot reach the
package graph.  `docx/template` gets the document's stories (body, headers,
footers) through `docx/internal/bridge`, which `docx` fills in at init time.
Being internal to `docx/`, the bridge adds nothing to the public API.

`Execute` runs in four steps per story: copy the blocks (`wml.Clone`),
normalise split tags (`textmerge.Flatten` / `Collapse`), expand blocks and fill values, then swap the copies in.
Any error-severity issue skips the swap, so a failed call leaves the
document unchanged.

### Design decisions

| Decision | Why |
|---|---|
| Syntax `{{path}}`, `{{#each}}`, `{{#if}}`, `{{#unless}}`; `{{.field}}` and `{{.}}` inside loops; paths without a leading `.` always start at the root data | Familiar to template authors; one unambiguous lookup rule |
| Data is `map[string]any`, JSON-shaped; no struct reflection | Matches `json.Unmarshal` output |
| A `.` path outside every `{{#each}}` is `ErrUnsupportedLocation` in both modes (`engine.outsideLoop`), checked before lookup in value, image and block tags, so the data-free structure check (which visits loop bodies in a loop scope) reports it in every branch; execution reports it again where it renders and `dedupe` keeps one | It is a mistake in the template, not missing data: reporting it as a missing key made it a Lenient warning, and silent in a branch the data dropped |
| Conditions see the value through `Options.Adapt`, as value tags do: nil (a nil pointer, map or slice too), `false`, `""`, zero, a rich value without text and an empty list or map are false. Any Go slice or array is a list for `{{#each}}` (`reflect` on the slice only, never on structs), and a list is truthy exactly when it has items | A nil `*Image` was true, so `{{#if logo}}{{image logo}}{{/if}}` failed on the data it exists for. Truthiness and iterability must agree, and `[]template.Image` is the natural way to pass a gallery |
| Values are plain text: written through the encoder (escaped), `\n` → `w:br`, `\t` → `w:tab`, numbers as written (`strconv.FormatFloat(v, 'f', -1, 64)`) | No markup injection; JSON numbers are `float64` and must not print as `3e+00` |
| Block tags sit alone in a paragraph, or at row edges: open at the start of a row's first cell, close at the end of the last cell of the same or a later row | Keeps the template row readable in Word with no throwaway marker rows. Anything else is `ErrMisplacedBlock` |
| `{{#if}}`/`{{#unless}}` tags that pair inside one inline container (a paragraph's own children, or one hyperlink's) are an inline range: `textmerge.DeleteRanges` removes the tags and the branches not taken in one pass. A range may remove text and whole elements (tabs, breaks, drawings, hyperlinks, fields, content controls, tracked changes); `CanDelete` refuses one whose removed marks (`wml.MarksIn`) are not balanced fields with no orphaned bookmark or comment partner, or that holds a note or comment reference. Removed bookmarks still referenced (`wml.ReferencedBookmarks`) are a warning. An edge tag that pairs in its own paragraph is inline, not a row range, unless the range has no `{{else}}` and fills a one-paragraph row | One more placement for the common "a word or two depends on the data" case. The one-paragraph-row exception keeps existing one-column row loops working |
| A tag split across runs collapses into the run holding `{{` (its formatting wins). `w:proofErr` and `w:lastRenderedPageBreak` inside a tag are dropped and `_GoBack` is moved before it; any other boundary (field, bookmark, hyperlink edge, content control, tracked change) is `ErrSplitAcrossBoundary` | These are the splits Word actually produces. Merging only moves text between `w:t` nodes, so paragraph text never changes |
| `Strict` (default) collects every missing key into one `*template.Error`; `Lenient` writes `""` and warns. Structural template errors fail in both modes. A missing `#if` key is false; a missing `#each` list is a missing key, unless the block has an `{{else}}` | A broken template is a template bug; an absent optional section is normal data, but a mistyped list name must not silently print nothing. An `{{else}}` is the author saying what "no items" looks like, so a missing list there is no longer silent |
| Formatters use pipes, `{{path \| name arg…}}`, chained left to right. Arguments are quoted strings (straight or Word's curly quotes) or numbers. Built-ins: `upper`, `lower`, `default`, `number`, `currency`, `date`. Unknown names and bad built-in arguments are template errors, checked on every tag; a value a formatter rejects is `ErrFormat` (Strict fails, Lenient warns) | The path stays first, so `Placeholders` still reports it. Word replaces `"` with curly quotes as the author types. No locale tables: local rules go in `Options.Funcs` |
| A formatter that fails on `null` or `""` hands over to the first `default` after it in the pipe, which supplies its argument; the formatters after the default run on that. Other failures, and failures with no later `default`, are `ErrFormat` as before. `number`, `currency` and `date` say "no value; add a default to the pipe" for `null`/`""` | `{{x \| number 2 \| default "—"}}` already worked for a missing key (the engine skips non-default formatters); it must work for the other two values `default` exists for. Absorbing only empty input keeps bad data (`"abc"`) visible |
| `number`/`currency` round half away from zero on the decimal value (`json.Number` and strings exactly, `float64` through its shortest decimal form, via `math/big.Rat`) | Money must round the way people expect: `2.675` → `2.68`, not the `2.67` a float gives |
| Formatters use pipes, `{{path \| name arg…}}`, chained left to right. Arguments are quoted strings (straight quotes, or the quotes Word's autocorrect types in any language: `“…”`, `„…“`, `„…”`, `«…»`, `»…«`, `”…”` and their single forms; no-break spaces just inside guillemets are dropped) or numbers. Built-ins: `upper`, `lower`, `default`, `number`, `currency`, `date`. Unknown names and bad built-in arguments are template errors, checked on every tag; a value a formatter rejects is `ErrFormat` (Strict fails, Lenient warns) | The path stays first, so `Placeholders` still reports it. Word replaces `"` with curly quotes as the author types. No locale tables: local rules go in `Options.Funcs` |
| `number`/`currency` round half away from zero on the decimal value (`json.Number` and strings exactly, `float64` through its shortest decimal form). The rounding works on the digit string: only the first digit after the cut decides it | Money must round the way people expect: `2.675` → `2.68`, not the `2.67` a float gives. An exact rational (`math/big.Rat`) cost time in the exponent, about 17 ms for `1e-999999`. Digit rounding costs time in the length of the text |
| Image values: `{{image path}}` with a `template.Image`. The engine cannot reach the package, so `docx/template` passes `Options.Adapt` (public value types → `itemplate.ImageValue`) and `Options.Hooks.AddImage` (through the bridge to `docx.newPicture`, the code `Run.AddImage` uses). Before the first image, `parts.Package.Snapshot` records the opc parts, relationships, content types, media index and styles; a failed `Execute` calls `Restore` | Keeps `docx.EMU` in the public type and `docx` out of the engine (depguard). The snapshot is taken lazily, so templates without images pay nothing, and part bytes are never changed in place, so it costs one map copy |
| Rich-text values: `template.Rich` → `itemplate.RichValue` through `Adapt`. `fillRun` returns `[]InlineElement`: a `runSplitter` keeps the run's identity until a rich value splits it, then spreads its content over copies of the run (properties and attributes) around the inserted runs. A link goes through `Hooks.AddLink` → `docx.templateHyperlink` (URL rules, relationship, Hyperlink style) under the same lazy snapshot as images | A typed value keeps the no-markup-injection rule. Splitting only when needed leaves every other run untouched, so round-trips of templates without rich values are unchanged |
| Inside a pipe the value stays in the caller's types: formatters from `Options.Funcs` get it unadapted, built-ins get `Adapt(v)`, and the pipe's result is adapted once at the end | A caller's formatter must be able to name what it receives (`template.Rich`, not `itemplate.RichValue`) and to return a `template.Rich` that is written as runs |
| `{{else}}` is a keyword (`{{.else}}` still names a field). It sits where other block tags do: alone in a paragraph, or at the start of a later row's first cell, which begins the else rows. At most one per block; one outside a block is `ErrMisplacedBlock` | One placement rule for every block tag. An else in the opening row would split a row between branches |
| Copies made by `{{#each}}` drop `w14:paraId`/`w14:textId`, the drawing ids `wp14:anchorId`/`wp14:editId`, and bookmarks (the first copy keeps them), get fresh `wp:docPr` ids, and lose comment anchors (with a warning). The fix-ups run as a token filter inside `wml.CloneWith`, so they reach raw content too | Duplicate bookmark and drawing ids are known causes of Word's "unreadable content" warning; duplicate paraIds are invalid |
| In content Word stores raw (content controls, text boxes, tracked changes), each group of sibling `w:p`, and the runs of an inline container such as a paragraph-level content control, is parsed into typed paragraphs, merged and filled like body text, then written back. Block tags there fail. Each footnote and endnote is a story of its own (since v0.6.0); comments are unparsed: `Execute` warns if they contain `{{` | Word's own cover pages showed that tags there are split as freely as in the body (`{{` + `report.title` + `}}` in three runs); the round-trip rule makes typing and writing back lossless |
| Value tags in the parts data-bound content controls read from (`docProps/core.xml`, `customXml/item*.xml`) are filled too, from the root data. Only text nodes change; every other byte is copied | Typing a tag into a bound control (a cover page's Title) makes Word store it in the bound part as well, and Word re-syncs the control from that part on open: filling only the visible text would show the tag again. Re-encoding these parts with `encoding/xml` would mangle their prefixes |
| Text inside a table of contents (a `TOC`, `INDEX` or `TOA` field's result, tracked across paragraphs) is not template text: not filled, not reported. `Execute` warns when such a TOC holds tags and the document does not ask Word to update fields on open | A TOC repeats every heading verbatim, so a heading `{{.id}}` inside a loop also appears above the loop, where it cannot resolve. Word rebuilds the TOC from the filled headings when fields update |
| A cell keeps a closing paragraph only if it had one before expansion; an emptied table is removed (warning) | `w:tc` needs a block and Word wants it to end with a paragraph, but a cell that already ended with a nested table must stay as it was |
| `CT_P` and `CT_R` keep their attributes (`w:rsid*`, `w14:paraId`) | Word templates carry them on nearly every element; dropping them broke "unknown content round-trips untouched" |

---

## OPC package graph

```
[Content_Types].xml     ← extension + per-part content types
_rels/.rels             ← package-level relationships
word/document.xml       ← root document part
word/_rels/document.xml.rels
  → word/styles.xml     (styles)
  → word/settings.xml   (settings)
  → word/numbering.xml  (numbering)
  → word/header1.xml    (header)
  → word/footer1.xml    (footer)
  → word/media/image1.* (image)       [Phase 3]
```
