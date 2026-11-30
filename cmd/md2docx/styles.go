package main

import (
	"strconv"
	"strings"

	"github.com/theAstiv/docx-go/docx"
)

// Style ids and display names for the styles md2docx applies beyond Word's
// built-ins. They are the names pandoc uses, so a reference document made
// for pandoc styles code, inline code and block quotes here too.
const (
	styleSourceCode   = "SourceCode"
	nameSourceCode    = "Source Code"
	styleVerbatimChar = "VerbatimChar"
	nameVerbatimChar  = "Verbatim Char"
	styleBlockText    = "BlockText"
	nameBlockText     = "Block Text"

	// monoFont is the monospace face of code. Consolas ships with Windows and
	// Office; LibreOffice substitutes a metric-compatible face elsewhere.
	monoFont = "Consolas"
	// codeShading is the background of code blocks (light grey).
	codeShading = "F2F2F2"
	// quoteIndent is the indent of one block-quote level, and of one list
	// level (docx.ListOptions' default IndentPerLevel).
	quoteIndent docx.Twip = 720
)

// styleIDs holds the style ids the converter applies, resolved against the
// document: a style the reference template already has is used as it is,
// under its own id.
type styleIDs struct {
	normal   string
	heading  [7]string // [1]–[6]
	code     string    // paragraph style of code blocks
	verbatim string    // character style of inline code
	quote    string    // paragraph style of block-quote paragraphs
	table    string    // table style
}

// ensureStyles finds or creates every style the converter uses. A style the
// document already has (by id, else by display name) is left untouched, so a
// reference template's look wins; a missing one is created with a plain
// Word-like definition.
func ensureStyles(doc *docx.Document) styleIDs {
	st := doc.Styles()
	var ids styleIDs
	ids.normal = st.EnsureBuiltin(docx.StyleNormal).ID()
	builtin := [...]docx.BuiltinStyle{docx.StyleHeading1, docx.StyleHeading2, docx.StyleHeading3}
	for i, b := range builtin {
		ids.heading[i+1] = st.EnsureBuiltin(b).ID()
	}
	// Word's Normal.dotm defines heading 4–9 like heading 3; docx-go's
	// built-ins stop at 3, so 4–6 are made here when the document lacks them.
	for level := 4; level <= 6; level++ {
		id := "Heading" + strconv.Itoa(level)
		ids.heading[level] = paragraphStyle(st, id, "heading "+strconv.Itoa(level), ids.normal, func(s *docx.Style) {
			s.SetNext(ids.normal)
			pri := int64(9)
			s.SetUIPriority(&pri)
			f := s.Format()
			f.SetKeepNext(docx.On())
			f.SetKeepLines(docx.On())
			before, after := docx.Pt(2), docx.Twip(0)
			f.SetSpaceBefore(&before)
			f.SetSpaceAfter(&after)
			lvl := int64(level - 1)
			f.SetOutlineLevel(&lvl)
			font := s.Font()
			font.SetName("Calibri Light")
			font.SetColor("1F3763")
			switch level {
			case 4:
				font.SetItalic(docx.On())
			case 6:
				font.SetSizePt(10)
			}
		})
	}
	ids.code = paragraphStyle(st, styleSourceCode, nameSourceCode, ids.normal, func(s *docx.Style) {
		f := s.Format()
		zero, after := docx.Twip(0), docx.Pt(8)
		f.SetSpaceBefore(&zero)
		f.SetSpaceAfter(&after)
		f.SetLineSpacingAuto(docx.SingleLine())
		f.SetShading(codeShading)
		font := s.Font()
		font.SetName(monoFont)
		font.SetSizePt(10)
	})
	ids.verbatim = characterStyle(st, styleVerbatimChar, nameVerbatimChar, func(s *docx.Style) {
		s.Font().SetName(monoFont)
	})
	ids.quote = paragraphStyle(st, styleBlockText, nameBlockText, ids.normal, func(s *docx.Style) {
		f := s.Format()
		indent := quoteIndent
		f.SetLeftIndent(&indent)
		f.SetBorders(docx.ParagraphBorderOptions{
			Left: &docx.Border{Style: docx.BorderSingle, Width: 18, Space: 8, Color: "BFBFBF"},
		})
		s.Font().SetColor("404040")
	})
	ids.table = st.EnsureBuiltin(docx.StyleTableGrid).ID()
	return ids
}

// findStyle returns the document's style of kind typ with the given id, else
// the first whose display name matches name ignoring case, else nil.
func findStyle(st *docx.Styles, id, name string, typ docx.StyleType) *docx.Style {
	if s := st.ByID(id); s != nil && s.Type() == typ {
		return s
	}
	for s := range st.All() {
		if s.Type() == typ && strings.EqualFold(s.Name(), name) {
			return s
		}
	}
	return nil
}

// paragraphStyle returns the id of the paragraph style id/name, creating it
// based on basedOn and passing it to setup when the document has none.
func paragraphStyle(st *docx.Styles, id, name, basedOn string, setup func(*docx.Style)) string {
	if s := findStyle(st, id, name, docx.StyleTypeParagraph); s != nil {
		return s.ID()
	}
	s := st.AddParagraphStyle(freeID(st, id), name, docx.StyleOptions{BasedOn: basedOn, QuickStyle: true})
	setup(s)
	return s.ID()
}

// characterStyle is paragraphStyle for character styles.
func characterStyle(st *docx.Styles, id, name string, setup func(*docx.Style)) string {
	if s := findStyle(st, id, name, docx.StyleTypeCharacter); s != nil {
		return s.ID()
	}
	s := st.AddCharacterStyle(freeID(st, id), name, docx.StyleOptions{QuickStyle: true})
	setup(s)
	return s.ID()
}

// freeID returns id, or id with a number appended when the document already
// uses id for a style of another kind (Add*Style would return that style
// rather than create one).
func freeID(st *docx.Styles, id string) string {
	cand := id
	for n := 2; st.ByID(cand) != nil; n++ {
		cand = id + strconv.Itoa(n)
	}
	return cand
}
