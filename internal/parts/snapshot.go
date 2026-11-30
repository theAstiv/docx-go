package parts

import (
	"crypto/sha256"
	"fmt"
	"maps"

	"github.com/theAstiv/docx-go/internal/opc"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// Snapshot is a copy of what adding images, links, styles and list
// definitions changes in a package: the OPC parts, relationships and content
// types, the media index, the styles, and the numbering part's lists of
// definitions. Taken by Package.Snapshot, put back by Package.Restore.
//
// It does not cover the document, header, footer and note trees, the
// settings part, edits inside an existing list definition, or the core
// properties: templating works on copies of the trees and swaps them in only
// on success, and never edits the others in place; a numbering copy
// (NumberingPlan.Apply) only adds definitions.
type Snapshot struct {
	opc       *opc.Snapshot
	styles    *stylesSnapshot // nil when the package has no styles part
	numbering numberingSnapshot
	imgByHash map[[sha256.Size]byte]string
	// notes records which notes parts were parsed or created and whether
	// they were marked for saving. Their trees are not copied: templating
	// fills copies of them and swaps them in only on success.
	notes [2]*notesState
}

// numberingSnapshot records the numbering part (nil when the package had
// none), its path, and a shallow record of its definitions.
type numberingSnapshot struct {
	part  *NumberingPart
	path  string
	lists wml.NumberingLists
}

// stylesSnapshot records the styles tree so it can be put back in place:
// the same *CT_Styles, *CT_Style and *CT_DocDefaults objects, with their
// contents as they were. Style proxies hold those pointers (and bind their
// formatting to slots inside them), so they keep working after a restore.
type stylesSnapshot struct {
	root        *wml.CT_Styles      // a deep copy of the whole tree
	styles      []*wml.CT_Style     // the original style objects, in order
	styleVals   []*wml.CT_Style     // a deep copy of each
	docDefaults *wml.CT_DocDefaults // the original object; nil when absent
}

// Snapshot records the package's current state.
func (p *Package) Snapshot() (*Snapshot, error) {
	s := &Snapshot{
		opc:       p.pkg.Snapshot(),
		styles:    nil,
		numbering: numberingSnapshot{part: p.NumPart, path: p.numPath, lists: wml.NumberingLists{}},
		imgByHash: maps.Clone(p.imgByHash),
		notes:     [2]*notesState{},
	}
	if p.NumPart != nil {
		s.numbering.lists = p.NumPart.CT().Lists()
	}
	for i, st := range p.notes {
		if st != nil {
			c := *st
			s.notes[i] = &c
		}
	}
	if p.StyPart != nil && p.StyPart.styles != nil {
		st, err := snapshotStyles(p.StyPart.styles)
		if err != nil {
			return nil, err
		}
		s.styles = st
	}
	return s, nil
}

func snapshotStyles(cur *wml.CT_Styles) (*stylesSnapshot, error) {
	root, err := wml.Clone(cur)
	if err != nil {
		return nil, fmt.Errorf("parts: snapshot styles: %w", err)
	}
	s := &stylesSnapshot{
		root:        root,
		styles:      append([]*wml.CT_Style(nil), cur.Styles...),
		styleVals:   make([]*wml.CT_Style, len(cur.Styles)),
		docDefaults: cur.DocDefaults,
	}
	for i, st := range cur.Styles {
		if s.styleVals[i], err = wml.Clone(st); err != nil {
			return nil, fmt.Errorf("parts: snapshot style: %w", err)
		}
	}
	return s, nil
}

// Restore puts the package back to the state s recorded. The styles tree,
// every style object and the docDefaults object that existed then keep
// their identity (their contents are put back), and styles added since are
// dropped, so style proxies callers hold stay part of the document.
func (p *Package) Restore(s *Snapshot) {
	p.pkg.Restore(s.opc)
	if s.styles != nil && p.StyPart != nil && p.StyPart.styles != nil {
		s.styles.restore(p.StyPart.styles)
	}
	// A numbering part created since is dropped (its relationship and
	// content type went with the OPC restore above); an existing one gets
	// its lists of definitions back.
	p.NumPart, p.numPath = s.numbering.part, s.numbering.path
	if p.NumPart != nil {
		p.NumPart.CT().SetLists(s.numbering.lists)
	}
	p.imgByHash = maps.Clone(s.imgByHash)
	// A notes part created since is dropped with its relationship and
	// content type (restored above); one loaded since stays loaded, as its
	// bytes did not change.
	for i, st := range s.notes {
		switch {
		case st != nil && p.notes[i] != nil:
			*p.notes[i] = *st
		case st == nil && p.notes[i] != nil && p.pkg.Part(p.notes[i].path) == nil:
			p.notes[i] = nil // created since: it has no bytes yet
		}
	}
	// The cached id scan may hold ids added since; drop it so the next
	// allocation rescans.
	p.IDCache = nil
}

func (s *stylesSnapshot) restore(cur *wml.CT_Styles) {
	for i, st := range s.styles {
		*st = *s.styleVals[i]
	}
	root := *s.root
	root.Styles = append([]*wml.CT_Style(nil), s.styles...)
	if s.docDefaults != nil && root.DocDefaults != nil {
		*s.docDefaults = *root.DocDefaults
		root.DocDefaults = s.docDefaults
	}
	*cur = root
}
