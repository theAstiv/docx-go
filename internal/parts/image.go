package parts

import (
	"crypto/sha256"
	"fmt"
	"math"
	"path"
	"strings"

	"github.com/theAstiv/docx-go/internal/opc"
)

// PathMediaDir is the directory Word stores embedded images in.
const PathMediaDir = "word/media"

// imageContentTypes maps the extensions AddImage accepts to MIME types.
var imageContentTypes = map[string]string{
	"png":  "image/png",
	"jpeg": "image/jpeg",
	"jpg":  "image/jpeg",
	"gif":  "image/gif",
	"svg":  "image/svg+xml",
}

// ImageContentType returns the MIME type for an image extension (without the
// dot), or "" when the extension is not supported.
func ImageContentType(ext string) string {
	return imageContentTypes[strings.ToLower(ext)]
}

// loadImageIndex builds the hash index of media parts already in the package.
func (p *Package) loadImageIndex() {
	if p.imgByHash != nil {
		return
	}
	p.imgByHash = make(map[[sha256.Size]byte]string)
	for _, name := range p.pkg.PartPaths() {
		if strings.EqualFold(path.Dir(name), PathMediaDir) {
			sum := sha256.Sum256(p.pkg.Part(name))
			if _, dup := p.imgByHash[sum]; !dup {
				p.imgByHash[sum] = name
			}
		}
	}
}

// nextMediaName returns an unused word/media/imageN.ext path. Names compare
// ignoring case, as part names do: word/media/Image1.PNG takes image1.png.
// A name that would nest with a stored part (a part named word/media, or
// one stored below word/media/imageN.ext) is skipped; when every name
// would (a part named word/media), it returns ErrMalformedPart rather than
// writing a package with nested part names.
func (p *Package) nextMediaName(ext string) (string, error) {
	n := 1
	for _, name := range p.pkg.PartPaths() {
		if !strings.EqualFold(path.Dir(name), PathMediaDir) {
			continue
		}
		var i int
		base := strings.ToLower(strings.TrimSuffix(path.Base(name), path.Ext(name)))
		if _, err := fmt.Sscanf(base, "image%d", &i); err == nil && i >= n && i < math.MaxInt32 {
			n = i + 1
		}
	}
	// Each stored part blocks at most one name unless it blocks them all, so
	// more tries than parts means none is free.
	for range len(p.pkg.PartPaths()) + 2 {
		name := fmt.Sprintf("%s/image%d.%s", PathMediaDir, n, ext)
		if _, used := p.pkg.FindPart(name); !used && !p.nestsWithPart(name) {
			return name, nil
		}
		n++
	}
	return "", fmt.Errorf("%w: no free name in %s/ (a part is stored under that folder's name)", ErrMalformedPart, PathMediaDir)
}

// AddImage stores data as a media part and returns the ID of an image
// relationship from the part at source to it, along with the media file name.
//
// Identical bytes are stored once: a second call with the same data reuses
// the existing part, and reuses the relationship too when source already has
// one to it. ext is the lower-case extension without a dot; it must be one
// ImageContentType knows.
func (p *Package) AddImage(source string, data []byte, ext string) (relID, fileName string, err error) {
	ext = strings.ToLower(ext)
	if ImageContentType(ext) == "" {
		return "", "", fmt.Errorf("parts: add image: unsupported extension %q", ext)
	}
	p.loadImageIndex()

	sum := sha256.Sum256(data)
	mediaPath, ok := p.imgByHash[sum]
	if !ok {
		var err error
		if mediaPath, err = p.nextMediaName(ext); err != nil {
			return "", "", fmt.Errorf("parts: add image: %w", err)
		}
		p.pkg.SetPart(mediaPath, append([]byte(nil), data...))
		p.imgByHash[sum] = mediaPath
	}
	// A reused part may carry a different extension than ext (jpg vs jpeg).
	mediaExt := strings.TrimPrefix(path.Ext(mediaPath), ".")
	if mediaCT := ImageContentType(mediaExt); mediaCT != "" {
		p.pkg.ContentTypes.SetDefault(mediaExt, mediaCT)
	}

	target, relErr := relativeTarget(source, mediaPath)
	if relErr != nil {
		return "", "", relErr
	}
	rels := p.pkg.Rels(source)
	for _, r := range rels.ByType(opc.RelTypeImage) {
		if r.TargetMode == "" && r.Target == target {
			return r.ID, path.Base(mediaPath), nil
		}
	}
	return rels.Add(opc.RelTypeImage, target, ""), path.Base(mediaPath), nil
}

// relativeTarget returns the relationship target that reaches partPath from
// the directory of source.
func relativeTarget(source, partPath string) (string, error) {
	// Climb out of the source directory until it is a prefix of partPath, so a
	// part outside word/ (a glossary part, a document at the package root)
	// still gets a valid "../" target.
	dir := path.Dir(source)
	up := ""
	for dir != "." && dir != "/" && !strings.HasPrefix(partPath, dir+"/") {
		dir = path.Dir(dir)
		up += "../"
	}
	if dir == "." || dir == "/" {
		return up + partPath, nil
	}
	return up + strings.TrimPrefix(partPath, dir+"/"), nil
}

// ImageData returns the bytes of the image that the relationship relID of the
// part at source points to. It reports false when the relationship is missing,
// is not an internal image relationship, or its part is absent.
func (p *Package) ImageData(source, relID string) ([]byte, bool) {
	r, ok := p.pkg.Rels(source).ByID(relID)
	if !ok || r.Type != opc.RelTypeImage {
		return nil, false
	}
	_, data, ok := p.locate(source, r) // external and invalid targets: !ok
	if !ok || data == nil {
		return nil, false
	}
	return data, true
}
