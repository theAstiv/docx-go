package parts

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"

	"github.com/theAstiv/docx-go/internal/opc"
	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// Copying content from one package into another (document append and merge)
// moves the elements with wml.CloneWith and the parts they refer to with a
// Copier: images, charts, embedded objects, SmartArt, OLE objects and
// external links, each with the relationships of its own, recursively.

// ErrUncopiedRelationship is returned (wrapped) by Copier.CopyRel for a
// relationship to a part that holds a typed role (a header, footer, styles,
// numbering or notes part, ...). Such parts are not copied as bytes: the
// caller merges them through their typed model and records the relationship
// it made with Copier.MapRel before cloning content that refers to it.
var ErrUncopiedRelationship = errors.New("parts: relationship to a typed part is not copied")

// typedRelTypes are the relationship types whose target holds a typed role
// in a Package, or is package-level.
var typedRelTypes = map[string]bool{
	opc.RelTypeOfficeDocument:     true,
	opc.RelTypeStyles:             true,
	opc.RelTypeSettings:           true,
	opc.RelTypeWebSettings:        true,
	opc.RelTypeFontTable:          true,
	opc.RelTypeTheme:              true,
	opc.RelTypeNumbering:          true,
	opc.RelTypeHeader:             true,
	opc.RelTypeFooter:             true,
	opc.RelTypeComments:           true,
	opc.RelTypeFootnotes:          true,
	opc.RelTypeEndnotes:           true,
	opc.RelTypeCommentsExtended:   true,
	opc.RelTypeCommentsIDs:        true,
	opc.RelTypeCommentsExtensible: true,
	opc.RelTypeThumbnail:          true,
	opc.RelTypeCoreProps:          true,
	opc.RelTypeExtendedProps:      true,
	relTypeGlossary:               true,
}

const relTypeGlossary = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/glossaryDocument"

// Copier copies relationships, and the parts they name, from a source
// package into a target package. One Copier serves one source/target pair;
// it remembers what it copied, so a part referred to many times (one image
// in a hundred paragraphs, a chart part both a drawing and another part
// name) is copied once.
//
// Everything it writes goes through the target's OPC package (parts,
// relationships, content types) and media index, which Package.Snapshot
// records, so a failed merge can be undone with Restore.
type Copier struct {
	dst, src *Package
	// parts maps a source part name (lower case) to the target part it was
	// copied to.
	parts map[string]string
	// rels maps a relationship of a source part to the one made for it on a
	// target part.
	rels map[copyKey]string
	// hdrFtr maps a source header or footer part (lower case) to the
	// relationship id of its copy on the target's main document
	// (copysections.go); blank holds the ids of the empty header and footer
	// parts made for sections that show none (index 0 header, 1 footer).
	hdrFtr map[string]string
	blank  [2]string
}

type copyKey struct{ srcPart, dstPart, id string }

// NewCopier returns a Copier from src into dst. src and dst may be the same
// package (a document appended to itself): parts are then copied beside the
// originals, and images reuse theirs.
func NewCopier(dst, src *Package) *Copier {
	return &Copier{
		dst: dst, src: src, parts: map[string]string{}, rels: map[copyKey]string{},
		hdrFtr: map[string]string{}, blank: [2]string{},
	}
}

// RelMap returns the function for wml.CloneFixup.RelMap when content of the
// source part srcPart (e.g. src.DocPath()) is cloned into the target part
// dstPart: each relationship id the content refers to is copied with
// CopyRel on first use.
func (c *Copier) RelMap(srcPart, dstPart string) wml.RelMapFunc {
	return func(old string) (string, bool, error) {
		return c.CopyRel(srcPart, dstPart, old)
	}
}

// MapRel records that relationship id of the source part srcPart was carried
// over as newID on the target part dstPart, for a part the caller copied
// itself (ErrUncopiedRelationship). Later CopyRel calls for it return newID.
func (c *Copier) MapRel(srcPart, dstPart, id, newID string) {
	c.rels[c.key(srcPart, dstPart, id)] = newID
}

func (c *Copier) key(srcPart, dstPart, id string) copyKey {
	return copyKey{strings.ToLower(srcPart), strings.ToLower(dstPart), id}
}

// CopyRel copies relationship id of the source part srcPart to the target
// part dstPart and returns the id it has there. An external relationship
// (a hyperlink) is copied as it is; an internal one has its part copied
// first (CopyPart). An identical relationship dstPart already has is reused.
//
// ok is false, with no error, when the source part has no relationship id or
// it names no part (a missing part, or a target that is not a valid part
// name): content referring to it was already broken, and the caller drops the
// reference. A relationship to a typed part is ErrUncopiedRelationship.
func (c *Copier) CopyRel(srcPart, dstPart, id string) (string, bool, error) {
	k := c.key(srcPart, dstPart, id)
	if newID, ok := c.rels[k]; ok {
		return newID, true, nil
	}
	if err := c.src.pkg.RelsErr(srcPart); err != nil {
		return "", false, fmt.Errorf("parts: copy: %w", err)
	}
	r, ok := c.src.pkg.Rels(srcPart).ByID(id)
	if !ok {
		return "", false, nil
	}
	if typedRelTypes[r.Type] {
		return "", false, fmt.Errorf("%w: %s %q of %s", ErrUncopiedRelationship, path.Base(r.Type), id, srcPart)
	}
	rels := c.dst.pkg.Rels(dstPart)
	if strings.EqualFold(r.TargetMode, targetModeExternal) {
		newID := reuseRel(rels, r.Type, r.Target, targetModeExternal)
		if newID == "" {
			newID = rels.Add(r.Type, r.Target, targetModeExternal)
		}
		c.rels[k] = newID
		return newID, true, nil
	}
	srcName, data, ok := c.src.locate(srcPart, r)
	if !ok || data == nil {
		return "", false, nil
	}
	dstName, err := c.CopyPart(srcName, r.Type)
	if err != nil {
		return "", false, err
	}
	target, err := c.targetFor(dstPart, dstName)
	if err != nil {
		return "", false, err
	}
	newID := reuseRel(rels, r.Type, target, "")
	if newID == "" {
		newID = rels.Add(r.Type, target, "")
	}
	c.rels[k] = newID
	return newID, true, nil
}

// reuseRel returns the id of a relationship in rels of relType to target
// with mode, or "".
func reuseRel(rels *opc.Rels, relType, target, mode string) string {
	for _, e := range rels.ByType(relType) {
		if e.Target == target && strings.EqualFold(e.TargetMode, mode) {
			return e.ID
		}
	}
	return ""
}

// targetFor returns the relationship target that reaches the target part
// dstName from dstPart, checked to resolve back to it: a target is never
// written unchecked.
func (c *Copier) targetFor(dstPart, dstName string) (string, error) {
	target, err := relativeTarget(dstPart, dstName)
	if err != nil {
		return "", err
	}
	if back, ok := resolveRelPath(dstPart, target); !ok || !strings.EqualFold(back, dstName) {
		return "", fmt.Errorf("parts: copy: target %q from %q does not resolve to %q", target, dstPart, dstName)
	}
	return target, nil
}

// CopyPart copies the source part srcName (a stored name), reached through a
// relationship of relType, into the target package and returns its name
// there. The part keeps its bytes and its content type, and its own
// relationships are copied with it, under the same ids (its bytes refer to
// them), recursively. A part copied before is not copied again.
//
// Images (relType image) are stored in the target's media folder and
// deduplicated by content: bytes the target already holds with the same
// content type are reused. Other parts keep their source name when the
// target has no part by that name (ignoring case), else take a numbered
// variant beside it (word/charts/chart1.xml → word/charts/chart2.xml).
func (c *Copier) CopyPart(srcName, relType string) (string, error) {
	if stored, ok := c.src.pkg.FindPart(srcName); ok {
		srcName = stored
	}
	lk := strings.ToLower(srcName)
	if dstName, ok := c.parts[lk]; ok {
		return dstName, nil
	}
	data := c.src.pkg.Part(srcName)
	if data == nil {
		return "", fmt.Errorf("parts: copy: no part %q in the source package", srcName)
	}
	ct := c.src.pkg.ContentTypes.ContentTypeFor("/" + srcName)
	if ct == "" {
		return "", fmt.Errorf("parts: copy: %w: part %q has no content type", ErrMalformedPart, srcName)
	}
	if err := c.src.pkg.RelsErr(srcName); err != nil {
		return "", fmt.Errorf("parts: copy: %w", err)
	}
	srcRels := c.src.pkg.Rels(srcName).All()

	if relType == opc.RelTypeImage && len(srcRels) == 0 {
		dstName, ok, err := c.copyImage(srcName, data, ct)
		if err != nil {
			return "", err
		}
		if ok {
			c.parts[lk] = dstName
			return dstName, nil
		}
	}
	dstName, err := c.freeCopyName(srcName)
	if err != nil {
		return "", err
	}
	// A relationships set may outlive its part (a stale entry in the
	// archive); the copy starts from an empty one.
	c.dst.pkg.DeletePart(dstName)
	c.dst.pkg.SetPart(dstName, data)
	c.setContentType(srcName, dstName, ct)
	c.parts[lk] = dstName

	rels := c.dst.pkg.Rels(dstName)
	for _, r := range srcRels {
		if strings.EqualFold(r.TargetMode, targetModeExternal) {
			rels.AddWithID(r.ID, r.Type, r.Target, targetModeExternal)
			continue
		}
		if typedRelTypes[r.Type] {
			return "", fmt.Errorf("%w: %s %q of %s", ErrUncopiedRelationship, path.Base(r.Type), r.ID, srcName)
		}
		subName, subData, ok := c.src.locate(srcName, r)
		if !ok || subData == nil {
			// Broken in the source already; the part's bytes still refer to
			// the id, so it is left out rather than pointed elsewhere.
			continue
		}
		subDst, err := c.CopyPart(subName, r.Type)
		if err != nil {
			return "", err
		}
		target, err := c.targetFor(dstName, subDst)
		if err != nil {
			return "", err
		}
		rels.AddWithID(r.ID, r.Type, target, "")
	}
	return dstName, nil
}

// copyImage stores an image in the target's media folder, or finds the same
// bytes there with the same content type, and returns the part name. It
// reports false for a name the media folder cannot take (no extension), and
// an error when the media folder holds no free name (nextMediaName).
func (c *Copier) copyImage(srcName string, data []byte, ct string) (string, bool, error) {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(srcName), "."))
	if ext == "" || !opc.IsPartName("x."+ext) {
		return "", false, nil
	}
	c.dst.loadImageIndex()
	sum := sha256.Sum256(data)
	if found, ok := c.dst.imgByHash[sum]; ok && c.dst.pkg.ContentTypes.ContentTypeFor("/"+found) == ct {
		return found, true, nil
	}
	name, err := c.dst.nextMediaName(ext)
	if err != nil {
		return "", false, fmt.Errorf("parts: copy %q: %w", srcName, err)
	}
	c.dst.pkg.DeletePart(name)
	c.dst.pkg.SetPart(name, data)
	c.setContentType(srcName, name, ct)
	if _, dup := c.dst.imgByHash[sum]; !dup {
		c.dst.imgByHash[sum] = name
	}
	return name, true, nil
}

// freeCopyName returns srcName when the target can store a part under it,
// else the first numbered variant it can ("chart1.xml" → "chart2.xml", ...).
// When none can be stored (a target part is named like the folder, so every
// name in it would nest with that part), it returns ErrMalformedPart.
func (c *Copier) freeCopyName(srcName string) (string, error) {
	if c.usable(srcName) {
		return srcName, nil
	}
	dir, file := path.Split(srcName)
	ext := path.Ext(file)
	stem := strings.TrimRight(strings.TrimSuffix(file, ext), "0123456789")
	// A stored or pending part blocks at most one variant unless it blocks
	// them all, so more tries than parts means none is free.
	tries := len(c.dst.pkg.PartPaths()) + len(c.dst.notesPaths()) + len(c.dst.Headers) + len(c.dst.Footers) + 8
	for n := 1; n <= tries; n++ {
		if name := dir + stem + strconv.Itoa(n) + ext; c.usable(name) {
			return name, nil
		}
	}
	return "", fmt.Errorf("parts: copy %q: %w: no free name in the target (a part is stored under the name of its folder)",
		srcName, ErrMalformedPart)
}

// usable reports whether the target can store a new part under name.
func (c *Copier) usable(name string) bool {
	return opc.IsPartName(name) && !c.dst.taken(name) && !c.dst.nestsWithPart(name)
}

// setContentType gives the target part dstName the content type ct, which
// the source part srcName has. A source that types the part through an
// extension default does the same in the target when the target has no
// default for the extension; otherwise the part gets an override, unless the
// target's default already gives it ct.
func (c *Copier) setContentType(srcName, dstName, ct string) {
	cts := c.dst.pkg.ContentTypes
	if cts.ContentTypeFor("/"+dstName) == ct {
		return
	}
	ext := strings.TrimPrefix(path.Ext(dstName), ".")
	if ext != "" && !hasOverride(c.src.pkg.ContentTypes, "/"+srcName) && defaultFor(cts, ext) == "" &&
		!hasOverride(cts, "/"+dstName) {
		cts.SetDefault(ext, ct)
		return
	}
	cts.SetOverride("/"+dstName, ct)
}

func hasOverride(cts *opc.ContentTypes, partName string) bool {
	for _, o := range cts.Overrides {
		if strings.EqualFold(o.PartName, partName) {
			return true
		}
	}
	return false
}

func defaultFor(cts *opc.ContentTypes, ext string) string {
	for _, d := range cts.Defaults {
		if strings.EqualFold(d.Extension, ext) {
			return d.ContentType
		}
	}
	return ""
}
