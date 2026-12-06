package bridge

import (
	"github.com/theAstiv/docx-go/internal/oxml/wml"
	itemplate "github.com/theAstiv/docx-go/internal/template"
)

// Stories returns the stories (body, headers, footers) of doc, which is a
// *docx.Document. It takes any because this package cannot import docx:
// docx imports it to set the variable. Set by package docx in init.
var Stories func(doc any) []itemplate.Story

// UnparsedParts returns the bytes of the parts of doc that hold text but
// docx keeps opaque: the comments part, and a footnotes or endnotes part
// that does not parse. Set by package docx in init.
var UnparsedParts func(doc any) map[string][]byte

// UnparsedIDs returns the wp:docPr ids and the annotation ids (comments,
// bookmarks, tracked changes) held in the parts UnparsedParts returns,
// from one scan. Footnotes and endnotes that parse are stories, scanned by
// the engine. Set by package docx in init.
var UnparsedIDs func(doc any) (docPr, annotations []int64)

// BoundParts returns the bytes of the parts data-bound content controls read
// from (docProps/core.xml, customXml/item*.xml). Set by package docx in init.
var BoundParts func(doc any) map[string][]byte

// SetPart replaces the bytes of one of doc's opaque parts. Set by package
// docx in init.
var SetPart func(doc any, path string, data []byte)

// AddImage stores an image in doc, with its relationship on the part at
// path part, and returns the inline picture to place, with docPrID as its
// wp:docPr id. Set by package docx in init.
var AddImage func(doc any, part string, img itemplate.ImageValue, docPrID int64) (*wml.CT_Drawing, error)

// AddHyperlink adds an external hyperlink relationship to url on the part
// at path part of doc, making sure the Hyperlink character style exists,
// and returns the relationship id and the style id to use. Set by package
// docx in init.
var AddHyperlink func(doc any, part, url string) (relID, styleID string, err error)

// Include copies the body of src (a *docx.Document) into doc for an include
// tag: styles, lists, images and notes go into doc's package, the blocks
// come back for the engine to place. Set by package docx in init.
var Include func(doc, src any, ids itemplate.IncludeIDs) (*itemplate.Included, error)

// IncludeSource returns a copy of src's body and notes, changing nothing,
// for the structure check. Set by package docx in init.
var IncludeSource func(src any) (*itemplate.Included, error)

// Snapshot records the state of doc's package that adding images and links
// changes, and returns the function that restores it. Set by package docx
// in init.
var Snapshot func(doc any) (restore func(), err error)
