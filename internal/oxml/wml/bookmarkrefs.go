package wml

import (
	"encoding/xml"
	"strings"
	"unicode"

	"github.com/theAstiv/docx-go/internal/oxml/ns"
	"github.com/theAstiv/docx-go/internal/oxml/raw"
)

// FoldBookmarkName returns the form of a bookmark name used to compare it
// with others. Word compares bookmark names case-insensitively, so "_Toc1"
// and "_TOC1" name the same bookmark.
func FoldBookmarkName(name string) string { return strings.ToLower(name) }

// ReferencedBookmarks returns the names of the bookmarks blocks point at,
// folded with FoldBookmarkName: internal hyperlinks (w:anchor), REF, PAGEREF
// and NOTEREF fields, HYPERLINK fields with a \l location and no address,
// and fields whose first word is a bookmark name (Word reads { _Ref1 \h } as
// a REF field), in typed and raw content alike. A field's instruction is
// collected from every run between its begin and its separate (or end), so
// instructions split across runs or paragraphs and nested fields are read
// as Word reads them.
func ReferencedBookmarks(blocks []BlockElement) map[string]bool {
	r := refScanner{names: map[string]bool{}, fields: nil}
	r.blocks(blocks)
	for len(r.fields) > 0 { // unterminated fields
		r.end()
	}
	return r.names
}

type refScanner struct {
	names  map[string]bool
	fields []string // instructions of the open complex fields, innermost last
}

func (r *refScanner) blocks(blocks []BlockElement) {
	for _, b := range blocks {
		switch el := b.(type) {
		case *CT_P:
			r.inlines(el.Children)
		case *CT_Tbl:
			for _, row := range el.Children {
				switch x := row.(type) {
				case *CT_Tr:
					for _, c := range x.Children {
						switch cell := c.(type) {
						case *CT_Tc:
							r.blocks(cell.Children)
						case *RawTableCell:
							r.raw(cell.E)
						}
					}
				case *RawTableRow:
					r.raw(x.E)
				}
			}
		case *RawBlock:
			r.raw(el.E)
		}
	}
}

func (r *refScanner) inlines(children []InlineElement) {
	for _, c := range children {
		switch el := c.(type) {
		case *CT_Hyperlink:
			if el.Anchor != "" {
				r.add(el.Anchor)
			}
			r.inlines(el.Children)
		case *CT_R:
			for _, rc := range el.Children {
				switch x := rc.(type) {
				case *CT_FldChar:
					r.fldChar(x.FldCharType)
				case *CT_InstrText:
					r.instr(x.Content)
				case *RawRunContent:
					r.raw(x.E)
				}
			}
		case *RawInline:
			r.raw(el.E)
		}
	}
}

func (r *refScanner) raw(re *raw.RawElement) {
	if re == nil {
		return
	}
	switch re.QName {
	case ns.Qn("w:hyperlink"):
		if a := attrNS(re.Attrs, ns.W, "anchor"); a != "" {
			r.add(a)
		}
	case ns.Qn("w:fldSimple"):
		r.field(attrNS(re.Attrs, ns.W, "instr"))
	case ns.Qn("w:fldChar"):
		r.fldChar(attrNS(re.Attrs, ns.W, "fldCharType"))
	case ns.Qn("w:instrText"):
		for _, c := range re.Children {
			if cd, ok := c.(xml.CharData); ok {
				r.instr(string(cd))
			}
		}
	}
	for _, k := range rawKids(re) {
		r.raw(k)
	}
}

func (r *refScanner) add(name string) { r.names[FoldBookmarkName(name)] = true }

func (r *refScanner) fldChar(kind string) {
	switch kind {
	case FldCharBegin:
		r.fields = append(r.fields, "")
	case FldCharEnd:
		if len(r.fields) > 0 {
			r.end()
		}
	}
}

func (r *refScanner) instr(s string) {
	if n := len(r.fields); n > 0 {
		r.fields[n-1] += s
	}
}

// end closes the innermost open field and reads its instruction.
func (r *refScanner) end() {
	n := len(r.fields) - 1
	instr := r.fields[n]
	r.fields = r.fields[:n]
	r.field(instr)
}

// argSwitches are the switches that take an argument, per field. \*, \# and
// \@ take one in every field.
var argSwitches = map[string]string{
	"REF":       "d",
	"PAGEREF":   "",
	"NOTEREF":   "",
	"HYPERLINK": "lot",
}

// field records the bookmark a field instruction points at, if any.
func (r *refScanner) field(instr string) {
	toks := fieldTokens(instr)
	if len(toks) == 0 || toks[0].quoted || toks[0].isSwitch {
		return
	}
	name := strings.ToUpper(toks[0].text)
	args, known := argSwitches[name]
	rest := toks[1:]
	if !known {
		if fieldNames[name] || !isBookmarkWord(toks[0].text) {
			return
		}
		// A bare bookmark name: Word reads the field as a REF.
		r.add(toks[0].text)
		return
	}
	var positional []string
	location := ""
	for i := 0; i < len(rest); i++ {
		t := rest[i]
		if !t.isSwitch {
			positional = append(positional, t.text)
			continue
		}
		takesArg := strings.ContainsAny(t.text, "*#@") ||
			(len(t.text) == 1 && strings.Contains(args, strings.ToLower(t.text)))
		if !takesArg || i+1 >= len(rest) || rest[i+1].isSwitch {
			continue
		}
		i++
		if name == "HYPERLINK" && strings.EqualFold(t.text, "l") {
			location = rest[i].text
		}
	}
	switch {
	case name == "HYPERLINK":
		// With an address, \l names a place in that other document.
		if location != "" && (len(positional) == 0 || positional[0] == "") {
			r.add(location)
		}
	case len(positional) > 0 && positional[0] != "":
		r.add(positional[0])
	}
}

// isBookmarkWord reports whether s can be a bookmark name: a letter or
// underscore followed by letters, digits and underscores.
func isBookmarkWord(s string) bool {
	for i, c := range s {
		switch {
		case unicode.IsLetter(c) || c == '_':
		case i > 0 && unicode.IsDigit(c):
		default:
			return false
		}
	}
	return s != ""
}

type fieldToken struct {
	text     string
	quoted   bool
	isSwitch bool // text is the switch character(s) after the backslash
}

// fieldTokens splits a field instruction into words, quoted arguments and
// switches. Inside quotes, \" and \\ stand for a quote and a backslash; Word's
// curly quotes delimit arguments too. Outside quotes a backslash starts a
// switch: \* \# \@ or a letter.
func fieldTokens(instr string) []fieldToken {
	var toks []fieldToken
	rs := []rune(instr)
	for i := 0; i < len(rs); {
		c := rs[i]
		switch {
		case unicode.IsSpace(c):
			i++
		case c == '"' || c == '“' || c == '”':
			var b strings.Builder
			i++
			for i < len(rs) && rs[i] != '"' && rs[i] != '“' && rs[i] != '”' {
				if rs[i] == '\\' && i+1 < len(rs) && (rs[i+1] == '"' || rs[i+1] == '\\') {
					i++
				}
				b.WriteRune(rs[i])
				i++
			}
			i++ // closing quote
			toks = append(toks, fieldToken{text: b.String(), quoted: true, isSwitch: false})
		case c == '\\':
			i++
			if i < len(rs) && !unicode.IsSpace(rs[i]) {
				toks = append(toks, fieldToken{text: string(rs[i]), quoted: false, isSwitch: true})
				i++
			}
		default:
			start := i
			for i < len(rs) && !unicode.IsSpace(rs[i]) && rs[i] != '"' && rs[i] != '\\' &&
				rs[i] != '“' && rs[i] != '”' {
				i++
			}
			toks = append(toks, fieldToken{text: string(rs[start:i]), quoted: false, isSwitch: false})
		}
	}
	return toks
}

// fieldNames are Word's field names (ECMA-376 Part 1, 17.16.5, plus the
// legacy and add-in fields Word still writes). A field whose first word is
// none of these is a bookmark reference.
var fieldNames = map[string]bool{
	"ADDIN": true, "ADDRESSBLOCK": true, "ADVANCE": true, "ASK": true, "AUTHOR": true,
	"AUTONUM": true, "AUTONUMLGL": true, "AUTONUMOUT": true, "AUTOTEXT": true,
	"AUTOTEXTLIST": true, "BARCODE": true, "BIBLIOGRAPHY": true, "BIDIOUTLINE": true,
	"CITATION": true, "COMMENTS": true, "COMPARE": true, "CONTROL": true, "CREATEDATE": true,
	"DATA": true, "DATABASE": true, "DATE": true, "DDE": true, "DDEAUTO": true,
	"DISPLAYBARCODE": true, "DOCPROPERTY": true, "DOCVARIABLE": true, "EDITTIME": true,
	"EMBED": true, "EQ": true, "FILENAME": true, "FILESIZE": true, "FILLIN": true,
	"FORMCHECKBOX": true, "FORMDROPDOWN": true, "FORMTEXT": true, "GLOSSARY": true,
	"GOTOBUTTON": true, "GREETINGLINE": true, "HTMLCONTROL": true, "IF": true,
	"IMPORT": true, "INCLUDE": true, "INCLUDEPICTURE": true, "INCLUDETEXT": true,
	"INDEX": true, "INFO": true, "KEYWORDS": true, "LASTSAVEDBY": true, "LINK": true,
	"LISTNUM": true, "MACROBUTTON": true, "MERGEBARCODE": true, "MERGEFIELD": true,
	"MERGEREC": true, "MERGESEQ": true, "NEXT": true, "NEXTIF": true, "NUMCHARS": true,
	"NUMPAGES": true, "NUMWORDS": true, "OCX": true, "PAGE": true, "PRINT": true,
	"PRINTDATE": true, "PRIVATE": true, "QUOTE": true, "RD": true, "REVNUM": true,
	"SAVEDATE": true, "SECTION": true, "SECTIONPAGES": true, "SEQ": true, "SET": true,
	"SHAPE": true, "SKIPIF": true, "STYLEREF": true, "SUBJECT": true, "SYMBOL": true,
	"TA": true, "TC": true, "TEMPLATE": true, "TIME": true, "TITLE": true, "TOA": true,
	"TOC": true, "USERADDRESS": true, "USERINITIALS": true, "USERNAME": true, "XE": true,
}
