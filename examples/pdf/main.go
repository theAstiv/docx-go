// Command pdf converts a .docx to PDF, with a local LibreOffice (soffice) or
// a Gotenberg server. docx-go has no PDF renderer of its own; both routes lay
// the document out with LibreOffice. See docs/pdf.md for fonts, fields and
// images.
//
// Usage:
//
//	go run ./examples/pdf [-in input.docx] [-soffice path] [-timeout 2m] [output.pdf]
//	go run ./examples/pdf -gotenberg http://localhost:3000 [-in input.docx] [output.pdf]
//
// Without -in it converts a small generated document with a table of
// contents and page numbers. The conversion code is in soffice.go and
// gotenberg.go; copy whichever you need.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/theAstiv/docx-go/docx"
)

func main() {
	in := flag.String("in", "", "`.docx` to convert (default: a generated sample)")
	soffice := flag.String("soffice", "soffice", "soffice binary")
	gotenberg := flag.String("gotenberg", "", "Gotenberg base `URL`; when set, convert there instead of with soffice")
	timeout := flag.Duration("timeout", 2*time.Minute, "time limit for the conversion")
	flag.Parse()
	out := "document.pdf"
	if flag.NArg() > 0 {
		out = flag.Arg(0)
	}

	var src []byte
	var err error
	if *in != "" {
		src, err = os.ReadFile(*in) // #nosec G304 -- the input path is chosen by the user running the example.
	} else {
		src, err = sample()
	}
	if err != nil {
		log.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	var pdf []byte
	if *gotenberg != "" {
		pdf, err = convertGotenberg(ctx, http.DefaultClient, *gotenberg, src, gotenbergImageOptions)
	} else {
		pdf, err = convertSoffice(ctx, *soffice, src)
	}
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(out, pdf, 0o600); err != nil {
		log.Fatal(err)
	}
	log.Printf("Written %s (%d bytes)", out, len(pdf))
}

// sample builds a short document with a table of contents, headings and
// "Page X of Y" in the footer, and returns it saved.
func sample() ([]byte, error) {
	d := docx.New()
	styles := d.Styles()
	h1 := styles.EnsureBuiltin(docx.StyleHeading1).ID()
	body := d.Body()

	if _, err := d.AddTOC(docx.TOCOptions{Levels: "1-1"}); err != nil {
		return nil, fmt.Errorf("toc: %w", err)
	}
	for i, title := range []string{"Summary", "Findings", "Next steps"} {
		h := body.AddParagraph()
		h.Format().SetStyle(h1)
		h.AddRun(fmt.Sprintf("%d. %s", i+1, title))
		body.AddParagraph().AddRun("Text of the section " + title + ".")
	}

	fp := d.LastSection().SetFooter(docx.FooterDefault).SetText("")
	fp.Format().SetAlignment(docx.AlignCenter)
	fp.AddRun("Page ")
	fp.AddPageNumber()
	fp.AddRun(" of ")
	fp.AddPageCount()

	// Word refreshes the TOC on open; LibreOffice does not (docs/pdf.md).
	d.SetUpdateFieldsOnOpen(true)

	var buf bytes.Buffer
	if err := d.Save(&buf); err != nil {
		return nil, fmt.Errorf("save: %w", err)
	}
	return buf.Bytes(), nil
}
