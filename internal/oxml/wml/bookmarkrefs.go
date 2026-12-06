package wml

import (
	"encoding/xml"
	"strings"
	"unicode"
	"unicode/utf8"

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
	if i := fieldBookmark(toks); i >= 0 {
		r.add(toks[i].text)
	}
}

// fieldBookmark returns the index of the token of a field instruction that
// names the bookmark the field points at, or -1.
func fieldBookmark(toks []fieldToken) int {
	if len(toks) == 0 || toks[0].quoted || toks[0].isSwitch {
		return -1
	}
	name := strings.ToUpper(toks[0].text)
	args, known := argSwitches[name]
	if !known {
		if fieldNames[name] || !isBookmarkWord(toks[0].text) {
			return -1
		}
		// A bare bookmark name: Word reads the field as a REF.
		return 0
	}
	positional, location := -1, -1
	for i := 1; i < len(toks); i++ {
		t := toks[i]
		if !t.isSwitch {
			if positional < 0 {
				positional = i
			}
			continue
		}
		takesArg := strings.ContainsAny(t.text, "*#@") ||
			(len(t.text) == 1 && strings.Contains(args, strings.ToLower(t.text)))
		if !takesArg || i+1 >= len(toks) || toks[i+1].isSwitch {
			continue
		}
		i++
		if name == "HYPERLINK" && strings.EqualFold(t.text, "l") {
			location = i
		}
	}
	switch {
	case name == "HYPERLINK":
		// With an address, \l names a place in that other document.
		if location >= 0 && toks[location].text != "" && (positional < 0 || toks[positional].text == "") {
			return location
		}
	case positional >= 0 && toks[positional].text != "":
		return positional
	}
	return -1
}

// RenameFieldBookmark returns instr, a field instruction, with the bookmark
// it points at (as ReferencedBookmarks reads it: REF, PAGEREF, NOTEREF,
// HYPERLINK \l, or a bare bookmark name) renamed through names, whose keys
// are folded with FoldBookmarkName. The rest of the instruction is kept
// byte for byte; an instruction naming no bookmark in names is returned
// unchanged.
func RenameFieldBookmark(instr string, names map[string]string) string {
	if len(names) == 0 {
		return instr
	}
	toks := fieldTokens(instr)
	i := fieldBookmark(toks)
	if i < 0 {
		return instr
	}
	to, ok := names[FoldBookmarkName(toks[i].text)]
	if !ok {
		return instr
	}
	rs := []rune(instr)
	return string(rs[:toks[i].start]) + to + string(rs[toks[i].end:])
}

// fieldInstr is one open complex field met while cloning: its instruction
// text so far, and whether its instruction is complete (separate seen).
type fieldInstr struct {
	text string
	done bool
}

// trackField updates the stack of open complex fields for a w:fldChar of
// type typ.
func trackField(fields []fieldInstr, typ string) []fieldInstr {
	switch typ {
	case "begin":
		return append(fields, fieldInstr{text: "", done: false})
	case "separate":
		if n := len(fields); n > 0 {
			fields[n-1].done = true
		}
	case "end":
		if n := len(fields); n > 0 {
			return fields[:n-1]
		}
	}
	return fields
}

// renameFieldPiece returns piece, one w:instrText of a field whose
// instruction so far is prior, with the bookmark the instruction points at
// renamed through names when that bookmark's name lies wholly in piece.
// The instruction is read as a whole, so a word alone in piece is a bookmark
// only when the field is one that names a bookmark there (REF, PAGEREF, a
// bare name, ...), not, say, a MERGEFIELD's argument. A name split across
// pieces is not renamed.
func renameFieldPiece(prior, piece string, names map[string]string) string {
	if len(names) == 0 {
		return piece
	}
	toks := fieldTokens(prior + piece)
	i := fieldBookmark(toks)
	if i < 0 {
		return piece
	}
	to, ok := names[FoldBookmarkName(toks[i].text)]
	if !ok {
		return piece
	}
	off := utf8.RuneCountInString(prior)
	rs := []rune(piece)
	start, end := toks[i].start-off, toks[i].end-off
	if start < 0 || end > len(rs) || start > end {
		return piece
	}
	return string(rs[:start]) + to + string(rs[end:])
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
	// start and end are the rune offsets of the token's text in the
	// instruction (inside the quotes, for a quoted argument).
	start, end int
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
			start := i
			for i < len(rs) && rs[i] != '"' && rs[i] != '“' && rs[i] != '”' {
				if rs[i] == '\\' && i+1 < len(rs) && (rs[i+1] == '"' || rs[i+1] == '\\') {
					i++
				}
				b.WriteRune(rs[i])
				i++
			}
			end := min(i, len(rs))
			i++ // closing quote
			toks = append(toks, fieldToken{text: b.String(), quoted: true, isSwitch: false, start: start, end: end})
		case c == '\\':
			i++
			if i < len(rs) && !unicode.IsSpace(rs[i]) {
				toks = append(toks, fieldToken{text: string(rs[i]), quoted: false, isSwitch: true, start: i, end: i + 1})
				i++
			}
		default:
			start := i
			for i < len(rs) && !unicode.IsSpace(rs[i]) && rs[i] != '"' && rs[i] != '\\' &&
				rs[i] != '“' && rs[i] != '”' {
				i++
			}
			toks = append(toks, fieldToken{text: string(rs[start:i]), quoted: false, isSwitch: false, start: start, end: i})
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
