# docx-go

[![Go Reference](https://pkg.go.dev/badge/github.com/theAstiv/docx-go.svg)](https://pkg.go.dev/github.com/theAstiv/docx-go)
[![CI](https://github.com/theAstiv/docx-go/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/theAstiv/docx-go/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/theAstiv/docx-go)](https://goreportcard.com/report/github.com/theAstiv/docx-go)
[![Release](https://img.shields.io/github/v/release/theAstiv/docx-go)](https://github.com/theAstiv/docx-go/releases)
[![License: Apache-2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)

A permissively-licensed Go library for creating, reading, and modifying `.docx`
(OOXML WordprocessingML) files, without losing unknown content.

**Status: v0.6.0.** Build reports from scratch (images, floating and SVG pictures, hyperlinks, styled tables, footnotes, page numbers, a table of contents), fill Word templates from JSON data (loops, conditions with `{{else}}`, formatters, pictures, formatted text and included documents), or edit existing documents (remove and insert content, find and replace, plain text, document properties, append or insert other documents). Every document the library generates, and every template it fills, passes the OOXML schema validator and opens without a "Repaired document" prompt in Word, LibreOffice and Google Docs. **Pre-1.0:** the API may still change between minor versions; see the [changelog](CHANGELOG.md).

---

## Install

```sh
go get github.com/theAstiv/docx-go@v0.6.0
```

Requires Go ≥ 1.23.

## Quick start

```go
doc := docx.New()
h1 := doc.Styles().EnsureBuiltin(docx.StyleHeading1) // adds Word's Heading 1 if missing
p := doc.Body().AddParagraph()
p.Format().SetStyle(h1.ID()) // use the returned ID: a template may name it differently
p.AddRun("Hello, ").Font().SetBold(docx.On())
p.AddRun("docx-go")

f, _ := os.Create("hello.docx")
defer f.Close()
_ = doc.Save(f)
```

Open an existing file with `docx.Open(r, size)` or `docx.OpenBytes(data)`; anything the library does not model is kept as it was. `Open` is safe on untrusted files: it limits archive size, entry count and XML nesting (`ErrLimitExceeded`), and refuses malformed parts and invalid part names (`ErrMalformedPart`, `ErrInvalidPartName`).

---

## Templating

Write placeholders in an ordinary Word document, then fill it from JSON-shaped data with package [`docx/template`](docx/template):

```go
doc, _ := docx.OpenBytes(templateBytes)
var data map[string]any
_ = json.Unmarshal(jsonBytes, &data)
doc.SetUpdateFieldsOnOpen(true) // Word refreshes the TOC and page numbers on open
warnings, err := template.Execute(doc, data, template.Options{Mode: template.Strict})
```

| Tag | Meaning |
|---|---|
| `{{client.name}}` | A value; dotted paths reach into nested objects. Numbers print as written (`3`, `4.5`); line breaks and tabs in values become breaks and tabs |
| `{{#each items}}` … `{{/each}}` | Repeat once per item. Inside, `{{.field}}` is a field of the item and `{{.}}` the item itself |
| `{{#if flag}}` … `{{/if}}` | Keep the block when `flag` is truthy (not missing, `false`, `""`, `0`, empty or `null`) |
| `{{#unless flag}}` … `{{/unless}}` | Keep the block when `flag` is falsy |
| `{{#if flag}}` … `{{else}}` … `{{/if}}` | Show the else branch when the block is dropped. In `{{#each}}`, the else branch shows once when the list is empty, `null` or missing |
| `{{image logo}}` | Place a picture inline from a `template.Image{Data, Width, Height, AltText}` value (PNG, JPEG or GIF; alt text required). Works in headers, footers and loops |
| `{{> terms}}` | Insert the body of another document, `Options.Includes["terms"]`, with its styles, lists, pictures and notes. Alone in a paragraph of the body or a table cell; inside `{{#each}}` each item gets its own copy, filled from that item |
| `{{status}}` with a `template.Rich` value | Formatted text: runs with their own bold, italic, underline, colour and links, on top of the tag's formatting |
| `{{total \| currency "€" 2}}` | Pipe a value through formatters, left to right: `upper`, `lower`, `default "—"`, `number 2 ["," "."]`, `currency "€" 2`, `date "2 Jan 2006"`. Add your own with `Options.Funcs` |

Block tags go **alone in their own paragraph** (the paragraphs and tables between the two tags repeat or disappear) or **at the edges of table rows**: `{{#each rows}}` at the start of a row's first cell and `{{/each}}` at the end of the last cell of the same or a later row repeats those rows. In a row range, `{{else}}` goes at the start of a later row's first cell and begins the rows of the else branch. `{{#if}}` and `{{#unless}}` (with `{{else}}`) also work **inside a paragraph**: `Dear {{#if vip}}valued {{/if}}customer` keeps or removes just that text. An inline range can remove whole hyperlinks and fields but not part of one, and `{{#each}}` cannot repeat part of a paragraph.

- Placeholders work in the body, tables, headers and footers, and (values only) in content controls and text boxes, such as Word's built-in cover pages. Tags Word split across runs (spell-check marks, formatting changes) are rejoined; the formatting of the run holding `{{` is used.
- Data-bound content controls (a cover page's Title, Subtitle, Date) show values stored in the document properties or custom XML; those are filled too, so Word shows the filled value when it opens the file.
- A table of contents repeats the headings' tags; it is left for Word to rebuild. Call `doc.SetUpdateFieldsOnOpen(true)` so Word refreshes it when the document opens (`Execute` warns if a TOC holds tags and you haven't).
- `Strict` (the default) returns a `*template.Error` listing every missing key and every malformed tag, and leaves the document unchanged. `Lenient` writes missing values as empty text and returns warnings. A missing key in `{{#if}}` is simply false.
- `template.Placeholders(doc)` lists a template's tags, so data can be checked against a template before rendering.
- Repeated content gets fresh drawing ids, keeps bookmarks on the first copy only, and keeps list numbering continuous.
- Tested against templates made in Word itself (`testdata/fixtures/word/template_*.docx`).
- Data is treated as untrusted: values are plain text (no markup injection), links in rich text accept only `http:`, `https:` and `mailto:`, and `{{#each}}` loops stop at 100,000 copied paragraphs, tables and rows (`Options.MaxCopies`, `ErrOutputLimit`).
- Not supported: block and image tags inside content controls and text boxes (value tags work there), helpers beyond the formatters above, and tags in comments (`Execute` warns about those). Tags in footnotes and endnotes are filled; each note is filled on its own.

See [`examples/template_report`](examples/template_report) for a gap-assessment report built from a template and [`data.json`](examples/template_report/data.json). It uses every kind of tag above; the logo and the formatted verdict, which JSON cannot hold, are added in Go.

Without writing Go, use the [`docxfill`](cmd/docxfill) command:

```sh
go install github.com/theAstiv/docx-go/cmd/docxfill@latest
docxfill -o report.docx template.docx data.json   # -lenient: missing keys become empty text
docxfill -placeholders template.docx              # list the template's tags
```

It exits with status 2 and lists every problem when the template or data has errors, and writes the output only on success.

## Markdown to Word

The [`md2docx`](cmd/md2docx) command converts Markdown (CommonMark plus GitHub tables, strikethrough, task lists and autolinks) to `.docx` with the public API: headings, nested lists, code blocks, tables, links, local images, block quotes. With `-reference`, the output takes its styles, page setup, headers and footers from a document of yours:

```sh
go install github.com/theAstiv/docx-go/cmd/md2docx@latest
md2docx -reference company.docx -o report.docx report.md   # "-" reads standard input
```

It is a module of its own (it uses [goldmark](https://github.com/yuin/goldmark); the library stays dependency-free), tagged separately as `cmd/md2docx/vX.Y.Z`. Links it cannot write (relative paths, other schemes), remote images and raw HTML are reported on standard error.

## What works

### Editing existing documents

| Feature | API surface |
|---|---|
| Removal | `Paragraph/Table/Row/Run.Remove()`; the other end of a cut bookmark or comment range goes too, and a cell, header or footer keeps its final paragraph. Refuses (with an error) to remove a section break or half a field |
| Insertion | `Paragraph/Table.InsertParagraphBefore/After(text)`, `Paragraph.InsertTableAfter(rows, cols, opts)`, `Table.InsertRow(i, opts)` (copies the neighbouring row's shape) |
| Find and replace | `Document.Replace(old, new, opts)`, `Paragraph.Replace`: finds text Word split across runs; reports the matches it could not replace |
| Append and insert documents | `Document.AppendDocument(other, AppendOptions)`, `Body.InsertDocument(after, other, opts)`: copies styles, lists, images, links, notes and (with `KeepSourceSections`) sections with their headers and footers; renames clashing bookmarks and the fields that point at them; returns warnings for what it could not copy. See [`examples/merge`](examples/merge) |
| Plain text | `Document/Body/Header/Footer/Cell.Text()` |
| Document properties | `Document.CoreProperties()`: title, author, keywords, dates, … |

See [`examples/edit`](examples/edit).

### Report building

| Feature | API surface |
|---|---|
| Images | `Run.AddImage(r, ImageOptions)` (PNG/JPEG/GIF, SVG with `FallbackPNG`), `Run.AddFloatingImage(r, FloatOptions)` (position, wrap mode, distance, `LayoutInCell`), `Run.Images()`, `Image.Size/SetSize/AltText/Bytes/SVG/Floating/SetCrop`; identical images are stored once |
| Hyperlinks | `Paragraph.AddHyperlink(url, opts)` (`http:`, `https:`, `mailto:`; others with `HyperlinkOptions.AllowAnyScheme`), `AddInternalLink(bookmark, opts)`, `Hyperlinks()`, `Hyperlink.AddRun/URL/Anchor/Text` |
| Bookmarks | `Paragraph.AddBookmark(name)`, `Document.Bookmark(name)`, `Document.Bookmarks()` |
| Styles | `Document.Styles()`, `Styles.ByID/All/AddParagraphStyle/AddCharacterStyle/AddTableStyle/EnsureBuiltin/DocDefaultsFont`, `Style.Format()/Font()/SetBasedOn/SetNext` |
| Table formatting | `Table/Cell.SetBorders(BorderOptions)`, `SetWidth(TableWidth)`, `Table.SetCellMargins/SetLayout`, `Cell.SetShading`, `Row.SetHeader/SetCantSplit` |
| Fields | `Paragraph.AddField/AddPageNumber/AddPageCount/Fields()`, `Document.AddTOC(opts)`, `Document.SetUpdateFieldsOnOpen(bool)` |

See [`examples/report`](examples/report) for a report that uses all of them.

### PDF output

docx-go has no layout engine; LibreOffice converts its output to PDF. [`examples/pdf`](examples/pdf) runs `soffice` (with a timeout and a profile per run) or posts the file to a [Gotenberg](https://gotenberg.dev) server, using only the standard library. [`docs/pdf.md`](docs/pdf.md) covers choosing between them, fonts, why a table of contents may not be updated, and image sizes.

### Core

| Feature | API surface |
|---|---|
| Paragraphs and runs | `Body/Cell/Header/Footer.AddParagraph()` (appends), `Cell/Header/Footer.SetText(s)` (one paragraph; returns it), `Paragraph.AddRun()`, `Paragraph.Text()`. A new cell, header or footer holds one empty paragraph: fill it with `SetText`, or `AddParagraph` adds a second |
| Paragraph formatting | `ParagraphFormat`: alignment, indents, spacing, line spacing, tab stops, borders, shading, on/off flags |
| Run formatting | `RunFont`: bold, italic, size, color, underline, highlight, vert-align |
| Tables | `Body.AddTable(rows, cols, opts)`, `Row`, `Cell`, merged cells (`SetSpan`, `SetVMerge`) |
| Numbered lists | `Document.CreateList(opts)`, `Paragraph.SetList(list, level)`, `List.RestartAt(lvl, start)` |
| Headers and footers | `Section.SetHeader/Footer(type)`, default/first/even variants |
| Footnotes and endnotes | `Paragraph.AddFootnote/AddEndnote(text)`, `Document.Footnotes/Endnotes()`, `Footnote/Endnote.Paragraphs/AddParagraph/Text/Remove()` |
| Multi-section documents | `Paragraph.AddSectionBreak()`, `Document.LastSection()` |
| Document settings | `EvenAndOddHeaders`, `DefaultTabStop` |
| Unknown-content preservation | Unmodelled elements are kept on round-trip: same names, attributes, child order and text (namespace prefixes may be re-canonicalised) |

**Not yet supported**: editing the position or wrapping of an existing floating image, custom wrap polygons, comments, tracked changes, bookmarks spanning paragraphs, resolving the full style inheritance chain.

---

## Roadmap

| Release | Scope |
|---|---|
| v0.2.0 ✅ | Paragraphs, runs and formatting; tables; lists; sections; headers and footers |
| v0.3.0 ✅ | Report building (images, hyperlinks, bookmarks, table formatting, styles, page and TOC fields) and templating |
| v0.4.0 ✅ | Editing existing documents: remove and insert paragraphs, tables, rows and runs; find and replace across runs; whole-document text; document properties; paragraph tab stops, borders and shading |
| v0.5.0 ✅ | Templating: image values, `{{else}}`, formatters (dates, numbers, currency), rich-text values, conditions inside a paragraph; default table widths; hardening for untrusted files and data |
| v0.5.1 ✅ | Fixes from a review of v0.5.0: template crashes and nesting limits, relationship-target validation, footnote/endnote/comment ids and cleanup, stale proxies |
| v0.5.2 ✅ | Follow-ups to v0.5.1: tracked changes in template loops, Word 2012+ comment parts, case-insensitive bookmark names, unmodelled style attributes, faster stacked row ranges |
| v0.6.0 ✅ | Appending and merging documents, template includes, footnotes and endnotes, floating images and SVG, a PDF conversion recipe, a Markdown converter (`md2docx`) |
| Later | Threaded comments, resolving style inheritance into effective formatting, REF/HYPERLINK/SEQ fields, bookmarks spanning paragraphs, typed content controls, tracked changes (accept / reject), equations, shapes and charts (kept as they are today) |
| v1.0 | A stable public API, once the surface above has settled |

Requests and real documents that break the library are the most useful input: please [open an issue](https://github.com/theAstiv/docx-go/issues).

---

## Mission

1. Round-trip any valid OOXML `.docx` with zero data loss (modelled or not).
2. Expose property-style proxies for the modelled subset.
3. Produce output that Word, LibreOffice, and Google Docs open without "Repaired Document" warnings.

The closest Go alternatives (`unioffice`, `fumiama/go-docx`) are AGPL or commercial.
This library fills the gap left by `python-docx` in the Go ecosystem.

---

## Architecture

```
docx/             ← public proxy layer   (no encoding/xml)
  ↓
internal/parts/   ← OPC / part graph layer
  ↓
internal/oxml/    ← XSD mirror (MarshalXML / UnmarshalXML)
```

See [`docs/architecture.md`](docs/architecture.md) for the layers, extensibility primitives and design decisions, and [`CHANGELOG.md`](CHANGELOG.md) for what changed in each release.

---

## License

Apache License 2.0 — see [LICENSE](LICENSE) and [NOTICE](NOTICE).

---

## Contributing

See [`CONTRIBUTING.md`](./CONTRIBUTING.md).
