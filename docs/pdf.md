# Converting to PDF

docx-go writes `.docx` files; it has no layout engine, so it cannot write a PDF
itself. To get one, let LibreOffice lay the document out, either by running
`soffice` yourself or by sending the file to a [Gotenberg](https://gotenberg.dev)
server, which wraps LibreOffice in an HTTP API.

[`examples/pdf`](../examples/pdf) has both, with no dependency beyond the
standard library:

| File | What it does |
|---|---|
| [`soffice.go`](../examples/pdf/soffice.go) | `convertSoffice(ctx, soffice, docx)`: runs `soffice --headless --convert-to pdf` under a context deadline, with its own profile directory per call |
| [`gotenberg.go`](../examples/pdf/gotenberg.go) | `convertGotenberg(ctx, client, baseURL, docx, fields)`: a `mime/multipart` POST to `/forms/libreoffice/convert` |

Copy the one you need. To try them:

```sh
go run ./examples/pdf report.pdf                                 # soffice on PATH
go run ./examples/pdf -soffice "C:\Program Files\LibreOffice\program\soffice.exe" -in my.docx my.pdf
docker run --rm -p 3000:3000 gotenberg/gotenberg:8
go run ./examples/pdf -gotenberg http://localhost:3000 -in my.docx my.pdf
```

Without `-in`, the example converts a small generated document with a table of
contents and "Page X of Y" in the footer.

The tests that run a real converter skip unless they are told where it is:

```sh
SOFFICE=soffice go test ./examples/pdf
GOTENBERG_URL=http://localhost:3000 go test ./examples/pdf
```

The repository's LibreOffice image ([`tools/libreoffice/Dockerfile`](../tools/libreoffice/Dockerfile),
used by [`scripts/libreoffice-smoke.sh`](../scripts/libreoffice-smoke.sh) in CI)
has no Go, so build the test binary for Linux and run it there:

```sh
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go test -c -o pdf.test ./examples/pdf
docker build -t docx-go-libreoffice tools/libreoffice
docker run --rm -v "$PWD:/w" -w /w -e SOFFICE=soffice --entrypoint /w/pdf.test docx-go-libreoffice -test.v
```

## soffice or Gotenberg

Both lay the document out with LibreOffice, so they agree on layout given the
same LibreOffice version and fonts. They differ in what you run and what you
have to handle yourself.

**Run soffice** when LibreOffice can be installed where your program runs (or in
its container image) and conversions are occasional. Nothing else to deploy.
You handle what Gotenberg would:

- **One profile per run.** A second `soffice` started with a profile another one
  is using hands its arguments to the first and exits 0 without converting.
  `convertSoffice` gives each call a fresh `-env:UserInstallation` directory,
  which costs a second or two of start-up per conversion.
- **Warm up once.** The first start on a machine also creates shared state (the
  shared extension repository, the fontconfig cache). Two first starts at once
  crashed one of them in about one run in ten in our tests (LibreOffice 7.4).
  Convert one document on its own before converting in parallel; in a container
  image, do it at build time. (`soffice --headless --terminate_after_init` is
  not enough: concurrent conversions after it still crashed.)
- **Check the output, not the exit status.** `soffice` can exit 0 without writing
  a PDF. `convertSoffice` reads the PDF from `--outdir` and fails if it is not
  there. It also forces the Word import filter (`--infilter`): otherwise
  LibreOffice imports a file it cannot read as plain text and "converts" that.
- **Timeouts kill a process tree.** On Linux `soffice` is a script that starts
  `soffice.bin`; on a timeout `convertSoffice` kills the whole process group
  (`killgroup_unix.go`). On Windows only `soffice.exe` is killed.
- **Fields are not updated.** A table of contents shows its cached result (see
  [Fields](#fields-table-of-contents-and-page-numbers)).

**Run Gotenberg** when you convert often or from several processes, or don't
want LibreOffice next to your program. It queues conversions, restarts
LibreOffice every 10 conversions (`--libreoffice-restart-after`), updates the
table of contents before exporting, and ships many fonts. The costs: another
service (the `gotenberg/gotenberg:8` image is about 2.4 GB), a network hop, and
the document leaves your process. Gotenberg has no authentication unless you
turn it on (`--api-enable-basic-auth`), so keep it on a private network. It has
its own request time limit (`--api-timeout`, 30 s by default) besides the
context deadline you pass.

## Fonts

LibreOffice draws text with the fonts installed where it runs. A font the
document names that is not installed is replaced:

- by a **metric-compatible** font if one is installed: Carlito for Calibri,
  Caladea for Cambria, Liberation Sans, Serif and Mono for Arial, Times New Roman
  and Courier New. Glyphs differ slightly, but every line breaks where it does
  in Word, so pages match.
- otherwise by whatever fontconfig picks, often DejaVu Sans. It is wider than
  most fonts it replaces, so lines wrap differently, tables grow, and the page
  count can change.

docx-go's built-in styles (`EnsureBuiltin`) use Calibri Light for the title and
headings, like Word's. So either:

- **Install the fonts** where LibreOffice runs: the template's own fonts if you
  have a licence for server use, or at least the metric-compatible ones. On
  Debian and Ubuntu: `apt-get install fonts-crosextra-carlito
  fonts-crosextra-caladea fonts-liberation2`. Elsewhere, copy the `.ttf` files to
  `/usr/local/share/fonts/` and run `fc-cache -f`. The repository's
  `tools/libreoffice` image installs only `libreoffice-writer`, which brings
  DejaVu, so it is fine for smoke tests but not for output people read. The
  Gotenberg image already has Carlito, Caladea, Liberation and Noto; to add your
  own, build an image `FROM gotenberg/gotenberg:8` that copies them in.
- **Embed the fonts in the template.** In Word: *File → Options → Save → Embed
  fonts in the file*. Word skips fonts whose licence forbids embedding, and with
  *Do not embed common system fonts* (on by default) it skips Calibri and the
  like. LibreOffice reads embedded fonts when it opens the file, and docx-go
  keeps them, like every part it does not model, when it opens and saves a
  template. Embedding makes the file larger.

To see which fonts a PDF actually used, run `pdffonts out.pdf` (poppler-utils).

## Fields: table of contents and page numbers

Page numbers and page counts (`AddPageNumber`, `AddPageCount`) are worked out
during layout, so they are right in both routes.

A table of contents is different. Its entries are stored in the document as
the result of the last update. `Document.SetUpdateFieldsOnOpen(true)` asks
**Word** to rebuild it when the file opens; LibreOffice ignores that setting,
and a plain `soffice --convert-to pdf` exports the stored result:

- a TOC made with `Document.AddTOC` shows its placeholder, "Right-click to
  update table of contents.";
- a TOC in a Word template shows the headings as they were when the template
  was last saved, tags included, not the filled ones.

What to do:

- **Use Gotenberg.** It updates indexes before exporting (the `updateIndexes`
  form field, on by default; we checked Gotenberg 8.40, which rebuilt the TOC,
  and `updateIndexes=false`, which left the placeholder).
- With soffice, leave the TOC out of documents meant for PDF, or update the
  document's indexes through LibreOffice's UNO API before exporting; plain
  `soffice` has no command-line switch for it.
- If the headings never depend on data, update the TOC in Word before saving
  the template; its stored result is then right.

## Images: about 1.5 MB per page

The `.docx` holds each image exactly as you added it, and LibreOffice has to
read every one of them. Keep the images on a page to about **1.5 MB** in total,
which is enough for a full-page photo as JPEG at print resolution:

- **Resize before adding.** 300 dpi at the size shown on the page is enough for
  print, 150 dpi for the screen: an image 6 inches wide needs at most 1800 pixels.
  Resize before `Run.AddImage` or before putting a `template.Image` in the data.
- **JPEG for photos, PNG for diagrams and screenshots.** A photo as PNG is
  several times larger and slower: in our test a 2400-pixel photo-like image
  took 6.5 s to convert in Gotenberg as a 5.7 MB PNG and 1.2 s as a 1.5 MB JPEG.
- **Ask the PDF export to downsample** as a safety net. Gotenberg 8 writes images
  into the PDF at full resolution unless told otherwise: a 6 MB JPEG made a 6 MB
  PDF page. The example sends `reduceImageResolution=true` and
  `maxImageResolution=300` (which brought that page to 0.38 MB), and passes the
  same filter options to soffice (`ReduceImageResolution`, `MaxImageResolution`;
  the JSON form of filter options needs LibreOffice 7.4 or later). Downsampling
  makes the PDF smaller; resizing before adding also makes the `.docx` smaller.

Large images also make the upload to Gotenberg larger; its
`--api-body-limit` caps the request size.

## Versions tested

LibreOffice 7.4.7 (Debian bookworm, the `tools/libreoffice` image) through
`soffice`, and Gotenberg 8.40.0 (LibreOffice 26.8.2), on 2026-11-30.
