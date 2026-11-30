// Command merge appends documents to a first one: a cover letter followed
// by reports, a contract followed by its annexes.
//
//	go run ./examples/merge -o merged.docx cover.docx report1.docx report2.docx
//
// Each appended document starts on a new page. With -keep-sections it keeps
// its own page layout, headers and footers; without, it takes the first
// document's. With -rename-styles it keeps its own look where both documents
// define a style with the same name; without, it takes the first
// document's. Warnings (comments not copied, bookmarks renamed, ...) are
// printed.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/theAstiv/docx-go/docx"
)

func main() {
	out := flag.String("o", "merged.docx", "output file")
	keep := flag.Bool("keep-sections", false, "keep each appended document's page layout, headers and footers")
	rename := flag.Bool("rename-styles", false, "keep each appended document's own styles where names clash")
	flag.Parse()
	if flag.NArg() < 2 {
		log.Fatal("usage: merge [-o out.docx] [-keep-sections] [-rename-styles] first.docx next.docx...")
	}

	d := open(flag.Arg(0))
	opts := docx.AppendOptions{PageBreakBefore: true}
	if *keep {
		opts.Sections = docx.KeepSourceSections
	}
	if *rename {
		opts.StyleConflict = docx.RenameSourceStyles
	}
	for _, name := range flag.Args()[1:] {
		issues, err := d.AppendDocument(open(name), opts)
		if err != nil {
			log.Fatalf("%s: %v", name, err)
		}
		for _, is := range issues {
			fmt.Printf("%s: %s\n", name, is.Message)
		}
	}

	f, err := os.Create(*out) // #nosec G304 -- path is the explicit CLI argument
	if err != nil {
		log.Fatal(err)
	}
	if err := d.Save(f); err != nil {
		_ = f.Close()
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
	log.Printf("Written %s", *out)
}

func open(name string) *docx.Document {
	data, err := os.ReadFile(name) // #nosec G304 -- path is an explicit CLI argument
	if err != nil {
		log.Fatal(err)
	}
	d, err := docx.OpenBytes(data)
	if err != nil {
		log.Fatalf("%s: %v", name, err)
	}
	return d
}
