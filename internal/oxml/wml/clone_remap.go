package wml

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
)

// The remapping half of CloneFixup: what a copy needs when it moves to
// another package (document append and merge). Relationship ids, style ids,
// numbering ids and namespace prefixes all name things the source package
// defines; the target package defines them under other names.

// RelMapFunc gives the relationship id a copy refers to in place of old, an
// id of the source part. ok false means the relationship cannot be carried
// over (it is missing in the source, or names nothing); the attribute is
// then dropped and counted in CloneFixup.DroppedRels. A non-nil error fails
// the clone.
type RelMapFunc func(old string) (newID string, ok bool, err error)

// remaps reports whether any cross-package remapping is asked for.
func (fx *CloneFixup) remaps() bool {
	return fx.RelMap != nil || fx.StyleMap != nil || fx.NumMap != nil || len(fx.Prefixes) > 0
}

// styleRefs are the elements whose w:val names a style: in content, and in
// abstract numbering definitions (w:styleLink, w:numStyleLink), which are
// cloned with the same fix-ups when lists are copied.
var styleRefs = map[xml.Name]bool{
	ns.Qn("w:pStyle"):       true,
	ns.Qn("w:rStyle"):       true,
	ns.Qn("w:tblStyle"):     true,
	ns.Qn("w:styleLink"):    true,
	ns.Qn("w:numStyleLink"): true,
}

// mcPrefixAttrs are the markup-compatibility attributes whose value lists
// namespace prefixes ("w14 wp14") or prefixed names ("w14:foo").
var mcPrefixAttrs = map[string]bool{
	"Ignorable":          true,
	"ProcessContent":     true,
	"MustUnderstand":     true,
	"PreserveElements":   true,
	"PreserveAttributes": true,
}

// remap rewrites one start tag (already through fixStart, so t.Attr is the
// copy's own slice) for RelMap, StyleMap, NumMap and Prefixes.
//
// Relationship ids are every attribute in the relationships namespace
// (r:id, r:embed, r:link, r:pict, r:dm, r:lo, r:qs, r:cs, ...: the schema
// types all of them ST_RelationshipId) and VML's o:relid, in typed and raw
// content alike: drawings, w:object, w:pict, charts, SmartArt, OLE objects,
// and the header and footer references of a paragraph's section break.
func (fx *CloneFixup) remap(t xml.StartElement) (xml.StartElement, error) {
	attrs := t.Attr[:0]
	for _, a := range t.Attr {
		wAttr := a.Name.Space == ns.W || a.Name.Space == ""
		switch {
		case fx.RelMap != nil && a.Value != "" &&
			(a.Name.Space == ns.R || (a.Name.Space == ns.O && a.Name.Local == "relid")):
			id, ok, err := fx.RelMap(a.Value)
			if err != nil {
				return t, fmt.Errorf("relationship %q of %s: %w", a.Value, t.Name.Local, err)
			}
			if !ok {
				fx.DroppedRels++
				continue
			}
			a.Value = id
		case fx.StyleMap != nil && wAttr && a.Name.Local == "val" && styleRefs[t.Name]:
			if id, ok := fx.StyleMap[a.Value]; ok {
				a.Value = id
			}
		case fx.NumMap != nil && wAttr && a.Name.Local == "val" && t.Name == ns.Qn("w:numId"):
			if n, err := strconv.ParseInt(strings.TrimSpace(a.Value), 10, 64); err == nil {
				if id, ok := fx.NumMap[n]; ok {
					a.Value = strconv.FormatInt(id, 10)
				}
			}
		case len(fx.Prefixes) > 0 && a.Name.Space == "" && a.Name.Local == "Requires" && t.Name.Space == ns.MC:
			a.Value = renamePrefixes(a.Value, fx.Prefixes)
		case len(fx.Prefixes) > 0 && a.Name.Space == ns.MC && mcPrefixAttrs[a.Name.Local]:
			a.Value = renamePrefixes(a.Value, fx.Prefixes)
		}
		attrs = append(attrs, a)
	}
	t.Attr = attrs
	return t, nil
}

// renamePrefixes renames the prefixes in a markup-compatibility attribute
// value: whitespace-separated prefixes ("w14 wp14") or prefixed names
// ("w14:foo"). Tokens whose prefix is not in renames are kept.
func renamePrefixes(v string, renames map[string]string) string {
	fields := strings.Fields(v)
	changed := false
	for i, f := range fields {
		pfx, local, qualified := strings.Cut(f, ":")
		to, ok := renames[pfx]
		if !ok {
			continue
		}
		changed = true
		if qualified {
			fields[i] = to + ":" + local
		} else {
			fields[i] = to
		}
	}
	if !changed {
		return v
	}
	return strings.Join(fields, " ")
}
