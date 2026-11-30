package parts

import (
	"encoding/xml"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// RootMerge is the namespace merge of a source document's root into a target
// document's root (wml.MergeRootNamespaces), worked out by
// Package.MergeRootNamespaces and written by Apply.
//
// The two steps are separate so a merge can stay atomic: the prefix renames
// are needed while content is cloned, and the target root changes only once
// everything else has succeeded. (Package.Snapshot does not cover the
// document tree.)
type RootMerge struct {
	// Prefixes holds the prefix renames for wml.CloneFixup.Prefixes; nil
	// when there are none.
	Prefixes map[string]string

	dp    *DocumentPart
	attrs []xml.Attr
}

// MergeRootNamespaces works out the merge of src's main-document root
// namespace declarations and mc:Ignorable onto p's. Nothing changes until
// Apply.
func (p *Package) MergeRootNamespaces(src *Package) *RootMerge {
	m := &RootMerge{Prefixes: nil, dp: p.DocPart, attrs: nil}
	if p.DocPart == nil || p.DocPart.doc == nil || src.DocPart == nil || src.DocPart.doc == nil {
		return m
	}
	m.attrs, m.Prefixes = wml.MergeRootNamespaces(p.DocPart.doc.Attrs, src.DocPart.doc.Attrs)
	return m
}

// Apply writes the merged declarations to the target root.
func (m *RootMerge) Apply() {
	if m.dp == nil || m.dp.doc == nil || m.attrs == nil {
		return
	}
	m.dp.doc.Attrs = m.attrs
}
