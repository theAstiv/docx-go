package wml

import (
	"encoding/xml"
	"strconv"
	"strings"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
)

// MergeRootNamespaces returns dst, the attributes of a part's root element
// (CT_Document.Attrs), with the namespace declarations and mc:Ignorable
// prefixes of src (another root's attributes) merged in, and the prefix
// renames content copied from src's part needs (CloneFixup.Prefixes); nil
// when there are none. dst itself is not changed.
//
// Content copied from another document refers to its root's prefixes by name
// in markup-compatibility attribute values (mc:Choice/@Requires,
// mc:Ignorable), and nsfix writes only the declarations the root holds, so
// without the merge those references would no longer resolve. Each source
// declaration p → uri is handled so that every reference keeps meaning uri:
//
//   - dst binds p to uri already: nothing to do;
//   - dst binds uri to another prefix q: content is renamed p → q;
//   - p is free in dst: the declaration is added, under the canonical
//     prefix for uri when p is another one and the canonical prefix is free
//     (content is then renamed to it);
//   - dst binds p to another namespace: the declaration is added under a new
//     prefix (the canonical one for uri when free, else p_2, p_3, ...) and
//     content is renamed to it. Renaming, rather than refusing, lets two
//     documents that disagree on a non-standard prefix be merged; the
//     target's own content keeps its prefixes unchanged.
//
// Every prefix of src's mc:Ignorable that src declares is then added to
// dst's mc:Ignorable (renamed as above), creating the attribute if dst has
// none: content Word may ignore in the source may be ignored in the target
// too. A token src does not declare is dropped, as an undeclared prefix in
// mc:Ignorable makes the file unreadable.
func MergeRootNamespaces(dst, src []xml.Attr) ([]xml.Attr, map[string]string) {
	out := append([]xml.Attr(nil), dst...)
	dstURI := map[string]string{} // prefix → URI, as declared on dst
	dstPfx := map[string]string{} // URI → first prefix dst binds it to
	for _, a := range dst {
		if isPrefixDecl(a) {
			if _, dup := dstURI[a.Name.Local]; !dup {
				dstURI[a.Name.Local] = a.Value
			}
			if _, dup := dstPfx[a.Value]; !dup {
				dstPfx[a.Value] = a.Name.Local
			}
		}
	}
	srcURI := map[string]string{}
	var srcOrder []string
	for _, a := range src {
		if isPrefixDecl(a) {
			if _, dup := srcURI[a.Name.Local]; !dup { // a malformed duplicate keeps its first binding
				srcURI[a.Name.Local] = a.Value
				srcOrder = append(srcOrder, a.Name.Local)
			}
		}
	}

	// taken holds every prefix a new declaration must avoid: dst's, and the
	// source prefixes still to be added under their own name.
	taken := map[string]bool{"xml": true, "xmlns": true}
	for p := range dstURI {
		taken[p] = true
	}
	for p := range srcURI {
		taken[p] = true
	}
	var renames map[string]string
	rename := func(from, to string) {
		if renames == nil {
			renames = map[string]string{}
		}
		renames[from] = to
	}
	declare := func(pfx, uri string) {
		out = append(out, xml.Attr{Name: xml.Name{Space: "xmlns", Local: pfx}, Value: uri})
		dstURI[pfx] = uri
		if _, dup := dstPfx[uri]; !dup {
			dstPfx[uri] = pfx
		}
		taken[pfx] = true
	}
	for _, p := range srcOrder {
		uri := srcURI[p]
		switch got, bound := dstURI[p]; {
		case bound && got == uri:
		case dstPfx[uri] != "":
			rename(p, dstPfx[uri])
		case !bound:
			// A non-standard prefix for a namespace with a canonical one
			// ("ve" for markup compatibility) takes the canonical prefix
			// when it is free: nsfix writes that one, and drops the other
			// unless a name uses it.
			if c := ns.Prefix(uri); c != "" && c != p && !taken[c] {
				declare(c, uri)
				rename(p, c)
			} else {
				declare(p, uri)
			}
		default:
			to := ns.Prefix(uri)
			if to == "" || taken[to] {
				to = freshPrefix(p, taken)
			}
			declare(to, uri)
			rename(p, to)
		}
	}

	// mc:Ignorable.
	var add []string
	for _, a := range src {
		if a.Name.Space != ns.MC || a.Name.Local != "Ignorable" {
			continue
		}
		for _, f := range strings.Fields(a.Value) {
			if _, declared := srcURI[f]; !declared {
				continue
			}
			if to, ok := renames[f]; ok {
				f = to
			}
			add = append(add, f)
		}
	}
	if len(add) == 0 {
		return out, renames
	}
	for i, a := range out {
		if a.Name.Space == ns.MC && a.Name.Local == "Ignorable" {
			out[i].Value = addTokens(a.Value, add)
			return out, renames
		}
	}
	out = append(out, xml.Attr{Name: xml.Name{Space: ns.MC, Local: "Ignorable"}, Value: addTokens("", add)})
	return out, renames
}

// isPrefixDecl reports whether a is a prefixed namespace declaration
// (xmlns:p="uri") that may be merged: not a reserved prefix, not an
// undeclaration.
func isPrefixDecl(a xml.Attr) bool {
	return a.Name.Space == "xmlns" && a.Value != "" && a.Name.Local != "xml" && a.Name.Local != "xmlns"
}

// freshPrefix returns p_2, p_3, ...: the first not in taken.
func freshPrefix(p string, taken map[string]bool) string {
	for n := 2; ; n++ {
		if c := p + "_" + strconv.Itoa(n); !taken[c] {
			return c
		}
	}
}

// addTokens appends to the whitespace-separated list v the tokens of add it
// does not hold yet.
func addTokens(v string, add []string) string {
	have := map[string]bool{}
	fields := strings.Fields(v)
	for _, f := range fields {
		have[f] = true
	}
	changed := false
	for _, f := range add {
		if !have[f] {
			have[f] = true
			fields = append(fields, f)
			changed = true
		}
	}
	if !changed {
		return v
	}
	return strings.Join(fields, " ")
}
