package docx

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // register the GIF decoder for image.DecodeConfig
	_ "image/jpeg" // register the JPEG decoder for image.DecodeConfig
	_ "image/png"  // register the PNG decoder for image.DecodeConfig
	"io"
	"iter"
	"math"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
	"github.com/theAstiv/docx-go/internal/parts"
)

// maxImageBytes bounds how much AddImage reads from its reader.
const maxImageBytes = 64 << 20

// emuPerPixel converts pixels to EMU at the default 96 DPI.
const emuPerPixel = 914400 / 96

// maxExtent is the largest ST_PositiveCoordinate (ECMA-376 20.1.10.42), the
// type of an inline picture's wp:extent and a:ext sizes: about 745 km.
const maxExtent = 27273042316900

// Errors returned by Run.AddImage. Test with errors.Is.
var (
	// ErrUnsupportedImage reports image data that is not PNG, JPEG or GIF.
	ErrUnsupportedImage = errors.New("docx: unsupported image format")
	// ErrInvalidImageSize reports a negative width or height, or a displayed
	// size above the schema maximum of 27,273,042,316,900 EMU.
	ErrInvalidImageSize = errors.New("docx: invalid image size")
	// ErrImageTooLarge reports image data above the 64 MiB limit.
	ErrImageTooLarge = errors.New("docx: image too large")
)

// ImageOptions configures Run.AddImage.
type ImageOptions struct {
	// Width and Height set the displayed size. If both are zero the image is
	// shown at its pixel size at 96 DPI. If only one is set the other follows
	// from the image's aspect ratio. A resulting size above 27,273,042,316,900
	// EMU (the schema maximum) is ErrInvalidImageSize.
	Width, Height EMU
	// AltText describes the image for screen readers. It is written even when
	// empty (an empty description marks the image decorative); Validate flags
	// an empty value.
	AltText string
	// Title is an optional tooltip-style title.
	Title string
	// FallbackPNG is required when the image is SVG: a PNG rendering of it,
	// which is what Word before 2016, LibreOffice and Google Docs show
	// (Word 2016 and later show the SVG). The standard library cannot
	// render SVG, so it must come from the caller. It is ignored for other
	// formats.
	FallbackPNG []byte
}

// Image is a proxy for a picture: an inline one (w:drawing/wp:inline) or a
// floating one (w:drawing/wp:anchor).
type Image struct {
	d  *wml.CT_Drawing
	st *story
}

// AddImage reads an image from r, stores it in the package and appends an
// inline picture of it to the run.
//
// PNG, JPEG and GIF are supported, and SVG with ImageOptions.FallbackPNG
// (without it, SVG input returns ErrUnsupportedImage). An SVG's size comes
// from its width and height, else its viewBox (in pixels at 96 DPI), else
// the fallback's pixel size. Identical image bytes are stored once however
// many times they are added, and in headers and footers the image
// relationship lives on the header or footer part.
func (r *Run) AddImage(rd io.Reader, opts ImageOptions) (*Image, error) {
	data, err := readImage(rd, opts)
	if err != nil {
		return nil, err
	}
	spec, err := storePicture(r.st.pkg, r.st.src, data, opts, r.st.allocDocPr)
	if err != nil {
		return nil, err
	}
	d := wml.NewInlinePicture(spec)
	r.r.Children = append(r.r.Children, d)
	return &Image{d: d, st: r.st}, nil
}

// readImage checks the requested size and reads the image data.
func readImage(rd io.Reader, opts ImageOptions) ([]byte, error) {
	if opts.Width < 0 || opts.Height < 0 {
		return nil, fmt.Errorf("%w: %d x %d EMU", ErrInvalidImageSize, opts.Width, opts.Height)
	}
	data, err := io.ReadAll(io.LimitReader(rd, maxImageBytes+1))
	if err != nil {
		return nil, fmt.Errorf("docx: read image: %w", err)
	}
	return data, nil
}

// allocDocPr returns a fresh document-wide wp:docPr id and records it.
func (s *story) allocDocPr() int64 {
	id := s.nextDocPrID()
	s.noteDocPr(id)
	return id
}

// newPicture validates and sizes image data, stores it in pkg with a
// relationship from the part at src, and builds the inline picture. docPrID
// is called once the image is stored, for the drawing's wp:docPr id. It is
// used by template image values.
func newPicture(pkg *parts.Package, src string, data []byte, opts ImageOptions, docPrID func() int64) (*wml.CT_Drawing, error) {
	spec, err := storePicture(pkg, src, data, opts, docPrID)
	if err != nil {
		return nil, err
	}
	return wml.NewInlinePicture(spec), nil
}

// storePicture validates and sizes image data, stores it in pkg with a
// relationship from the part at src (an SVG with its PNG fallback), and
// returns the picture's description. docPrID is called once the image is
// stored. It is shared by AddImage, AddFloatingImage and template image
// values.
func storePicture(pkg *parts.Package, src string, data []byte, opts ImageOptions, docPrID func() int64) (wml.InlinePictureSpec, error) {
	var spec wml.InlinePictureSpec
	if opts.Width < 0 || opts.Height < 0 {
		return spec, fmt.Errorf("%w: %d x %d EMU", ErrInvalidImageSize, opts.Width, opts.Height)
	}
	if len(data) > maxImageBytes {
		return spec, fmt.Errorf("%w: more than %d bytes", ErrImageTooLarge, maxImageBytes)
	}
	if looksLikeSVG(data) {
		return storeSVG(pkg, src, data, opts, docPrID)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return spec, fmt.Errorf("%w: %w", ErrUnsupportedImage, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return spec, fmt.Errorf("%w: %d x %d pixels", ErrUnsupportedImage, cfg.Width, cfg.Height)
	}

	cx, cy, err := displaySize(int64(cfg.Width)*emuPerPixel, int64(cfg.Height)*emuPerPixel, opts)
	if err != nil {
		return spec, err
	}

	relID, fileName, err := pkg.AddImage(src, data, format)
	if err != nil {
		return spec, fmt.Errorf("docx: add image: %w", err)
	}
	return wml.InlinePictureSpec{
		RID:      relID,
		FileName: fileName,
		CX:       cx,
		CY:       cy,
		DocPrID:  docPrID(),
		AltText:  opts.AltText,
		Title:    opts.Title,
		SVGRID:   "",
	}, nil
}

// storeSVG stores an SVG image and its PNG fallback (C11): the picture's
// a:blip embeds the PNG, and an asvg:svgBlip extension embeds the SVG.
func storeSVG(pkg *parts.Package, src string, data []byte, opts ImageOptions, docPrID func() int64) (wml.InlinePictureSpec, error) {
	var spec wml.InlinePictureSpec
	if len(opts.FallbackPNG) == 0 {
		return spec, fmt.Errorf("%w: SVG needs a PNG rendering in ImageOptions.FallbackPNG", ErrUnsupportedImage)
	}
	if len(opts.FallbackPNG) > maxImageBytes {
		return spec, fmt.Errorf("%w: FallbackPNG has more than %d bytes", ErrImageTooLarge, maxImageBytes)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(opts.FallbackPNG))
	if err != nil || format != "png" {
		return spec, fmt.Errorf("%w: ImageOptions.FallbackPNG is not a PNG image", ErrUnsupportedImage)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return spec, fmt.Errorf("%w: FallbackPNG is %d x %d pixels", ErrUnsupportedImage, cfg.Width, cfg.Height)
	}
	natW, natH, ok, err := svgSize(data)
	if err != nil {
		return spec, err
	}
	if !ok {
		natW, natH = int64(cfg.Width)*emuPerPixel, int64(cfg.Height)*emuPerPixel
	}
	cx, cy, err := displaySize(natW, natH, opts)
	if err != nil {
		return spec, err
	}

	svgRID, fileName, err := pkg.AddImage(src, data, "svg")
	if err != nil {
		return spec, fmt.Errorf("docx: add image: %w", err)
	}
	pngRID, _, err := pkg.AddImage(src, opts.FallbackPNG, "png")
	if err != nil {
		return spec, fmt.Errorf("docx: add image: %w", err)
	}
	return wml.InlinePictureSpec{
		RID:      pngRID,
		FileName: fileName,
		CX:       cx,
		CY:       cy,
		DocPrID:  docPrID(),
		AltText:  opts.AltText,
		Title:    opts.Title,
		SVGRID:   svgRID,
	}, nil
}

// svgSize returns an SVG's natural size in EMU; ok is false when the SVG
// does not state one.
func svgSize(data []byte) (w, h int64, ok bool, err error) {
	pw, ph, ok, err := parts.SVGSize(data)
	if err != nil {
		return 0, 0, false, fmt.Errorf("%w: %w", ErrUnsupportedImage, err)
	}
	if !ok {
		return 0, 0, false, nil
	}
	return round64(pw * emuPerPixel), round64(ph * emuPerPixel), true, nil
}

// displaySize resolves the displayed size in EMU from the image's natural
// size in EMU and the options.
func displaySize(natW, natH int64, opts ImageOptions) (cx, cy int64, err error) {
	w, h := int64(opts.Width), int64(opts.Height)
	switch {
	case w == 0 && h == 0:
		w, h = natW, natH
	case h == 0:
		h = scaleRound(w, natH, natW)
	case w == 0:
		w = scaleRound(h, natW, natH)
	}
	if w <= 0 || h <= 0 || w > maxExtent || h > maxExtent {
		return 0, 0, fmt.Errorf("%w: %d x %d EMU", ErrInvalidImageSize, w, h)
	}
	return w, h, nil
}

// scaleRound returns v*num/den rounded to the nearest integer, saturating
// instead of overflowing.
func scaleRound(v, num, den int64) int64 {
	if den == 0 {
		return 0
	}
	f := math.Round(float64(v) * float64(num) / float64(den))
	if f > math.MaxInt64/2 {
		return math.MaxInt64 / 2
	}
	return int64(f)
}

// looksLikeSVG sniffs for an SVG document, which image.DecodeConfig cannot
// identify and which would otherwise produce a confusing error.
func looksLikeSVG(data []byte) bool {
	head := data
	if len(head) > 1024 {
		head = head[:1024]
	}
	head = bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	head = bytes.TrimLeft(head, " \t\r\n")
	return bytes.HasPrefix(head, []byte("<svg")) ||
		(bytes.HasPrefix(head, []byte("<?xml")) && bytes.Contains(head, []byte("<svg")))
}

// Images iterates over the pictures in the run: inline drawings, and
// floating ones (Image.Floating) that hold a picture. Floating text boxes
// and shapes are not pictures and are skipped.
func (r *Run) Images() iter.Seq[*Image] {
	return func(yield func(*Image) bool) {
		for _, c := range r.r.Children {
			if d, ok := c.(*wml.CT_Drawing); ok && (d.IsInline() || (d.IsAnchor() && d.Picture() != nil)) {
				if !yield(&Image{d: d, st: r.st}) {
					return
				}
			}
		}
	}
}

// Size returns the displayed width and height.
func (i *Image) Size() (width, height EMU) {
	cx, cy, _ := i.d.ExtentEMU()
	return EMU(cx), EMU(cy)
}

// SetSize sets the displayed width and height. Both must be positive and at
// most 27,273,042,316,900 EMU (the schema maximum); other values are ignored.
func (i *Image) SetSize(width, height EMU) {
	if width <= 0 || height <= 0 || width > maxExtent || height > maxExtent {
		return
	}
	i.d.SetExtentEMU(int64(width), int64(height))
}

// AltText returns the alternative text.
func (i *Image) AltText() string { return i.d.AltText() }

// SetAltText sets the alternative text. An empty string marks the image
// decorative.
func (i *Image) SetAltText(s string) { i.d.SetAltText(s) }

// Title returns the title, or "".
func (i *Image) Title() string { return i.d.Title() }

// SetTitle sets the title. An empty string removes it.
func (i *Image) SetTitle(s string) { i.d.SetTitle(s) }

// Bytes returns the stored image file. It reports an error for a picture whose
// relationship is missing or external.
func (i *Image) Bytes() ([]byte, error) {
	rid := i.d.EmbedRID()
	data, ok := i.st.pkg.ImageData(i.st.src, rid)
	if !ok {
		return nil, fmt.Errorf("docx: image data for relationship %q not found", rid)
	}
	return append([]byte(nil), data...), nil
}
