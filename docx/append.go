package docx

import (
	"errors"
	"fmt"
	"strings"

	"github.com/theAstiv/docx-go/internal/parts"
)

// StyleConflict chooses what happens when appended content uses a style
// the target document already has (AppendOptions.StyleConflict).
type StyleConflict int

const (
	// KeepTargetStyles (the default) gives the appended content the target's
	// style wherever the target has an equivalent one: the same type and id,
	// else the same display name ignoring case, else both the default style
	// of their type (so a German "Standard" stands for "Normal"). The
	// appended content then takes the target's look. Styles the target lacks
	// are copied.
	KeepTargetStyles StyleConflict = iota
	// RenameSourceStyles copies every style the appended content uses under
	// a new id and display name where the target uses them ("Heading1_2",
	// "heading 1_2"), so the content keeps its own look. Default styles
	// still map to the target's.
	RenameSourceStyles
)

// SectionHandling chooses what happens to the page layout of appended
// content (AppendOptions.Sections).
type SectionHandling int

const (
	// UseTargetSections (the default) drops the source's section breaks:
	// the appended content flows into the target section it lands in and
	// takes its page size, margins, columns, headers and footers.
	UseTargetSections SectionHandling = iota
	// KeepSourceSections keeps the source's sections: their page layout,
	// and their headers and footers, which are copied into the target. The
	// target's own sections keep theirs; when content is inserted in the
	// middle of a target section, that section is split around it and both
	// halves keep its layout, headers and footers.
	KeepSourceSections
)

// AppendOptions are the settings of Document.AppendDocument and
// Body.InsertDocument. The zero value keeps the target's styles and
// sections and adds no page break.
type AppendOptions struct {
	// StyleConflict chooses between the target's styles and the source's
	// for styles both documents have. Default KeepTargetStyles.
	StyleConflict StyleConflict
	// Sections chooses between the target's page layout and the source's.
	// Default UseTargetSections.
	Sections SectionHandling
	// PageBreakBefore starts the appended content on a new page, unless it
	// starts one anyway (at the start of the document, or after a section
	// break that starts a new page).
	PageBreakBefore bool
}

// ErrNotInBody is returned (wrapped) by Body.InsertDocument when the
// paragraph to insert after is in this document but not at the top level of
// its body (it is in a table cell, a header, a footer or a note).
var ErrNotInBody = errors.New("docx: paragraph is not at the top level of the body")

// AppendDocument copies the body of other to the end of this document's
// body. It is Body.InsertDocument after the last block; see there for what
// is copied and what the returned issues report.
func (d *Document) AppendDocument(other *Document, opts AppendOptions) ([]ValidationIssue, error) {
	if d.pkg.DocPart == nil || d.pkg.DocPart.Body() == nil {
		return nil, errors.New("docx: append document: the document has no body")
	}
	return d.Body().insertDocument(len(d.pkg.DocPart.Body().Children), other, opts)
}

// InsertDocument copies the body of other into this body, after the
// paragraph after (a paragraph at the top level of this body), or at the
// start of the body when after is nil. other may be this same document: the
// content is read before anything changes.
//
// Everything the copied content uses comes with it: styles (see
// AppendOptions.StyleConflict), lists (with new list ids, so a copied list
// starts its own numbering instead of continuing one of this document's;
// a list defined through a numbering style the target also has, under
// KeepTargetStyles, uses the target's definition and continues the target's
// list), images, charts, embedded objects, hyperlinks, footnotes and
// endnotes, and, with KeepSourceSections, the source's sections with their
// headers and footers. The copy's drawings, bookmarks and tracked changes
// get ids of their own. A bookmark whose name this document already uses
// (ignoring case, in any story) is renamed "name_2", "name_3", ..., and the
// internal links and REF, PAGEREF, NOTEREF and HYPERLINK fields of the
// copied content that point at it are updated; a field whose instruction
// is split over several runs keeps the old name where the split falls
// between the field name and the bookmark name.
//
// Document defaults (the default font, size and spacing) and the
// formatting of content without a style come from this document. Comments
// are not copied.
//
// The returned issues are warnings (Severity "warning") about what could
// not be carried over as it was: dropped comments, note references and
// relationships, styles the source content names but does not define,
// renamed bookmarks (one warning each; the hidden ones Word makes, such as
// _Toc… and _Ref…, are counted in a single warning), and even-page headers
// this document's settings do not show. An error means nothing changed: InsertDocument is atomic. Errors
// are a nil other, an after paragraph that is not in this document
// (ErrNotInDocument) or not at the top level of its body (ErrNotInBody),
// an unknown option value, and a source whose content cannot be copied
// (for example a relationship part that does not parse).
//
// Proxies for content of this document stay valid. Proxies for the
// copied content are obtained by iterating the body again.
func (b *Body) InsertDocument(after *Paragraph, other *Document, opts AppendOptions) ([]ValidationIssue, error) {
	at := 0
	if after != nil {
		if after.st == nil || after.st.pkg != b.st.pkg {
			return nil, fmt.Errorf("docx: insert document: %w", ErrNotInDocument)
		}
		list, i, ok := b.st.locateBlock(after.p, after.hint())
		if !ok {
			return nil, fmt.Errorf("docx: insert document: %w", ErrNotInDocument)
		}
		if !b.st.isBody(list) {
			return nil, fmt.Errorf("docx: insert document: %w", ErrNotInBody)
		}
		at = i + 1
	}
	return b.insertDocument(at, other, opts)
}

// insertDocument merges other's body into this one before block index at.
func (b *Body) insertDocument(at int, other *Document, opts AppendOptions) ([]ValidationIssue, error) {
	if other == nil || other.pkg == nil {
		return nil, errors.New("docx: insert document: no document to insert")
	}
	var conflict parts.StyleConflict
	switch opts.StyleConflict {
	case KeepTargetStyles:
		conflict = parts.KeepTarget
	case RenameSourceStyles:
		conflict = parts.RenameSource
	default:
		return nil, fmt.Errorf("docx: insert document: unknown StyleConflict %d", opts.StyleConflict)
	}
	var mode parts.SectionMode
	switch opts.Sections {
	case UseTargetSections:
		mode = parts.UseTarget
	case KeepSourceSections:
		mode = parts.KeepSource
	default:
		return nil, fmt.Errorf("docx: insert document: unknown Sections %d", opts.Sections)
	}
	res, err := b.st.pkg.Merge(other.pkg, at, parts.MergeOptions{
		Styles:   conflict,
		Sections: parts.SectionOptions{Mode: mode, PageBreakBefore: opts.PageBreakBefore},
	})
	// Ids were added (or, after a failure, the restore may have dropped
	// some), and blocks moved in the body.
	b.st.invalidateIDs()
	if err != nil {
		return nil, fmt.Errorf("docx: insert document: %w", err)
	}
	b.st.detach()
	return mergeIssues(res), nil
}

// mergeIssues turns a merge result into warnings.
func mergeIssues(res *parts.MergeResult) []ValidationIssue {
	var out []ValidationIssue
	warn := func(format string, args ...any) {
		out = append(out, ValidationIssue{Severity: "warning", Message: fmt.Sprintf(format, args...)})
	}
	if res.DroppedComments > 0 {
		warn("%d comment(s) on the inserted content were not copied; their anchors were removed", res.DroppedComments)
	}
	if res.DroppedNoteRefs > 0 {
		warn("%d footnote or endnote reference(s) were removed: their note could not be copied", res.DroppedNoteRefs)
	}
	if res.DroppedRels > 0 {
		warn("%d reference(s) to relationships the source document lacks were removed (broken images or links in the source)", res.DroppedRels)
	}
	if len(res.MissingStyles) > 0 {
		warn("the inserted content uses styles the source document does not define: %s", strings.Join(res.MissingStyles, ", "))
	}
	hidden := 0
	for _, r := range res.RenamedBookmarks {
		if strings.HasPrefix(r.Old, "_") {
			hidden++
			continue
		}
		warn("bookmark %q was renamed %q: the document already has a bookmark of that name", r.Old, r.New)
	}
	if hidden > 0 {
		// Word's own bookmarks (_Toc…, _Ref…): one line, not hundreds.
		warn("%d hidden bookmark(s) Word made (_Toc…, _Ref…) were renamed: the document already has bookmarks of those names", hidden)
	}
	if res.EvenOddIgnored {
		warn("the source document shows different headers and footers on even pages and this document does not; even pages of the inserted sections show their default header and footer")
	}
	return out
}
