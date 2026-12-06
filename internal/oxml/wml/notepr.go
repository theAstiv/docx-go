package wml

import (
	"encoding/xml"
	"strconv"
	"strings"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/raw"
)

// w:footnotePr / w:endnotePr in the settings (CT_FtnDocProps,
// CT_EdnDocProps): kept raw in CT_Settings, read and written here. The
// notes they name are in ftnedn.go; the part roots in footnotes.go and
// endnotes.go; references in ftnednref.go.

// EnsureNotePr makes sure the settings hold w:footnotePr (w:endnotePr when
// endnote is set). A new one lists the separator notes by id (sepIDs), as
// Word writes it, and goes in its xs:sequence position: after
// w:hdrShapeDefaults (and w:footnotePr), before w:compat and the rest. An
// existing one is left as it is.
func (s *CT_Settings) EnsureNotePr(endnote bool, sepIDs ...int64) {
	name, child := ns.Qn("w:footnotePr"), ns.Qn("w:footnote")
	before := map[xml.Name]bool{ns.Qn("w:hdrShapeDefaults"): true}
	if endnote {
		name, child = ns.Qn("w:endnotePr"), ns.Qn("w:endnote")
		before[ns.Qn("w:footnotePr")] = true
	}
	if rawFindChild(s.raw, name) != nil {
		return
	}
	re := new(raw.RawElement)
	re.QName = name
	for _, id := range sepIDs {
		k := new(raw.RawElement)
		k.QName = child
		k.Attrs = []xml.Attr{{Name: ns.Qn("w:id"), Value: strconv.FormatInt(id, 10)}}
		re.Children = append(re.Children, k)
	}
	for i, c := range s.raw {
		if settingsAfterUpdateFields[c.QName] && !before[c.QName] {
			s.raw = append(s.raw, nil)
			copy(s.raw[i+1:], s.raw[i:])
			s.raw[i] = re
			return
		}
	}
	s.raw = append(s.raw, re)
}

// NotePrIDs returns the ids w:footnotePr (w:endnotePr) in the settings
// lists, the special notes; nil when it lists none.
func (s *CT_Settings) NotePrIDs(endnote bool) []int64 {
	name, child := ns.Qn("w:footnotePr"), ns.Qn("w:footnote")
	if endnote {
		name, child = ns.Qn("w:endnotePr"), ns.Qn("w:endnote")
	}
	pr := rawFindChild(s.raw, name)
	if pr == nil {
		return nil
	}
	var out []int64
	for _, k := range rawKids(pr) {
		if k.QName == child {
			if v := parseInt64Ptr(strings.TrimSpace(attrNS(k.Attrs, ns.W, "id"))); v != nil {
				out = append(out, *v)
			}
		}
	}
	return out
}
