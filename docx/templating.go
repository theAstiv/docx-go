package docx

import (
	"errors"
	"fmt"

	"github.com/theAstiv/docx-go/docx/internal/bridge"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
	"github.com/theAstiv/docx-go/internal/parts"
	itemplate "github.com/theAstiv/docx-go/internal/template"
)

func init() {
	bridge.Stories = templateStories
	bridge.UnparsedParts = func(d any) map[string][]byte {
		doc, ok := d.(*Document)
		if !ok || doc == nil || doc.pkg == nil {
			return nil
		}
		return doc.pkg.UnparsedStoryParts()
	}
	bridge.UnparsedIDs = func(d any) (docPr, annotations []int64) {
		doc, ok := d.(*Document)
		if !ok || doc == nil || doc.pkg == nil {
			return nil, nil
		}
		scan := new(wml.IDScan)
		doc.pkg.ScanUnparsed(scan)
		return scan.DocPr, scan.Annotations
	}
	bridge.BoundParts = func(d any) map[string][]byte {
		doc, ok := d.(*Document)
		if !ok || doc == nil || doc.pkg == nil {
			return nil
		}
		return doc.pkg.BoundDataParts()
	}
	bridge.SetPart = func(d any, path string, data []byte) {
		if doc, ok := d.(*Document); ok && doc != nil && doc.pkg != nil {
			doc.pkg.SetPartData(path, data)
		}
	}
	bridge.AddImage = templateImage
	bridge.AddHyperlink = templateHyperlink
	bridge.Include = templateInclude
	bridge.IncludeSource = templateIncludeSource
	bridge.Snapshot = func(d any) (func(), error) {
		doc, ok := d.(*Document)
		if !ok || doc == nil || doc.pkg == nil {
			return func() {}, nil
		}
		s, err := doc.pkg.Snapshot()
		if err != nil {
			return nil, fmt.Errorf("docx: %w", err)
		}
		return func() { doc.pkg.Restore(s) }, nil
	}
}

// templateHyperlink adds a link for a template rich-text run, with the
// rules Paragraph.AddHyperlink applies: an absolute http:, https: or
// mailto: URL (data never gets AllowAnyScheme), the
// relationship on the part holding the link, the document's own Hyperlink
// style.
func templateHyperlink(d any, part, url string) (relID, styleID string, err error) {
	doc, ok := d.(*Document)
	if !ok || doc == nil || doc.pkg == nil {
		return "", "", errors.New("docx: no document to add the link to")
	}
	if err := validateHyperlinkURL(url, false); err != nil {
		return "", "", fmt.Errorf("%w: %w", itemplate.ErrUnsupportedValue, err)
	}
	relID = doc.pkg.AddExternalHyperlink(part, url)
	styleID = string(StyleHyperlink)
	if doc.pkg.StyPart != nil {
		if s := (&Styles{st: doc.pkg.StyPart.Styles()}).EnsureBuiltin(StyleHyperlink); s != nil {
			styleID = s.ID()
		}
	}
	return relID, styleID, nil
}

// templateImage places a template image value: the same validation, sizing
// and storage as Run.AddImage, with the wp:docPr id the template engine
// allocated.
func templateImage(d any, part string, img itemplate.ImageValue, docPrID int64) (*wml.CT_Drawing, error) {
	doc, ok := d.(*Document)
	if !ok || doc == nil || doc.pkg == nil {
		return nil, errors.New("docx: no document to add the image to")
	}
	opts := ImageOptions{Width: EMU(img.Width), Height: EMU(img.Height), AltText: img.AltText, Title: img.Title, FallbackPNG: img.FallbackPNG}
	pic, err := newPicture(doc.pkg, part, img.Data, opts, func() int64 { return docPrID })
	if err != nil && (errors.Is(err, ErrUnsupportedImage) || errors.Is(err, ErrInvalidImageSize) || errors.Is(err, ErrImageTooLarge)) {
		// The caller's image data is unusable: an issue, not a failure.
		return nil, fmt.Errorf("%w: %w", itemplate.ErrUnsupportedValue, err)
	}
	return pic, err
}

// templateInclude copies src's body into doc for a template include tag, as
// Body.InsertDocument does with the default options (the target's styles
// win, src's sections are dropped), with the ids the template engine hands
// out. The blocks are placed by the engine; the notes they refer to are in
// doc's notes parts already.
func templateInclude(d, s any, ids itemplate.IncludeIDs) (*itemplate.Included, error) {
	doc, ok := d.(*Document)
	if !ok || doc == nil || doc.pkg == nil {
		return nil, errors.New("docx: no document to include into")
	}
	src, ok := s.(*Document)
	if !ok || src == nil || src.pkg == nil {
		return nil, errors.New("docx: no document to include")
	}
	bc, err := doc.pkg.CopyBody(src.pkg, parts.KeepTarget, parts.IDSource{
		NextDocPr:   ids.NextDocPr,
		Annotations: ids.Revisions,
		Bookmarks:   ids.Bookmarks,
	})
	if err != nil {
		return nil, fmt.Errorf("docx: include: %w", err)
	}
	inc := &itemplate.Included{Blocks: bc.Blocks, Notes: nil, Warnings: nil}
	for _, kn := range []struct {
		kind  parts.NoteKind
		notes []*wml.CT_FtnEdn
	}{{parts.Footnotes, bc.Footnotes}, {parts.Endnotes, bc.Endnotes}} {
		path := doc.pkg.NotePath(kn.kind)
		for _, n := range kn.notes {
			inc.Notes = append(inc.Notes, itemplate.Story{Part: path, Blocks: &n.Children, FinalParagraph: true, Includes: false})
		}
	}
	for _, is := range mergeIssues(&bc.MergeResult) {
		inc.Warnings = append(inc.Warnings, is.Message)
	}
	return inc, nil
}

// templateIncludeSource returns a copy of src's body and of its notes for
// the template structure check.
func templateIncludeSource(s any) (*itemplate.Included, error) {
	src, ok := s.(*Document)
	if !ok || src == nil || src.pkg == nil || src.pkg.DocPart == nil || src.pkg.DocPart.Body() == nil {
		return nil, errors.New("docx: no document to include")
	}
	inc := &itemplate.Included{Blocks: nil, Notes: nil, Warnings: nil}
	for _, b := range src.pkg.DocPart.Body().Children {
		c, err := wml.Clone(b)
		if err != nil {
			return nil, fmt.Errorf("docx: include: %w", err)
		}
		inc.Blocks = append(inc.Blocks, c)
	}
	for _, kind := range []parts.NoteKind{parts.Footnotes, parts.Endnotes} {
		path := src.pkg.NotePath(kind)
		for _, n := range src.pkg.NoteList(kind) {
			if !n.IsNormal() {
				continue
			}
			kids := make([]wml.BlockElement, 0, len(n.Children))
			for _, b := range n.Children {
				c, err := wml.Clone(b)
				if err != nil {
					return nil, fmt.Errorf("docx: include: %w", err)
				}
				kids = append(kids, c)
			}
			inc.Notes = append(inc.Notes, itemplate.Story{Part: path, Blocks: &kids, FinalParagraph: true, Includes: false})
		}
	}
	return inc, nil
}

// templateStories hands docx/template the document's stories: the body,
// then every header and footer part, then every footnote and endnote (one
// story each; the notes parts are marked for saving).
func templateStories(d any) []itemplate.Story {
	doc, ok := d.(*Document)
	if !ok || doc == nil || doc.pkg == nil {
		return nil
	}
	// Execution hands out writable trees and may add bookmarks and drawings,
	// so the cached id scan can no longer be trusted.
	doc.pkg.IDCache = nil
	// It also replaces story contents, so hints recorded before it are stale.
	doc.pkg.StructGen++
	var out []itemplate.Story
	if doc.pkg.DocPart != nil {
		if body := doc.pkg.DocPart.Body(); body != nil {
			out = append(out, itemplate.Story{Part: doc.pkg.DocPath(), Blocks: &body.Children, Includes: true})
		}
	}
	for _, h := range doc.pkg.UniqueHeaders() {
		out = append(out, itemplate.Story{Part: h.Path(), Blocks: &h.Part.CT().Children, FinalParagraph: true})
	}
	for _, f := range doc.pkg.UniqueFooters() {
		out = append(out, itemplate.Story{Part: f.Path(), Blocks: &f.Part.CT().Children, FinalParagraph: true})
	}
	for _, kind := range []parts.NoteKind{parts.Footnotes, parts.Endnotes} {
		if doc.pkg.NoteList(kind) == nil {
			continue
		}
		notes := doc.pkg.EditNotes(kind)
		path := doc.pkg.NotePath(kind)
		for _, n := range *notes {
			out = append(out, itemplate.Story{Part: path, Blocks: &n.Children, FinalParagraph: true})
		}
	}
	return out
}
