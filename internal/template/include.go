package template

import (
	"errors"
	"slices"
	"strings"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// Includes: a paragraph that holds nothing but {{> name}} is replaced by the
// body of the document Options names. The included content is copied into
// the package where the engine meets the tag (Hooks.Include), so it is
// filled in the scope of the tag: an include inside {{#each}} is copied once
// per item, each copy with ids of its own, and an include in a branch the
// data drops is never copied. The structure check reads a plain copy of the
// included document (Hooks.IncludeSource) and checks it in every branch, as
// it does the template's own content.

// maxIncludeDepth bounds how deeply includes nest: a document that includes
// a document that includes ... Real templates nest one or two levels.
const maxIncludeDepth = 8

const (
	includeAloneDetail = "an include tag must be alone in its paragraph"
	includeBodyDetail  = "include tags are only supported in the document body (not in headers, footers or notes)"
	includeParaDetail  = "an include tag's paragraph is replaced by the included content, so it cannot also hold " +
		"part of a field, a drawing or object, or a section break; move them to another paragraph"
)

// Included is a document's body content, copied for an include tag.
type Included struct {
	// Blocks is the body content, to put in place of the tag's paragraph.
	Blocks []wml.BlockElement
	// Notes are the footnotes and endnotes Blocks refer to. Hooks.Include
	// has added them to the package already: they are filled where they
	// are, in the tag's scope. Hooks.IncludeSource returns copies, which
	// are only checked.
	Notes []Story
	// Warnings describe what the copy could not carry over as it was
	// (comments dropped, bookmarks renamed); each becomes a warning at the
	// tag.
	Warnings []string
}

// IncludeIDs are the ids a copy made by Hooks.Include must use, so they do
// not collide with the ids of the template's content, of loop copies or of
// earlier includes, none of which the package shows until Execute succeeds.
type IncludeIDs struct {
	// NextDocPr hands out wp:docPr ids.
	NextDocPr func() int64
	// Revisions hands out annotation ids (bookmarks, tracked changes).
	Revisions func() *wml.RevisionIDs
	// Bookmarks are the bookmarks whose names the copy must not reuse.
	Bookmarks []wml.BookmarkRef
}

// includeMarker returns the include tag that p consists of, if p's whole
// text is one {{> name}}.
func includeMarker(p *wml.CT_P) (tag, bool) {
	t, ok := soleTag(p)
	if !ok || t.kind != tagInclude {
		return tag{}, false
	}
	return t, true
}

// unsupportedInRaw explains why t cannot be filled in raw content.
func unsupportedInRaw(t tag) string {
	if t.kind == tagInclude {
		return "include tags are not supported " + rawLocation
	}
	return "block and image tags are not supported " + rawLocation
}

// include appends to out the content that replaces p, the paragraph holding
// only the include tag t: the named document's body, filled in scope sc.
// On a problem it reports an issue and appends p (where the include cannot
// go) or nothing.
func (en *engine) include(p *wml.CT_P, t tag, sc *scope, loc Location, out []wml.BlockElement) []wml.BlockElement {
	if !en.includeOK || en.inRaw {
		en.fail(loc, t, ErrUnsupportedLocation, includeBodyDetail)
		return append(out, p)
	}
	if en.check && !includeParagraphOK(p) {
		en.fail(loc, t, ErrMisplacedBlock, includeParaDetail)
	}
	if slices.Contains(en.includeChain, t.path) {
		en.fail(loc, t, ErrInclude, "the document includes itself: "+
			strings.Join(append(slices.Clone(en.includeChain), t.path), " > "))
		return out
	}
	if len(en.includeChain) >= maxIncludeDepth {
		en.fail(loc, t, ErrInclude, "includes nest more than 8 deep: "+
			strings.Join(append(slices.Clone(en.includeChain), t.path), " > "))
		return out
	}
	inc, ok := en.included(t, sc, loc)
	if !ok {
		return out
	}
	for _, w := range inc.Warnings {
		en.warn(loc, t, w)
	}

	en.includeChain = append(en.includeChain, t.path)
	defer func() { en.includeChain = en.includeChain[:len(en.includeChain)-1] }()
	iloc := Location{Part: loc.Part, Path: loc.Path + "/include(" + t.path + ")"}
	blocks := en.fillIncluded(inc.Blocks, sc, iloc, false)
	// A note's content is not body content: includes are not supported
	// there, as in the template's own notes.
	en.includeOK = false
	for _, n := range inc.Notes {
		*n.Blocks = en.fillIncluded(*n.Blocks, sc, Location{Part: n.Part, Path: iloc.Path}, true)
	}
	en.includeOK = true
	if !en.check {
		// Later includes must not reuse these bookmark names.
		scan := new(wml.IDScan)
		wml.ScanBlocks(blocks, scan)
		for _, n := range inc.Notes {
			wml.ScanBlocks(*n.Blocks, scan)
		}
		en.bookmarks = append(en.bookmarks, scan.Bookmarks...)
	}
	return append(out, blocks...)
}

// included gets the content for the include tag t from the hooks: a plain
// copy in the structure check (once per name and loop scope), else a copy
// into the package with the engine's ids. ok is false, after reporting,
// when there is nothing to place.
func (en *engine) included(t tag, sc *scope, loc Location) (*Included, bool) {
	var inc *Included
	var err error
	if en.check {
		key := t.path
		if sc.inLoop {
			key += "\x00loop" // "." paths are valid only inside a loop
		}
		if en.checkedIncludes[key] {
			return nil, false
		}
		if en.checkedIncludes == nil {
			en.checkedIncludes = map[string]bool{}
		}
		en.checkedIncludes[key] = true
		if en.opts.Hooks.IncludeSource == nil {
			en.fail(loc, t, ErrInclude, "no document named "+quote(t.path)+" in Options.Includes")
			return nil, false
		}
		inc, err = en.opts.Hooks.IncludeSource(t.path)
	} else {
		if en.opts.Hooks.Include == nil {
			en.fail(loc, t, ErrInclude, "no document named "+quote(t.path)+" in Options.Includes")
			return nil, false
		}
		inc, err = en.opts.Hooks.Include(t.path, IncludeIDs{
			NextDocPr: en.nextDocPr,
			Revisions: en.revisions,
			Bookmarks: en.bookmarks,
		})
	}
	if err != nil {
		if errors.Is(err, ErrInclude) {
			en.fail(loc, t, ErrInclude, strings.TrimPrefix(err.Error(), ErrInclude.Error()+": "))
			return nil, false
		}
		if en.err == nil {
			en.err = err
		}
		return nil, false
	}
	if inc == nil {
		return nil, false
	}
	if !en.check && !en.spendCopies(len(inc.Blocks), loc, t) {
		return nil, false
	}
	return inc, true
}

// fillIncluded fills included content as the template's own stories are
// filled: normalized, expanded in scope sc, anchors left without a partner
// removed; final makes sure it ends with a paragraph (a note).
func (en *engine) fillIncluded(blocks []wml.BlockElement, sc *scope, loc Location, final bool) []wml.BlockElement {
	skip, issues := normalizeStory(blocks, loc)
	for t := range skip {
		en.skip[t] = true
	}
	en.issues = append(en.issues, issues...)
	before := anchorsOf(blocks)
	out := en.expandBlocks(blocks, sc, loc)
	en.cleanStoryAnchors(&out, before, loc)
	if final && !endsWithParagraph(out) {
		out = append(out, emptyParagraph())
	}
	return out
}

// includeParagraphOK reports whether p, an include tag's paragraph, can be
// replaced without breaking something: it holds whole fields, no drawing or
// object, and no section break.
func includeParagraphOK(p *wml.CT_P) bool {
	if p.PPr != nil && p.PPr.SectPr != nil {
		return false
	}
	return wml.FieldsBalanced(wml.MarksIn(p)) && !holdsGraphic(p.Children)
}
