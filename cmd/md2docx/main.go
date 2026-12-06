// Command md2docx converts a Markdown file (CommonMark with GitHub's tables,
// strikethrough, task lists and autolinks) to a Word document, using
// docx-go's public API.
//
// Usage:
//
//	md2docx [-reference ref.docx] [-o out.docx] input.md
//
// input.md may be "-" to read standard input. Without -o the document is
// written next to the input with the extension .docx (input.md → input.docx);
// reading standard input needs -o, which may be "-" for standard output.
//
// With -reference, the document starts as a copy of ref.docx: its styles,
// numbering, page size, margins, headers and footers are kept, and its body
// is cleared. A style the reference already has (Heading 1–6, Source Code,
// Verbatim Char, Block Text, Table Grid; found by id or by display name) is
// used as it is, so the reference decides how the output looks. Content the
// public API cannot remove (a paragraph that ends a section, a field that
// spans paragraphs, a block content control) stays in place, with a warning.
//
// Mapping:
//
//   - headings → Heading 1–6; paragraphs → Normal
//   - bullet and ordered lists, nested → Word numbering; an ordered list
//     keeps its start number
//   - code blocks → one Source Code paragraph per block (monospace, shaded),
//     lines separated by line breaks, spaces and tabs kept
//   - inline code → Verbatim Char (monospace)
//   - emphasis, strong, strikethrough → italic, bold, struck-through runs
//   - block quotes → Block Text paragraphs (indented, with a left border)
//   - tables → Table Grid, header row bold and repeated on each page,
//     column alignment kept
//   - links → hyperlinks (http, https and mailto only); a link to "#id"
//     goes to the heading with that id
//   - images with a local path → inline pictures (PNG, JPEG, GIF), relative
//     to the Markdown file (to the working directory for standard input)
//     and scaled down to the text width
//   - thematic breaks → an empty paragraph with a bottom border
//   - hard line breaks and <br> → line breaks; soft line breaks → a space
//
// What cannot be written is skipped with a warning on standard error: links
// to relative paths or other schemes (their text is kept), remote or
// unreadable images (their alt text is kept), raw HTML. Images are read from
// any local path the Markdown names, so convert untrusted Markdown with care.
//
// Exit status: 0 on success (warnings may have been printed), 1 for a usage,
// input or output error. The output file is written only on success, and
// never partially.
//
// md2docx is a module of its own (it depends on goldmark, the library does
// not), tagged separately as cmd/md2docx/vX.Y.Z:
//
//	go install github.com/theAstiv/docx-go/cmd/md2docx@latest
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/theAstiv/docx-go/docx"
)

// Exit statuses.
const (
	exitOK    = 0
	exitError = 1
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("md2docx", flag.ContinueOnError)
	fs.SetOutput(stderr)
	ref := fs.String("reference", "", "take styles, numbering and page setup from this .docx")
	out := fs.String("o", "", `output .docx ("-" for standard output; default: the input name with .docx)`)
	fs.Usage = func() {
		say(stderr, "usage: md2docx [-reference ref.docx] [-o out.docx] input.md")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return exitError
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return exitError
	}
	in := fs.Arg(0)
	if *out == "" {
		if in == "-" {
			say(stderr, "md2docx: -o is required when reading standard input")
			return exitError
		}
		*out = strings.TrimSuffix(in, filepath.Ext(in)) + ".docx"
	}

	src, baseDir, name, err := readInput(in, stdin)
	if err != nil {
		say(stderr, "md2docx:", err)
		return exitError
	}

	var doc *docx.Document
	if *ref != "" {
		doc, err = openDocx(*ref)
		if err != nil {
			say(stderr, "md2docx:", err)
			return exitError
		}
		for _, w := range clearBody(doc) {
			sayf(stderr, "md2docx: %s: %s\n", *ref, w)
		}
	} else {
		doc = docx.New()
	}

	for _, w := range convert(doc, src, baseDir) {
		sayf(stderr, "md2docx: %s: %s\n", name, w)
	}
	if err := writeDocx(doc, *out, stdout); err != nil {
		say(stderr, "md2docx:", err)
		return exitError
	}
	return exitOK
}

// readInput returns the Markdown in path (standard input for "-"), the
// directory its images are relative to, and its name for messages.
func readInput(path string, stdin io.Reader) (src []byte, baseDir, name string, err error) {
	if path == "-" {
		src, err = io.ReadAll(stdin)
		if err != nil {
			return nil, "", "", fmt.Errorf("standard input: %w", err)
		}
		return src, ".", "standard input", nil
	}
	src, err = os.ReadFile(path) // #nosec G304 -- path is the explicit CLI argument
	if err != nil {
		return nil, "", "", err
	}
	return src, filepath.Dir(path), path, nil
}

func openDocx(path string) (*docx.Document, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- path is the explicit CLI argument
	if err != nil {
		return nil, err
	}
	doc, err := docx.OpenBytes(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return doc, nil
}

// clearBody removes the reference document's body content, keeping its final
// section properties (page size, margins, headers and footers). It returns a
// warning for content the public API cannot remove.
func clearBody(doc *docx.Document) []string {
	body := doc.Body()
	for t := range body.Tables() {
		_ = t.Remove() // a top-level table holding half a field is kept; reported below
	}
	var sections, fields int
	for p := range body.Paragraphs() {
		switch err := p.Remove(); {
		case errors.Is(err, docx.ErrSectionBreak):
			sections++
		case errors.Is(err, docx.ErrUnbalancedField):
			fields++
		}
	}
	var warnings []string
	if sections > 0 {
		warnings = append(warnings, fmt.Sprintf("%d paragraph(s) ending a section kept; the Markdown goes into the last section", sections))
	}
	if fields > 0 {
		warnings = append(warnings, fmt.Sprintf("%d paragraph(s) holding part of a field that spans paragraphs (such as a table of contents) kept", fields))
	}
	if sections == 0 && fields == 0 && body.Text() != "" {
		warnings = append(warnings, "body content the public API cannot remove (such as a content control) kept before the Markdown")
	}
	return warnings
}

// writeDocx saves doc to path, or to stdout when path is "-". A file is
// written to a temporary name in the same directory and renamed into
// place, so a failure never leaves a partial document.
func writeDocx(doc *docx.Document, path string, stdout io.Writer) error {
	var buf bytes.Buffer
	if err := doc.Save(&buf); err != nil {
		return err
	}
	if path == "-" {
		_, err := stdout.Write(buf.Bytes())
		return err
	}
	tmp, err := createTemp(filepath.Dir(path))
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, err = tmp.Write(buf.Bytes())
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// createTemp creates a new file with a random name in dir. Unlike
// os.CreateTemp (mode 0600), it is created with mode 0666 less the umask, as
// os.Create would, so the renamed output is readable like any other file the
// user writes.
func createTemp(dir string) (*os.File, error) {
	for range 100 {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return nil, err
		}
		name := filepath.Join(dir, ".md2docx-"+hex.EncodeToString(b[:])+".docx")
		// #nosec G302 G304 -- a new output document next to the one the user named; 0666 is filtered by the umask
		f, err := os.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o666)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return f, err
	}
	return nil, fmt.Errorf("no free temporary name in %s", dir)
}

// say and sayf print a line of output. A failed write to the terminal or a
// closed pipe cannot be reported anywhere, so its error is dropped.
func say(w io.Writer, a ...any) { _, _ = fmt.Fprintln(w, a...) }

func sayf(w io.Writer, format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }
