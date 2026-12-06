# Changelog

docx-go follows [semantic versioning](https://semver.org/). **Before 1.0, the public API may change between minor versions.** Requires Go ≥ 1.23.

## v0.6.0: merging, includes and notes

Combining documents and richer content. One document can be appended to or inserted into another with everything its content uses, and a template can include other documents with `{{> name}}`, filled in place. Footnotes and endnotes can be created, edited, replaced in and templated. Pictures can float beside the text, be cropped, and be SVG with a PNG fallback. New outside the library: a PDF conversion recipe for LibreOffice and Gotenberg, and `md2docx`, a Markdown converter. Every document the new features generate passes the OOXML schema validator and converts in LibreOffice.

### Added

- Appending and inserting documents: `Document.AppendDocument(other, AppendOptions)` adds the body of another document at the end, and `Body.InsertDocument(after, other, AppendOptions)` inserts it after a paragraph (or at the start, with `nil`). A document can be appended to itself. Everything the content uses comes with it: styles, lists, pictures, charts, embedded objects, links, footnotes and endnotes. `AppendOptions` chooses whose styles win where both documents have one (`KeepTargetStyles`, the default, or `RenameSourceStyles`, which copies the source's under ids such as `Heading1_2`), whose page layout the content gets (`UseTargetSections`, the default, or `KeepSourceSections`, which keeps the source's sections with their headers and footers), and whether the content starts on a new page (`PageBreakBefore`). Copied lists are numbered on their own instead of continuing the target's (except a list defined through a numbering style the target also has, under `KeepTargetStyles`, which uses the target's definition). Bookmarks whose names the target already uses, ignoring case, are renamed `name_2`, `name_3`, …, and the copy's internal links and REF, PAGEREF, NOTEREF and HYPERLINK fields follow them; drawings, bookmarks and tracked changes get ids of their own. The call returns warnings (`[]ValidationIssue`, severity `"warning"`) for what it could not carry over as it was: comments (not copied), note references and broken relationships it dropped, styles the source uses but does not define, renamed bookmarks, and even-page headers the target does not show. An error leaves the document unchanged; `ErrNotInBody` (new) reports an `after` paragraph that sits in a table cell, header, footer or note. Document defaults (default font, size, spacing) are the target's. See [`examples/merge`](examples/merge).
  - **What comes along.** Pictures (DrawingML and VML), charts with their embedded workbooks, SmartArt and OLE objects are copied under free names with their own relationships; identical images are stored once. The target's root gains the source's namespace declarations and `mc:Ignorable` entries, so newer Word markup (`w14`, `w15`, `wp14`, …) stays skippable for older readers.
  - **Styles.** A style counts as the target's when it has the same id and type, or the same type and display name, or both are the default style of their type (so a German document's `Standard` stands for `Normal`). A copied style never takes a display name the target already uses (Word refuses such files), never becomes a default style, and loses its tracked changes.
  - **Lists.** Each copied list definition gets a new list identifier (`w:nsid`), because Word joins lists that share one; level overrides, restart numbers and picture bullets come along.
  - **Sections.** With `KeepSourceSections`, content inserted in the middle of a target section splits it: the part before keeps the section's properties and page-number restart, the part after continues the numbering. Every section is given the headers and footers it showed before (an empty one where it showed none), so none leak from the target into the appended sections or back.
  - **Notes.** Footnotes and endnotes get numbers free in the target, and a missing notes part is created.
- Template includes: `{{> name}}` alone in a paragraph of the body (also in a table cell) is replaced by the body of `Options.Includes[name]`, a `*docx.Document`, inserted as `InsertDocument` inserts it with the default options: its styles, lists, pictures, links, footnotes and endnotes come along, the template's styles win, and its section breaks, headers and footers are dropped. The included content is filled where it lands, so its tags read the data in the include's scope: inside `{{#each}}` each item gets its own copy (with its own notes, pictures and bookmarks), and `{{.field}}` reads the item. An include in a branch the data drops adds nothing, not even its styles. Included documents may include others, up to 8 deep. A missing name, a document that includes itself, or nesting deeper than 8 is the new `ErrInclude`; an include tag that is not alone in its paragraph, or whose paragraph also holds part of a field, a drawing or a section break, is `ErrMisplacedBlock`; one in a header, footer, note or content control is `ErrUnsupportedLocation`. All of these fail in both modes, even in a branch the data drops: the structure check reads the included documents too. Included content counts toward `Options.MaxCopies`. Execution stays atomic: a failed `Execute` removes what includes added. Included documents are never changed, but they must not be used by two `Execute` calls at once (reading one caches its notes). `Placeholders` reports include tags with `Kind` `"include"` and the name as `Path`; it does not list the tags inside included documents.
- PDF output recipe: [`examples/pdf`](examples/pdf) converts a `.docx` to PDF with LibreOffice, either by running `soffice` under a context deadline (a fresh profile per call so parallel conversions don't collide, the Word import filter forced, the PDF's presence checked rather than the exit status, the process group killed on timeout) or with a standard-library multipart POST to a Gotenberg server. No new module dependency. [`docs/pdf.md`](docs/pdf.md) explains when to use which, what happens to fonts that are not installed, why `soffice` exports a table of contents as it was last saved (LibreOffice ignores `SetUpdateFieldsOnOpen`; Gotenberg rebuilds it), and how to keep images to about 1.5 MB per page.
- `cmd/md2docx`: converts Markdown to `.docx` using only the public API. It reads CommonMark plus GitHub's tables, strikethrough, task lists and autolinks (parsed with goldmark v1.8.7), and writes headings as Heading 1–6, nested bullet and ordered lists as Word numbering (an ordered list keeps its start number), code blocks as a shaded monospace Source Code paragraph with spaces and tabs kept, inline code as Verbatim Char, block quotes as Block Text, tables as Table Grid with a repeating bold header row and column alignment, links as hyperlinks (`#id` links go to the heading), local images as inline pictures scaled to the text width, and thematic breaks as a bordered empty paragraph. `-reference ref.docx` starts from your document: its styles, numbering, page setup, headers and footers are kept, its body is cleared, and a style it already has (found by id or display name, so localized templates work) is used as it is. The style names are pandoc's, so a pandoc reference document works too. Links docx-go refuses (relative paths, schemes other than http, https and mailto), remote or unreadable images and raw HTML are skipped with a warning on standard error, keeping the link text or alt text. `md2docx` is a nested module (`cmd/md2docx/go.mod`), so the library gains no dependency. It requires a released library version (v0.5.2) and is tagged on its own (`cmd/md2docx/vX.Y.Z`), so `go install github.com/theAstiv/docx-go/cmd/md2docx@latest` installs it. CI tests, vets and lints the module and validates its output with the OOXML validator and LibreOffice.
- Footnotes and endnotes. `Paragraph.AddFootnote(text)` and `AddEndnote(text)` add a note and its reference (a superscript run styled `FootnoteReference` / `EndnoteReference`; the note's paragraph is styled `FootnoteText` / `EndnoteText` and starts with the note's number, as Word writes it). The first note of a document creates the notes part with Word's separator notes, its relationship, content type and the `w:footnotePr` / `w:endnotePr` settings. References go in the document body (tables included); in a header, footer or note `AddFootnote` returns nil. `Document.Footnotes()` / `Endnotes()` iterate over existing notes, and `Footnote` / `Endnote` have `ID`, `Paragraphs`, `AddParagraph`, `Text` and `Remove`. Removing a note removes every reference to it (and comments only the note referenced); removing the paragraph or run holding a note's last reference removes the note, as before. Links and images added in a note go on the notes part's relationships. New built-in styles `StyleFootnoteText`, `StyleFootnoteReference`, `StyleEndnoteText` and `StyleEndnoteReference`.
- `ReplaceOptions.SkipNotes`.
- Floating images: `Run.AddFloatingImage(r, FloatOptions)` adds a picture that floats beside the text instead of sitting in the line. `FloatOptions` embeds `ImageOptions` and adds the horizontal and vertical `Position` (a base such as `RelativeToPage`, `RelativeToMargin`, `RelativeToColumn` or `RelativeToParagraph`, and either an alignment such as `FloatAlignRight` or an `Offset` in EMU), the text wrapping (`WrapSquare`, the default, `WrapTight`, `WrapTopAndBottom`, `WrapNone`, `WrapBehindText`, `WrapInFront`), the space between picture and text (`Distance`, Word's default when nil), and `LayoutInCell` / `AllowOverlap` (tri-state; nil means on, as in Word). The zero value gives what Word gives when a picture's layout is set to Square. A base or alignment the axis does not allow, both `Align` and `Offset`, or a negative distance is `ErrInvalidPosition`, reported before anything is stored. Each new picture goes in front of every floating object already in the document. Floating pictures work in the body, in table cells and in headers and footers.
- `Run.Images()` now also yields floating pictures (not floating text boxes or shapes), and `Image.Floating()` tells them apart. Size, alt text, title and bytes work on both kinds.
- `Image.SetCrop(Crop{Left, Top, Right, Bottom})` and `Image.Crop()` crop a picture (`a:srcRect`). Crops are in the new `ThousandthPercent` unit (`PercentThousandths(12.5)`), DrawingML's percentage.
- SVG images: `AddImage`, `AddFloatingImage` and template image values (`template.Image.FallbackPNG`) accept SVG together with `ImageOptions.FallbackPNG`, a PNG rendering of it. Word 2016 and later show the SVG; older Word, LibreOffice and Google Docs show the PNG. The size comes from the SVG's `width`/`height`, else its `viewBox`, else the PNG. Without a fallback, SVG is still `ErrUnsupportedImage`, now with a message naming the option. `Image.SVG()` returns the SVG; `Image.Bytes()` returns the fallback.

### Changed

- Templating fills tags in footnotes and endnotes, with every tag kind (images, rich text, links and block tags too). Each note is filled on its own, so a block cannot start in one note and end in another. `Execute` used to leave such tags unfilled with a warning; it still warns about tags in comments, which stay unfilled.
- `Document.Replace` also replaces in footnotes and endnotes (set `SkipNotes` to leave them alone).
- Footnotes and endnotes are read as typed parts, parsed the first time something needs them. A notes part is written back only when its content changed, so a document whose notes are not edited keeps them byte for byte. A notes part that cannot be read (a note without a numeric id, say) is kept as bytes as before: it opens, saves unchanged and still counts for document-wide ids, but its notes are not listed and `AddFootnote` returns nil.
- `Open` returns `ErrMalformedPart` when the footnotes or endnotes relationship names a part that already has another role (the main document, a header, …), as it does for the other typed parts.
- Floating drawings (`wp:anchor`) are now read into a typed model instead of being kept as raw XML. Every floating drawing in the test corpus is written back unchanged, children in the order they were read; text boxes in floating drawings are still filled by templates and still count for id allocation.
- Copies made by `{{#each}}` drop the `wp14:anchorId` and `wp14:editId` of the drawings they copy, as they drop paragraph ids: they must be unique when present, and Word assigns new ones.

### Fixed

- `New()` writes Word's default styles (Normal, Default Paragraph Font, Normal Table), with no formatting of their own. A document that never added a style had a styles part with no styles, which is valid but which LibreOffice 26.8 (Gotenberg 8.40) failed to convert, returning an error. Text looks the same as before.
- Saving no longer drops a namespace declaration that only a markup-compatibility attribute below the root refers to, such as the `wps2` of `<mc:Choice Requires="wps2">` (also a child's `mc:Ignorable`, `ProcessContent`, `MustUnderstand`, `PreserveElements` and `PreserveAttributes`). When the document declared the namespace under a prefix other than the usual one, saving replaced it with the usual prefix and left the attribute naming an undeclared prefix, so a reader could no longer tell which namespace the content requires.

## v0.5.2: v0.5.1 follow-ups

Fixes for the defects found while fixing the v0.5.1 review findings. Templates written with Track Changes on now fill without duplicate revision ids, deleting a comment no longer leaves its entries in Word's newer comment parts, bookmark names compare as Word compares them, and saving keeps style attributes docx-go does not model. Both Word-facing fixes were checked in Word on files Word wrote. Stacked row ranges in templates are up to 20 times faster.

### Breaking

- `Paragraph.AddBookmark` compares names ignoring case, as Word does. `AddBookmark("Intro")` succeeded when the document already had `intro` (in any story, including raw content and footnotes), which Word treats as the same bookmark; it now fails with `ErrDuplicateBookmark`. The new bookmark keeps its name as written. `Document.Bookmark(name)` returns the bookmark with exactly that name if there is one, else the first whose name differs only in case.

### Changed

- Templating: row ranges stacked at one row's edges (`{{#each a}}{{#if .x}}{{#if .y}}…`) are faster. A row's edges used to be lexed again at every nesting level, so the cost grew with the depth times the row's text; now they are lexed once and each level's edge tags are worked out from the level before. 100 stacked levels take about 2 ms instead of 40 ms, and 100 levels in rows with long edge paragraphs 12 ms instead of 160 ms, with about 95% less memory. Results and error reports are unchanged. A paragraph holding a field is still lexed again at every level.

### Fixed

**Templating**

- Copies made by `{{#each}}` repeated the template's tracked changes with the same revision ids: insertions, deletions and moves (`w:ins`, `w:del`, `w:moveFrom`, `w:moveTo` and the move ranges), formatting changes (`w:rPrChange`, `w:pPrChange`, `w:trPrChange`, `w:tcPrChange`, …), the paragraph mark's revisions and cell revisions (`w:cellIns`, `w:cellDel`, `w:cellMerge`). Duplicate ids are a cause of Word's "unreadable content" warning. Each copy now keeps the tracked changes, so accepting or rejecting them treats every copy alike, with ids no comment, bookmark or other tracked change in the document uses (footnotes, endnotes and comments included). Range starts and ends stay paired, and a move whose source and destination are both in the loop gets a new name per copy.
- Removing a bookmark no longer warns that a cross-reference points at it when another bookmark in the filled document still has its name in another case (`Target` removed, `TARGET` kept), since the reference resolves to that one.

**Opening and saving files**

- Saving no longer drops attributes of `w:style`, `w:docDefaults`, `w:rPrDefault` and `w:pPrDefault` that docx-go does not model, such as extension attributes in other namespaces. An attribute in another namespace with the same local name as a modelled one (`x:type` on a style) is kept as written; it used to replace the style's `w:type`.
- Deleting a part inside the package layer also removes its relationships when they could not be parsed, or when their source name differs from the part's in case. They used to be left behind, and Save wrote them as a `_rels/<name>.rels` entry for a part that no longer exists. No public API deletes parts yet.
- The round-trip tests now fail on an element that declares the same namespace prefix, or the default namespace, twice (`xmlns:w14="…" xmlns:w14="…"`). Go's XML decoder accepts such a file, but Word, .NET and libxml2 reject it, so the tests could not have caught a marshaller writing one (as nsfix did before v0.5.1).

**Editing**

- `Row.Remove` and `Table.InsertRow` find a cell's grid column by the columns cells actually cover. Cells inside a cell-level content control or custom XML element counted as one column whatever their number and `w:gridSpan`, and row-level markup such as a bookmark counted as one. Removing the row where a vertical merge starts could then leave the continuing cell below without a start, or make the wrong cell the new start. `InsertRow` left out the neighbour's cells that sit in a content control (a row of an `sdt` with two cells and one plain cell was copied as one cell); they are now copied as plain cells with their spans and formatting, and join a vertical merge by grid column. A merge that starts inside a content control is passed down on removal; a continuing cell inside one below is not edited.
- `Remove` that deletes a comment also removes its entries from the Word 2012+ comment parts: `w15:commentEx` in `commentsExtended.xml`, `w16cid:commentId` in `commentsIds.xml`, and `w16cex:commentExtensible` in `commentsExtensible.xml`. They pointed at paragraphs that no longer existed. Each part is found through the main document's relationships, and only the removed entries' bytes change. A reply whose parent is removed but which is still referenced stays, as a top-level comment: its `w15:paraIdParent` is removed.

## v0.5.1: review fixes

A review of v0.5.0 found 5 high, 11 medium and 17 low-severity defects; this release fixes all of them. The high ones: a template could crash the process (a stack overflow, or memory exhausted by deep nesting), a crafted file could make Save write outside the package or overwrite the main document with a header, and a proxy made from removed content still edited it.

Every document this release generates passes the OOXML schema validator, and re-saving the 51 fixture documents adds no schema errors.

### Breaking

- Templating: a `.` path outside every `{{#each}}` (`{{.name}}`, `{{.}}`, `{{#if .x}}`, `{{image .logo}}`) is a template error, `ErrUnsupportedLocation`, in both modes. **A template with such a tag now fails even if the branch holding it is not rendered.** It used to be a missing key (an error in Strict mode, a warning and empty text in Lenient mode), and only when the data rendered it, contrary to "template errors no longer depend on the data". This applies everywhere tags are filled: the body, tables, headers, footers, content controls, text boxes and document properties.
- Templating: block tags nest at most 100 deep (paragraph and row ranges together, through table cells). Deeper nesting fails with `ErrOutputLimit` in both modes.
- `Open` checks the root element of the main document, styles, settings, numbering, header and footer parts, and refuses the wrong one with `ErrMalformedPart`. Strict OOXML parts (`purl.oclc.org` namespaces), which docx-go does not support, now fail to open.

### Changed

- `Paragraph.AddSectionBreak` writes a section break only for a paragraph at the top level of the body. In a table cell, header or footer, Word ignores a section break, and the returned Section's `SetHeader` wrote a header reference into the header part that named a relationship of the main document, plus a new header part. There, and for a paragraph no longer in the document, the returned Section is now detached: nothing is written, and its `SetHeader` and `SetFooter` return `nil`. `SectionBreak` on such a paragraph still reads an existing break, but its `SetHeader` and `SetFooter` also return `nil`.

### Fixed

**Templating**

- A block tag at a row's edge split by a bookmark or comment mark crashed the process with a stack overflow when both edges were split. It is now reported as `ErrSplitAcrossBoundary`.
- Deeply nested paragraph ranges no longer take time and memory that grow with the square of the nesting depth (8,000 levels ran out of memory). Each block list is paired once for every level.
- An `{{else}}` or close tag at a row's edge belongs to the innermost block open there, also when that block opens in the same row as the one around it. Rows `{{#each a}}{{#if .x}}X | 1` and `{{else}}Y | 2{{/if}}{{/each}}` gave the else to `#each` and failed with two `ErrUnbalancedBlock`s; the same happened to an inner row range that opened in the outer range's first row and closed in an earlier row than the outer one.
- `{{#if}}` and `{{#unless}}` see a value as a value tag does. A nil `*template.Image` or `*template.Rich` was true, so `{{#if logo}}{{image logo}}{{/if}}` failed with "the image is nil" and a nil `*Rich` wrote nothing in a kept branch; both are now false, as is a `Rich` with no text. Any Go slice is a list: `{{#each}}` repeats `[]int`, `[]template.Image` and the like (it used to fail with "is not a list" while `{{#if}}` called an empty `[]int{}` true), and an empty or nil slice is false.
- A formatter from `Options.Funcs` that returns a `template.Rich` (or `*template.Rich`) writes formatted runs; it used to fail with "a list or object cannot be written as text". Formatters from `Options.Funcs` now receive values as the data holds them (`template.Rich`, `*template.Image`, …) instead of internal types they could not name.
- `{{x | number 2 | default "—"}}` writes `—` when `x` is `null` or `""`, as it already did for a missing `x`. `number` failed on the empty value before `default` could run, and its message ("pipe through default first") contradicted the documented example. When a formatter fails on `null` or `""` and a `default` follows later in the pipe, the pipe continues from the default's argument. A value rejected for another reason (`"abc"` to `number`) is still `ErrFormat`, and without a later `default` nothing changes.
- `number` and `currency` no longer take time that grows with a value's exponent. `1e-999999` cost about 17 ms per tag, about half an hour of CPU over `MaxCopies` loop copies. They now round on the value's decimal digits, so the cost follows the length of the value's text. A tiny value is zero at once, written without a minus sign as before. `"1e-99999999999999999999"` used to be refused as not a number and now gives zero. Whether a number of thousands of digits is accepted no longer depends on the Go version: Go 1.27's `strconv.ParseFloat` misreads such values, so docx-go now checks the syntax itself.
- A data key named `image` can take formatters. `{{image | upper}}` was read as an image tag and refused (`ErrMalformedTag`). `image` is now a keyword only before a path, as in `{{image logo}}`. `{{image}}` alone was already the key's value and still is.
- Formatter arguments accept the quotes Word types for other languages: German `„…“` and `‚…‘`, Polish `„…”`, French `«…»` and `‹…›`, Swiss and Danish `»…«`, and Swedish `”…”`. They were refused as `ErrMalformedTag`, so `{{due | date „2. Jan 2006“}}` failed in a German document. Word's French autocorrect types `« texte »` with no-break spaces inside; those spaces are dropped from the argument.
- `}}` inside a quoted formatter argument no longer ends the tag. `{{x | default "}}"}}` was cut off at the first `}}` and refused as an unclosed quote. Quotes count only after the first `|`, so an apostrophe in a mistyped tag such as `{{it's}}` does not run on into the text after it. A quote that never closes is still `ErrMalformedTag` ("unclosed quote"), and that tag ends at its first `}}`, so the tags after it are still found.
- `date` accepts more RFC 3339 input. A space instead of the `T` (`2026-03-04 15:06:07`, which RFC 3339 allows), a lowercase `t` or `z`, and a `*time.Time` value are now read. A nil `*time.Time` is treated like `null`. The error for unreadable input lists the accepted forms.
- The warning for a removed bookmark that something still points at now also sees `HYPERLINK \l "name"` fields, a switch before the name (`REF \h name`), quoted names, and fields that are only a bookmark name (`{ _Ref123 \h }`, which Word reads as a `REF`). Names are compared ignoring case, as Word compares them.

**Opening and saving files**

- `Open` refuses a package whose relationships give one part two roles, such as a header or styles relationship naming the main document, or a header and a footer naming one part. Saving such a file wrote one role's content over the other, so the main document could be replaced by a header. The error is `ErrMalformedPart`.
- A relationship target outside the package (`../../evil.xml`), an empty target, a folder name or a URI no longer becomes the name a part is saved under. Save used to write entries such as `../../evil.xml` or `word` beside the `word/` folder, and the output failed to open. Such a target, and any relationship with `TargetMode="External"`, now names no part. When docx-go needs that part (styles, settings, numbering, core properties), it creates one under a free name and replaces the unusable relationship.
- Core properties, custom XML items, footnote/endnote/comment parts and images are looked up ignoring case, as OPC part names compare. A core-properties target `docProps/Core.xml` with an entry `docProps/core.xml` used to read as empty, and an edit saved a second part, so the output failed to open.
- Saving no longer declares one namespace prefix twice on a part's root element. A document that bound a prefix such as `w14` to another URI, and the real `w14` namespace to a different prefix, was saved with two `xmlns:w14` declarations, which Word, .NET and libxml2 reject (Go's decoder accepts it). A prefix the document refers to (in element names or `mc:Ignorable`) keeps the namespace the document gave it, and the canonical prefix gives way; a prefix nothing refers to is renamed instead. Generated `nsN` prefixes skip names already declared.
- A `word/_rels/.rels` entry (relationships of a folder, which OPC does not allow) is kept as an ordinary part under its own name. Save used to rename it `word/_rels/word.rels`.
- A malformed relationships part kept as bytes is no longer saved twice. Writing relationships for its part through a case variant of the name (`Word/X.xml`), or after a templating rollback, left the old bytes beside the new set as a second entry for the same part, and the output failed to open.
- A style's `w:default` and `w:customStyle` are read in every `ST_OnOff` form (`on`, `On`, `True`, …). A style marked `w:default="on"` lost its default flag on save, and `EnsureBuiltin` did not see it as the default style, so it could add a second one. An unchanged value is written back as it was read, including an explicit `"0"`.

**Footnotes, endnotes and comments**

- Bookmark names and drawing ids are unique across footnotes, endnotes and comments too. `AddBookmark` accepted a name a footnote already used, and `AddImage` (and drawings copied by `{{#each}}`) could reuse a footnote drawing's id, a cause of Word's "unreadable content" warning. `Document.Bookmarks` now lists bookmarks in notes and comments.
- `Remove` deletes a footnote, endnote or comment whose last reference it removes, with a removed comment's range anchors, as the structural-editing rules promised. Only the removed note's bytes change in its part. Move ranges (`w:moveFromRangeStart`/`w:moveToRangeStart`) and permission ranges (`w:permStart`) now lose their other end like bookmarks, and anchors inside text boxes are found and cleaned up too.

**Editing**

- A proxy made from a removed table, row, cell, paragraph or hyperlink (a row from `Rows` or `InsertRow`, a cell paragraph, a run, a hyperlink run) no longer acts on the detached content. `Remove` returned `nil` instead of `ErrNotInDocument`, and inserts edited the removed content without error. This applied to proxies made after the removal; proxies made before it were already handled.
- `Replace` no longer rewrites the result of a field nested in another field's instruction (`{ IF { MERGEFIELD x } … }`), which `Paragraph.Text` does not show. Such a match was replaced and counted, so `Count` was too high and a visible match that could not be replaced was missing from `Skipped`. Replace now searches exactly the text `Paragraph.Text` shows.
- `Table.InsertRow` no longer copies tracked changes from the neighbouring row: a tracked row or cell insertion or deletion, a cell merge, a formatting change on the row, cell or paragraph, or a tracked paragraph mark. The new row repeated their revision ids, a cause of Word's "unreadable content" warning, and showed as an insertion by the original author.
- `Run.AddImage` and template image values refuse a displayed width or height above 27,273,042,316,900 EMU, the schema maximum, with `ErrInvalidImageSize` (in templates, `ErrUnsupportedValue`, as for a negative size). A size such as `1<<60` was written as is and the file failed validation. `Image.SetSize` ignores such a size, as it ignores a non-positive one.
- `RunFont.SetSizePt` rounds halves away from zero, like `HalfPoints`, and ignores a size Word cannot show: below 0.5 pt or above 1638 pt after rounding, NaN or infinite. `-3` wrote `w:sz="-6"` and NaN wrote the minimum `int64`. `SetSizeHalfPt` ignores values outside 1–3276 the same way.
- Default table widths: a table added to a header or footer fills the section's whole text width; it was divided among the section's text columns (4320 instead of 9360 with two columns on Letter), though headers and footers are not laid out in columns. A table nested in a cell of a row with `w:gridBefore`, or after cells wrapped in a content control or custom XML element, is sized to the grid columns the cell really covers (it was measured from column 0). Impossible geometry no longer gives a table wider than the page or cell: columns that leave no width fall back to the one-column text width, margins wider than the page to the page width (at most 9000 twips), and a cell no wider than its default margins to the cell's width; all used the 9000-twip default before.

## v0.5.0: templating 2

Templates gain `{{else}}`, formatters for dates, numbers and currency, conditions inside a paragraph, pictures and formatted text. Tables created without column widths are sized the way Word sizes them. A review of the whole codebase hardened `Open` and `Execute` for untrusted files and data, and fixed the round-trip and structure bugs it found.

Every document this release generates passes the OOXML schema validator (now counting semantic errors too) and opens without a "Repaired document" prompt in LibreOffice (checked in CI). Word and Google Docs were checked by hand. [`examples/template_report`](examples/template_report) uses every new kind of tag.

### Breaking

- `Paragraph.AddHyperlink` accepts only `http:`, `https:` and `mailto:` URLs by default; other schemes (`ftp:`, `file:`, `tel:`, …) need `HyperlinkOptions.AllowAnyScheme`. Windows handler schemes such as `ms-msdt:` and `search-ms:`, and `file:` links to remote shares, start programs or leak credentials when clicked. Template rich-text links come from data and always use the allow-list.
- Unit constructors (`Inches`, `Cm`, `Mm`, `Pt`, `Px`, `Percent`, `EMUInches`, `MultipleLine`, `HalfPoints`) round to the nearest unit instead of truncating (`Mm(1)` is 57, not 56) and saturate instead of overflowing.
- `Open` refuses packages with invalid or duplicate part names (`ErrInvalidPartName`).
- Templating: `{{#each}}` loops stop at 100,000 copied elements by default (`Options.MaxCopies`).
- Templating: `{{else}}` is now a keyword. A data key named `else` can no longer be written as `{{else}}`; inside a loop, `{{.else}}` still reads it.
- Templating: template errors no longer depend on the data. `Execute` now checks every branch for unbalanced or misplaced block tags, section breaks inside blocks and malformed tags in content controls, including blocks the data drops and loops over empty lists. A template with such an error in a dropped block used to succeed; it now fails in both modes. Values in branches that are not rendered are still not required. An error repeated by a loop is reported once.

### Added

- Templating: `{{else}}` in `{{#if}}`, `{{#unless}}` and `{{#each}}`. It goes alone in a paragraph, or at the start of a row's first cell in a row range, where it begins the rows of the else branch. In `{{#each}}`, the else branch shows once, with the outer data, when the list is empty, `null` or missing; without an `{{else}}`, a missing list is still a missing key. `Placeholders` reports it with kind `"else"`.
- Templating: formatters. A value tag pipes its value through them, left to right: `{{total | currency "€" 2}}`, `{{due | date "2 Jan 2006"}}`, `{{name | upper | default "—"}}`.
  - Built in: `upper`, `lower`, `default "x"` (for a missing key, `null` or `""`), `number N ["thousands" "decimal"]`, `currency "symbol" [N ["thousands" "decimal"]]` and `date "layout"` (RFC 3339 input, Go layout).
  - Arguments are quoted strings or numbers. Word's curly quotes count as quotes.
  - `number` and `currency` round half away from zero on the decimal value, so `2.675` gives `2.68`.
  - `Options.Funcs` adds formatters, or replaces built-ins other than `default` (for example, a `number` with local digit grouping). A panic in one is reported as an error.
  - New sentinels: `ErrUnknownFormatter` (fails in both modes, even in a branch the data drops) and `ErrFormat` (a value a formatter rejects: an error in Strict mode, a warning in Lenient mode). A wrong argument to a built-in is `ErrMalformedTag`.
  - `Placeholder.Formatters` lists a tag's formatter names.
- Templating: conditions inside a paragraph. `Dear {{#if vip}}valued {{/if}}customer` and `{{#if ok}}pass{{else}}fail{{/if}}` keep or remove the text between the tags, and the paragraph stays. Inline ranges nest, and work inside paragraph and row ranges, loops and hyperlinks.
  - The removed text may hold tabs, line breaks, inline pictures, bookmarks, and whole hyperlinks, fields, content controls and tracked changes.
  - A range that would remove part of a field, one end of a bookmark or comment, or a footnote, endnote or comment reference is `ErrSplitAcrossBoundary`, whichever branch the data selects. Every such range is reported in one run.
  - Removing a bookmark that a cross-reference (`REF`, `PAGEREF`, `NOTEREF`) or internal link points at is a warning: Word would show "Error! Reference source not found." there.
  - `{{#each}}` inside a paragraph is `ErrMisplacedBlock`. So is a range that opens in one paragraph and closes in another, as before.
  - A block tag at a table row's edge that closes inside its own paragraph is now an inline range, not the start of a row range. The exception is a range without `{{else}}` that fills a one-cell row on its own, which stays a row range: `{{#each items}}- {{.}}{{/each}}` in a one-column row still repeats the row.
  - Block tags in content controls and text boxes are still `ErrUnsupportedLocation`.
- Templating: image values. `{{image logo}}` places a picture inline, in the tag's run, from a `template.Image{Data, Width, Height, AltText, Title}` value (also `*template.Image`) anywhere in the data.
  - PNG, JPEG and GIF, validated and sized as `Run.AddImage` does: both sizes zero gives the pixel size at 96 DPI, and one zero follows from the aspect ratio.
  - `AltText` is required. A missing or invalid image, a non-image value in an `{{image}}` tag, or an image in a plain value tag is `ErrUnsupportedValue`. A missing key follows Strict or Lenient mode, and in Lenient mode nothing is placed.
  - Works in the body, tables, headers and footers (the relationship goes on the part that holds the tag) and in loops: every copy gets its own drawing id, and identical bytes are stored once. Image tags in content controls and text boxes are `ErrUnsupportedLocation`.
  - `Execute` stays atomic. Adding an image changes the package itself (media part, relationship, content type), so `Execute` records the package before the first image and restores it if execution fails.
- Templating: rich-text values. A value tag whose value is a `template.Rich{Runs: []template.RichRun{…}}` writes formatted runs in place of the tag. Each `RichRun` has `Text` (with `\n` and `\t`), tri-state `Bold`, `Italic` and `Underline`, a `Color` (`RRGGBB`) and a `Link`.
  - Each run starts from the formatting of the run holding the tag, and its own settings apply on top. The text before and after the tag keeps the tag run's formatting.
  - A `Link` becomes an external hyperlink with the document's Hyperlink style. The URL is checked as for `Paragraph.AddHyperlink`, and the relationship goes on the part holding the tag, headers and footers included.
  - A linked run drops the tag run's direct colour and underline, unless the `RichRun` sets them, so it looks like a link. The Hyperlink style replaces any character style the tag had, with a warning.
  - A link where the tag already sits inside a hyperlink, or in the result of a `HYPERLINK` field, is `ErrUnsupportedLocation`; rich runs without links work there.
  - An empty rich value inserts nothing and leaves the tag's run whole. New runs do not copy the tag run's tracked formatting change, whose id must stay unique.
  - A bad colour or an unsafe or relative URL is `ErrUnsupportedValue`. Built-in formatters other than `default` reject a rich value (`ErrFormat`).
  - It is a typed value, not markup, so data cannot inject document content. In content controls, text boxes and document properties the plain text is written, with a warning.
  - A failed `Execute` also undoes links: the relationship and the Hyperlink style it added are removed.
- Templating: `Options.MaxCopies` bounds the paragraphs, tables and rows `{{#each}}` may copy in one `Execute` (default `DefaultMaxCopies`, 100,000; negative for no limit). Beyond it, `Execute` fails with `ErrOutputLimit` in both modes.
- `Paragraph.AddSectionBreak` and `Paragraph.SectionBreak` return a `Section` that can set its own headers and footers. Before, only `Document.LastSection` could.
- `HyperlinkOptions.AllowAnyScheme` accepts link schemes besides `http:`, `https:` and `mailto:` (see Breaking). It never accepts `javascript:`, `vbscript:` or `data:`.
- `Open` limits what a file may make it do (`ErrLimitExceeded`): 10,000 ZIP entries, 512 MiB per entry and 1 GiB in total uncompressed, and XML nested 20,000 elements deep. A small hostile file used to crash the process or allocate hundreds of megabytes.
- `ErrMalformedPart`: `Open` refuses an XML part with text or a DOCTYPE before its root element.
- `ErrInvalidPartName`: `Open` refuses a file with an entry name no part may have (absolute, with a backslash, or with an empty, `.` or `..` segment), or with two entries for one part, exactly or ignoring case.

### Changed

- A table created without column widths now gets them, the way Word sizes an inserted table, so a table of empty cells no longer collapses to a sliver in Word. This applies to `Body.AddTable`, `Header`/`Footer.AddTable` and `Paragraph.InsertTableAfter`.
  - Columns that `TableOptions.ColWidth` leaves out (nil, too short, or a zero entry) share what is left of the text width evenly, on the grid and on every cell (`w:tcW`).
  - The text width depends on where the table goes:
    - **In the body:** one text column of the section holding it: the page width less the left, right and gutter margins, divided among the section's text columns (`w:cols`; the first column's width when they are unequal).
    - **In a cell:** the cell's width (its fixed `w:tcW`, else the outer grid columns it spans) less the default cell margins.
    - **In a header or footer:** the first section that uses it.
  - When the given widths leave less than half an inch per missing column, each missing column gets an even share of the whole width instead.
  - Columns with a width are unchanged.

### Fixed

- Saving no longer drops Word's attributes and unknown children from list definitions and field characters: `w15:restartNumberingAfterBreak` and `w16cid:durableId` on numbering (Word writes them on nearly every list), and `w:dirty` and `w:fldLock` on fields (Word refreshed a table of contents on open, and kept locked fields locked, only with them).
- `Open` finds the main document through an absolute relationship target (`/word/document.xml`, as the Open XML SDK writes it) and under any name, and edits are saved back to the parts they were read from. A main part named `word/document2.xml` used to lose every edit, and a styles part named in another case was overwritten with defaults. A new header or footer never overwrites a part already in the file.
- Removing elements while ranging over an iterator (`for p := range body.Paragraphs() { p.Remove() }`) removes all of them; it used to skip every other one. A proxy inside a removed table returns `ErrNotInDocument` instead of acting on the detached copy.
- Templating: a row-range tag typed with Track Changes on (inside `w:ins`) or in a content control no longer makes `Execute` recurse until the stack overflows; it is `ErrUnsupportedLocation`.
- Saving keeps every namespace prefix the content uses declared, so a document whose root carries an attribute in its own namespace (`w:conformance`) is no longer written with an undeclared prefix.
- `RunFont.SetColor` removes a theme colour (`w:themeColor`, `themeTint`, `themeShade`) from the run. Word shows a theme colour in place of the hex value, so a colour set on a run Word had given a theme colour did not show in Word.
- `RunFont` and `ParagraphFormat` setters called with their clearing value (`nil`, `""`) no longer add an empty `w:rPr` / `w:pPr` to a run or paragraph that has none.
- `Cell`, `Header` and `Footer.SetText` clean up like `Remove`: the other end of a bookmark or comment range they drop is removed too, and `Document.Bookmarks` stops listing dropped bookmarks.
- `Section.SetMargins` on a section without page margins writes the `header`, `footer` and `gutter` values the schema requires.
- Text extraction (`Paragraph.Text`, `Document.Text`, and the skip counts of `Replace`) follows nested fields: an index entry (`XE`, `TC`) no longer hides the rest of its paragraph, and a field inside another field's instruction no longer leaks its result.
- A table style read without `w:pPr`/`w:rPr` no longer writes `w:tblPr` before a run format set later, which the validator rejected.
- `Open`: a `.rels` file outside a `_rels` folder is an ordinary part, and `_rels/x.rels` belongs to part `x` (it was renamed on save). A malformed relationships part of a part that is not read no longer fails `Open`. Content types, relationship sources and media names compare ignoring case, so a case variant no longer adds a duplicate `Default` or overwrites an image.
- `wp:docPr` and bookmark ids stay within their ranges when a document already uses the largest one, and a huge `rId` number no longer makes new relationship ids overflow.
- Templating: a block or row range the data drops takes the other end of any bookmark or comment range it cut with it, and a removed bookmark that a cross-reference points at is a warning, as for inline ranges. A block whose branch or tag paragraph holds part of a field, or whose tag paragraph holds a drawing, is `ErrSplitAcrossBoundary` / `ErrMisplacedBlock` whatever the data.
- Templating: a header or footer emptied by a range keeps a final empty paragraph.
- Templating: only custom XML parts that a content control binds are filled. Add-in or SharePoint data holding `{{` no longer fails `Execute` or gets blanked.
- Templating: a value whose `String` method panics (a nil pointer) is reported as having no text form instead of crashing `Execute`, and a `json.Number` gets the same checks as a numeric string (`1e100000` is refused by `number` and `currency`).
- Templating: a paragraph with thousands of split tags is normalised in one pass; it was quadratic.

## v0.4.0: editing existing documents

Open a document, then remove and insert content, find and replace text, read its plain text and set its properties. Templates can be filled without writing Go, using the new `docxfill` command.

Every document this release generates passes the OOXML schema validator and opens without a "Repaired document" prompt in LibreOffice (checked in CI). Word and Google Docs were checked by hand. [`examples/edit`](examples/edit) edits the report that [`examples/report`](examples/report) builds.

### Added

- `Document.Text()`, `Body.Text()`, `Header.Text()` and `Footer.Text()` return a story's plain text. Every paragraph ends with `\n`. In a table, cells are separated by `\t` and each row ends with `\n`, and a cell's paragraphs are joined with `\n`. Headers and footers are not part of `Document.Text()`. Text in text boxes is not included yet.
- `Document.CoreProperties()` reads and writes the core document properties (`docProps/core.xml`): `Title`, `Subject`, `Author`, `Keywords`, `Description`, `Category`, `LastModifiedBy`, `Revision`, `Created` and `Modified`.
  - Setting a property on a document without the part creates it. An empty string or a zero time removes the property.
  - A document whose properties are not changed keeps `core.xml` byte-for-byte.
  - Properties this API does not name are kept.
  - `Modified` and `LastModifiedBy` are not updated automatically on save.
- Paragraph tab stops, borders and shading on `ParagraphFormat`, so they work for paragraphs and paragraph styles alike:
  - Tab stops: `TabStops`, `SetTabStops`, `AddTabStop`, `RemoveTabStop` and `ClearTabStop`, with `TabAlign*` alignments and `TabLeader*` fill characters. Stops are written sorted by position. `ClearTabStop` cancels a stop inherited from the style.
  - Borders: `SetBorders(ParagraphBorderOptions{Top, Left, Bottom, Right, Between, Bar})`, `Borders` and `ClearBorders`.
  - Shading: `SetShading(fill)` and `Shading`.
- Structural editing of existing documents:
  - Removal: `Paragraph.Remove()`, `Table.Remove()`, `Row.Remove()` and `Run.Remove()`. They return `ErrNotInDocument` (already removed), `ErrSectionBreak` (the paragraph carries a section break), `ErrUnbalancedField` (the content holds only part of a field, such as the start of a table of contents) or `ErrLastRow`.
  - A removal also removes the other end of any bookmark or comment range it cuts.
  - A cell, header or footer always keeps a final paragraph.
  - Removing the row where a vertical merge starts passes the start to the row below.
  - Insertion: `Paragraph.InsertParagraphBefore/After(text)`, `Table.InsertParagraphBefore/After(text)`, `Paragraph.InsertTableAfter(rows, cols, opts)` and `Table.InsertRow(i, opts)`.
  - `InsertRow` copies the neighbouring row's cell structure, widths, borders, shading and paragraph formatting, and extends a vertical merge it is inserted into.
- Find and replace: `Document.Replace(old, new, ReplaceOptions)` and `Paragraph.Replace`.
  - Text that Word split across runs (spell-check marks, formatting or revision changes) is found. The replacement takes the formatting of the run holding the match's first character.
  - `\n` and `\t` in the replacement become a line break and a tab.
  - Options: `IgnoreCase`, `SkipHeaders`, `SkipFooters` and `Limit`.
  - The result reports `Count`, and in `Skipped` the matches that could not be replaced: those split by a field, bookmark or hyperlink edge, those inside content controls or tracked insertions, and those inside a table of contents. Field results are replaced; field instructions are not searched.
- `cmd/docxfill`: fill a template from JSON on the command line.
  - `docxfill [-lenient] -o out.docx template.docx data.json`, where `data.json` may be `-` for stdin and `-o -` writes to stdout.
  - `docxfill -placeholders template.docx` lists the template's tags.
  - Warnings go to stderr. Exit status is 2 for template or data errors (each one listed), and 1 for usage or file errors.
  - The output is written only on success, never partially.

### Fixes

- A table created without a style (`AddTable(…, TableOptions{})`) had no `w:tblPr`, which the schema requires. It now always has one.
- `TableOptions.ColWidth` was written only on the table grid. Word lays out an autofit table from the cell widths, so a table whose cells were still empty collapsed to a sliver (LibreOffice was not affected). The width is now also written on every cell of the column (`w:tcW`).

### Behaviour changes

- `Paragraph.Text()` (and `Hyperlink.Text()`) now include text inside content the library keeps unparsed: tracked insertions (`w:ins`), smart tags, inline content controls, simple fields and custom XML. Tracked deletions (`w:del`, `w:moveFrom`) are still excluded. Before, all of this text was silently dropped.
- `Cell.Text()` now includes nested tables (laid out as in `Body.Text()`) and content controls in the cell.
- Templating: whether a paragraph is a block tag (`{{#each}}`, `{{/if}}`, …) is now decided on its whole visible text, including text in tracked insertions and content controls. A block tag typed with track changes on now works. A block-tag paragraph that also holds other inserted text used to be removed along with that text; it is now reported as a misplaced block tag.

## v0.3.0: report building and templating

Everything needed to generate a professional report: from scratch with the API, or by filling a Word template from JSON data.

Every document this release generates, and every template it fills, passes the OOXML schema validator and opens without a "Repaired document" prompt in Word, LibreOffice and Google Docs. LibreOffice is checked in CI on every change; the Word and Google Docs checks were done by hand.

### Templating: new package `docx/template`

Write placeholders in an ordinary Word document, then fill it:

```go
warnings, err := template.Execute(doc, data, template.Options{Mode: template.Strict})
```

- **Tags:** `{{client.name}}` values with dotted paths, `{{#each}}` loops, `{{#if}}` and `{{#unless}}` blocks. Inside a loop, `{{.field}}` is a field of the current item and `{{.}}` is the item itself. Loops and blocks nest.
- **Where block tags go:** alone in their own paragraph, so the paragraphs and tables between the two tags repeat or disappear; or at the edges of table rows, so the rows repeat.
- **Where tags work:** body, tables, headers and footers, plus content controls and text boxes, such as Word's built-in cover pages.
- **Word's run splits:** a tag that Word stored in several pieces, because of spell-check marks, formatting changes or revision ids, is rejoined using the formatting of the piece that holds `{{`.
- **Data-bound content controls** (a cover page's Title or Date) show values stored in the document properties or custom XML. Those are filled too, so Word shows the filled value when it opens the file.
- **Tables of contents** repeat heading text, tags included. They are left for Word to rebuild: call `doc.SetUpdateFieldsOnOpen(true)`. `Execute` warns if a TOC holds tags and you haven't.
- **Modes and errors:** `Strict` (the default) returns one `*template.Error` that lists every missing key and malformed tag, with its location, and leaves the document unchanged. `Lenient` writes missing values as empty text and returns warnings.
- **Checking a template:** `template.Placeholders(doc)` lists a template's tags, so data can be checked against it before rendering.
- **Repeated content** gets fresh drawing ids and keeps bookmarks on the first copy only, so Word sees no duplicates.
- **Tested** against templates made in Word itself.

Not supported yet: `{{else}}`, helpers, conditions inside a paragraph, rich-text and image values, and tags in footnotes, endnotes and comments (`Execute` warns about those).

### Report building

| Feature | API |
|---|---|
| Inline images | `Run.AddImage(r, ImageOptions)` (PNG, JPEG, GIF), `Run.Images()`, `Image.Size/SetSize/AltText/Bytes`; identical images are stored once |
| Hyperlinks | `Paragraph.AddHyperlink(url, opts)`, `AddInternalLink(bookmark, opts)`, `Hyperlinks()`, `Hyperlink.AddRun/URL/Anchor/Text` |
| Bookmarks | `Paragraph.AddBookmark(name)`, `Document.Bookmark(name)`, `Document.Bookmarks()` |
| Styles | `Document.Styles()`, `Styles.ByID/All/AddParagraphStyle/AddCharacterStyle/AddTableStyle/EnsureBuiltin`, `Style.Format()/Font()/SetBasedOn/SetNext`, document defaults |
| Table formatting | `Table/Cell.SetBorders(BorderOptions)`, `SetWidth(TableWidth)`, `Table.SetCellMargins/SetLayout`, `Cell.SetShading`, `Row.SetHeader/SetCantSplit` |
| Fields | `Paragraph.AddField/AddPageNumber/AddPageCount/Fields()`, `Document.AddTOC(opts)`, `Document.SetUpdateFieldsOnOpen(bool)`; `Fields()` also finds fields that span paragraphs, such as a Word-made TOC |
| Cell, header and footer text | `Cell/Header/Footer.SetText(s)` replaces the content with one paragraph and returns it |

Examples: [`examples/report`](examples/report) builds a report with every feature; [`examples/template_report`](examples/template_report) fills a template from JSON.

### Behaviour changes

Check these when upgrading from v0.2.0:

- **`Cell`, `Header` and `Footer.AddParagraph` now append**, like `Body.AddParagraph`. Before, they inserted before the last paragraph. A new cell, header or footer holds one empty paragraph: fill it with `SetText`, or `AddParagraph` adds a second one.
- **`Header` and `Footer.AddTable` append** the table, followed by an empty paragraph, because Word wants a header or footer to end with one.
- **Properties are written in schema order.** Paragraph, run and section properties are sorted into the order the schema requires when saved. Input that was out of order is normalised; valid input is unchanged.
- **Left and right indents** are written as `w:left` / `w:right`, which every Word version accepts. `w:start` / `w:end` are still read.
- **`Styles.EnsureBuiltin`** returns the document's existing equivalent style when there is one, such as `Standard` in a localized template instead of a second `Normal`. Apply the returned `Style.ID()`, not the constant.
- **`AddBookmark`, `AddHyperlink`, `AddInternalLink` and `AddTOC` return an `error`** for invalid names, URLs or options.

### Fixes

- **Revision ids kept:** paragraphs and runs keep their `w:rsid*` and `w14:paraId` attributes on save. Before, an unchanged save dropped them.
- **Headers and footers:** header and footer references are written before the page size and margins, as the schema requires. Every v0.2.0 document with a header or footer was affected.
- **Table rows:** `w:tblPrEx` is written before `w:trPr`.
- **Unique ids:** drawing and bookmark ids stay unique across the whole document, including inside content controls, tracked changes and text boxes. Duplicates are a cause of Word's "unreadable content" warning.
- **Empty defaults:** an empty `w:rPrDefault` / `w:pPrDefault` is written back as it was.
- **Elements in no namespace:** an unknown element in no namespace inside a namespaced one is written with `xmlns=""`. Before, it fell into its parent's namespace on save, and on the next open it was read back as a different element.
- **Faster many-image reports:** adding many images or bookmarks no longer rescans the whole document for each one.

## v0.2.0: tables, lists, sections, headers and footers

First tagged release. Licensed under Apache-2.0.

- Paragraphs and runs with paragraph and run formatting.
- Tables with merged cells.
- Numbered and bulleted lists with restart.
- Multi-section documents with default, first-page and even-page headers and footers.
- Document settings (`EvenAndOddHeaders`, `DefaultTabStop`).
- Unmodelled content is kept on round-trip: same names, attributes, child order and text. Namespace prefixes may be re-canonicalised.
