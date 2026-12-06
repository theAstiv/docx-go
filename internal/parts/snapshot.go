package parts

import (
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"maps"
	"slices"

	"github.com/theAstiv/docx-go/internal/opc"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// Snapshot is a copy of what adding images, links, styles, list definitions,
// header and footer parts and notes changes in a package: the OPC parts,
// relationships and content types, the media index, the styles, the
// numbering part's lists of definitions, the lists of header and footer
// parts, the settings, the notes parts' lists of notes and root attributes,
// and the main document root's attributes (namespace declarations, which a
// body copy merges into). Taken by Package.Snapshot, put back by
// Package.Restore.
//
// It does not cover the rest of the document tree, the content of existing header,
// footer and note trees, edits inside an existing list definition, or the
// core properties: templating works on copies of the trees and swaps them in
// only on success, a numbering copy (NumberingPlan.Apply) only adds
// definitions, and a section copy (SectionPlan) only adds header, footer and
// note trees, and edits the document tree last.
type Snapshot struct {
	opc       *opc.Snapshot
	styles    *stylesSnapshot // nil when the package has no styles part
	numbering numberingSnapshot
	imgByHash map[[sha256.Size]byte]string
	// notes records which notes parts were parsed or created and whether
	// they were marked for saving. Their trees are not copied: templating
	// fills copies of them and swaps them in only on success. noteLists and
	// noteAttrs record each parsed part's list of notes and root attributes,
	// which a note copy (SectionPlan) appends to and merges into.
	notes     [2]*notesState
	noteLists [2][]*wml.CT_FtnEdn
	noteAttrs [2][]xml.Attr
	// headers and footers are the package's lists of parts; their trees are
	// not copied.
	headers []*HeaderEntry
	footers []*FooterEntry
	// settings is the settings part (nil when there was none), its path,
	// and a copy of its content, put back into the same object.
	settings     *SettingsPart
	setPath      string
	settingsVals *wml.CT_Settings
	// docRoot is the main document root (nil when there is none) and
	// docAttrs a copy of its attributes.
	docRoot  *wml.CT_Document
	docAttrs []xml.Attr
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
		opc:          p.pkg.Snapshot(),
		styles:       nil,
		numbering:    numberingSnapshot{part: p.NumPart, path: p.numPath, lists: wml.NumberingLists{}},
		imgByHash:    maps.Clone(p.imgByHash),
		notes:        [2]*notesState{},
		noteLists:    [2][]*wml.CT_FtnEdn{},
		noteAttrs:    [2][]xml.Attr{},
		headers:      slices.Clone(p.Headers),
		footers:      slices.Clone(p.Footers),
		settings:     p.SetPart,
		setPath:      p.setPath,
		settingsVals: nil,
		docRoot:      nil,
		docAttrs:     nil,
	}
	if p.DocPart != nil && p.DocPart.doc != nil {
		s.docRoot, s.docAttrs = p.DocPart.doc, slices.Clone(p.DocPart.doc.Attrs)
	}
	if p.NumPart != nil {
		s.numbering.lists = p.NumPart.CT().Lists()
	}
	for i, st := range p.notes {
		if st != nil {
			c := *st
			s.notes[i] = &c
			if st.notes != nil {
				s.noteLists[i] = slices.Clone(*st.notes)
			}
			if a := st.rootAttrs(); a != nil {
				s.noteAttrs[i] = slices.Clone(*a)
			}
		}
	}
	if p.SetPart != nil && p.SetPart.ct != nil {
		v, err := wml.Clone(p.SetPart.ct)
		if err != nil {
			return nil, fmt.Errorf("parts: snapshot settings: %w", err)
		}
		s.settingsVals = v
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
	// A notes part parsed then gets its list of notes and root attributes
	// back; one created or parsed since is dropped (it is parsed again from
	// its bytes on next use).
	for i, st := range s.notes {
		switch {
		case st != nil && p.notes[i] != nil:
			*p.notes[i] = *st
			if st.notes != nil {
				*st.notes = slices.Clone(s.noteLists[i])
			}
			if a := st.rootAttrs(); a != nil {
				*a = slices.Clone(s.noteAttrs[i])
			}
		case st == nil && p.notes[i] != nil:
			// Created since (it has no bytes yet, and its relationship and
			// content type went with the OPC restore), or parsed since and
			// perhaps edited: either way the part's bytes are what it was.
			p.notes[i] = nil
		}
	}
	// Header and footer parts added since go (their relationships and
	// content types went with the OPC restore); the trees of the ones that
	// were there are left alone.
	p.Headers, p.Footers = slices.Clone(s.headers), slices.Clone(s.footers)
	// A settings part created since goes; an existing one gets its content
	// back, in the same object.
	p.SetPart, p.setPath = s.settings, s.setPath
	if p.SetPart != nil && s.settingsVals != nil {
		*p.SetPart.ct = *s.settingsVals
		// The copy stays the snapshot's: a second Restore must find it as
		// it was.
		if v, err := wml.Clone(s.settingsVals); err == nil {
			s.settingsVals = v
		}
	}
	if s.docRoot != nil {
		s.docRoot.Attrs = slices.Clone(s.docAttrs)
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
