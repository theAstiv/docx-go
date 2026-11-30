package docx

import (
	"errors"
	"fmt"
	"io"
	"math"

	"github.com/theAstiv/docx-go/internal/oxml/wml"
)

// ErrInvalidPosition reports a floating image position, alignment or wrap
// distance that the schema does not allow: an unknown base or alignment, a
// base or alignment of the wrong axis (RelativeToLine horizontally,
// FloatAlignLeft vertically), both Align and Offset set, an offset outside
// the 32-bit range, or a negative distance.
var ErrInvalidPosition = errors.New("docx: invalid floating image position")

// FloatRelativeTo is the base a floating image's position is measured from
// (wp:positionH/@relativeFrom, wp:positionV/@relativeFrom).
type FloatRelativeTo string

// Bases for Position.RelativeTo. Each is valid on the axes its comment
// names.
const (
	// RelativeToMargin: the page margins (both axes).
	RelativeToMargin FloatRelativeTo = "margin"
	// RelativeToPage: the page edge (both axes).
	RelativeToPage FloatRelativeTo = "page"
	// RelativeToColumn: the text column holding the anchor (horizontal; the
	// default).
	RelativeToColumn FloatRelativeTo = "column"
	// RelativeToCharacter: the anchor's character (horizontal).
	RelativeToCharacter FloatRelativeTo = "character"
	// RelativeToLeftMargin: the left margin area (horizontal).
	RelativeToLeftMargin FloatRelativeTo = "leftMargin"
	// RelativeToRightMargin: the right margin area (horizontal).
	RelativeToRightMargin FloatRelativeTo = "rightMargin"
	// RelativeToInsideMargin: the inside margin on facing pages (both axes).
	RelativeToInsideMargin FloatRelativeTo = "insideMargin"
	// RelativeToOutsideMargin: the outside margin on facing pages (both
	// axes).
	RelativeToOutsideMargin FloatRelativeTo = "outsideMargin"
	// RelativeToParagraph: the paragraph holding the anchor (vertical; the
	// default).
	RelativeToParagraph FloatRelativeTo = "paragraph"
	// RelativeToLine: the line holding the anchor (vertical).
	RelativeToLine FloatRelativeTo = "line"
	// RelativeToTopMargin: the top margin area (vertical).
	RelativeToTopMargin FloatRelativeTo = "topMargin"
	// RelativeToBottomMargin: the bottom margin area (vertical).
	RelativeToBottomMargin FloatRelativeTo = "bottomMargin"
)

// FloatAlign aligns a floating image within its base (wp:align).
type FloatAlign string

// Alignments for Position.Align. Left and right are horizontal, top and
// bottom vertical; center, inside and outside work on both axes.
const (
	FloatAlignLeft    FloatAlign = "left"
	FloatAlignRight   FloatAlign = "right"
	FloatAlignTop     FloatAlign = "top"
	FloatAlignBottom  FloatAlign = "bottom"
	FloatAlignCenter  FloatAlign = "center"
	FloatAlignInside  FloatAlign = "inside"
	FloatAlignOutside FloatAlign = "outside"
)

// Position places a floating image on one axis. With Align set the image is
// aligned within RelativeTo; otherwise it sits Offset from RelativeTo's
// top-left corner (a negative offset moves it left or up).
type Position struct {
	// RelativeTo is the base; empty means RelativeToColumn horizontally and
	// RelativeToParagraph vertically, as Word does.
	RelativeTo FloatRelativeTo
	// Align, when set, takes the place of Offset, which must then be zero.
	Align  FloatAlign
	Offset EMU
}

// WrapMode is how text flows around a floating image.
type WrapMode string

// Wrap modes for FloatOptions.Wrap.
const (
	// WrapSquare wraps text around the image's bounding box (the default).
	WrapSquare WrapMode = "square"
	// WrapTight wraps text closely around the image. docx-go writes the
	// image's bounding rectangle as the wrap polygon, so it wraps like
	// WrapSquare until the polygon is edited in Word.
	WrapTight WrapMode = "tight"
	// WrapTopAndBottom keeps text above and below the image only.
	WrapTopAndBottom WrapMode = "topAndBottom"
	// WrapNone does not wrap: the image floats in front of the text, as with
	// WrapInFront.
	WrapNone WrapMode = "none"
	// WrapBehindText puts the image behind the text.
	WrapBehindText WrapMode = "behindText"
	// WrapInFront puts the image in front of the text.
	WrapInFront WrapMode = "inFront"
)

// WrapDistance is the space kept between a floating image and the text
// wrapped around it.
type WrapDistance struct {
	Top, Bottom, Left, Right EMU
}

// defaultWrapDistance is what Word writes for a picture whose layout is
// changed to Square: 0.125" left and right.
var defaultWrapDistance = WrapDistance{Top: 0, Bottom: 0, Left: 114300, Right: 114300}

// FloatOptions configures Run.AddFloatingImage. The zero value floats the
// image at the top-left of its column and paragraph with square wrapping,
// as Word does when a picture's layout is changed to Square.
type FloatOptions struct {
	ImageOptions
	// H and V place the image horizontally and vertically.
	H, V Position
	// Wrap is the text wrapping; empty means WrapSquare.
	Wrap WrapMode
	// Distance is the space between the image and the wrapped text; nil
	// means Word's default of 0.125" left and right and none above and
	// below.
	Distance *WrapDistance
	// LayoutInCell lays out an image anchored in a table cell inside the
	// cell. Nil means true, as Word does.
	LayoutInCell *bool
	// AllowOverlap lets the image overlap other floating objects. Nil means
	// true, as Word does.
	AllowOverlap *bool
}

// AddFloatingImage reads an image from rd, stores it in the package and
// appends a floating picture of it to the run: the run's paragraph is its
// anchor, and it is placed by opts.H and opts.V with text wrapped around it
// as opts.Wrap says. Image data, sizes and errors are as for AddImage;
// an invalid position or distance is ErrInvalidPosition, checked before
// anything is stored.
//
// The new image is put in front of every other floating object in the
// document (its relativeHeight is above theirs).
func (r *Run) AddFloatingImage(rd io.Reader, opts FloatOptions) (*Image, error) {
	as, err := anchorSpec(opts)
	if err != nil {
		return nil, err
	}
	data, err := readImage(rd, opts.ImageOptions)
	if err != nil {
		return nil, err
	}
	spec, err := storePicture(r.st.pkg, r.st.src, data, opts.ImageOptions, r.st.allocDocPr)
	if err != nil {
		return nil, err
	}
	as.RelativeHeight = r.st.allocRelativeHeight()
	d := wml.NewAnchoredPicture(spec, as)
	r.r.Children = append(r.r.Children, d)
	return &Image{d: d, st: r.st}, nil
}

// horizontalBases and verticalBases are the bases each axis allows.
var (
	horizontalBases = map[FloatRelativeTo]bool{
		RelativeToMargin: true, RelativeToPage: true, RelativeToColumn: true, RelativeToCharacter: true,
		RelativeToLeftMargin: true, RelativeToRightMargin: true, RelativeToInsideMargin: true, RelativeToOutsideMargin: true,
	}
	verticalBases = map[FloatRelativeTo]bool{
		RelativeToMargin: true, RelativeToPage: true, RelativeToParagraph: true, RelativeToLine: true,
		RelativeToTopMargin: true, RelativeToBottomMargin: true, RelativeToInsideMargin: true, RelativeToOutsideMargin: true,
	}
	horizontalAligns = map[FloatAlign]bool{
		FloatAlignLeft: true, FloatAlignRight: true, FloatAlignCenter: true, FloatAlignInside: true, FloatAlignOutside: true,
	}
	verticalAligns = map[FloatAlign]bool{
		FloatAlignTop: true, FloatAlignBottom: true, FloatAlignCenter: true, FloatAlignInside: true, FloatAlignOutside: true,
	}
)

// anchorSpec checks the floating options and turns them into the anchor's
// description, without its relativeHeight.
func anchorSpec(opts FloatOptions) (wml.AnchorSpec, error) {
	var as wml.AnchorSpec
	h, err := axis("horizontal", opts.H, RelativeToColumn, horizontalBases, horizontalAligns)
	if err != nil {
		return as, err
	}
	v, err := axis("vertical", opts.V, RelativeToParagraph, verticalBases, verticalAligns)
	if err != nil {
		return as, err
	}
	as.H, as.V = h, v

	switch opts.Wrap {
	case "", WrapSquare:
		as.Wrap = wml.WrapKindSquare
	case WrapTight:
		as.Wrap = wml.WrapKindTight
	case WrapTopAndBottom:
		as.Wrap = wml.WrapKindTopAndBottom
	case WrapNone, WrapInFront:
		as.Wrap = wml.WrapKindNone
	case WrapBehindText:
		as.Wrap, as.BehindDoc = wml.WrapKindNone, true
	default:
		return as, fmt.Errorf("%w: unknown wrap mode %q", ErrInvalidPosition, opts.Wrap)
	}

	dist := defaultWrapDistance
	if opts.Distance != nil {
		dist = *opts.Distance
	}
	for _, d := range []EMU{dist.Top, dist.Bottom, dist.Left, dist.Right} {
		if d < 0 || d > math.MaxUint32 {
			return as, fmt.Errorf("%w: wrap distance %d EMU", ErrInvalidPosition, d)
		}
	}
	as.DistT, as.DistB, as.DistL, as.DistR = int64(dist.Top), int64(dist.Bottom), int64(dist.Left), int64(dist.Right)
	as.LayoutInCell = opts.LayoutInCell == nil || *opts.LayoutInCell
	as.AllowOverlap = opts.AllowOverlap == nil || *opts.AllowOverlap
	return as, nil
}

func axis(name string, p Position, def FloatRelativeTo, bases map[FloatRelativeTo]bool, aligns map[FloatAlign]bool) (wml.AnchorPosition, error) {
	var ap wml.AnchorPosition
	base := p.RelativeTo
	if base == "" {
		base = def
	}
	if !bases[base] {
		return ap, fmt.Errorf("%w: %s position relative to %q", ErrInvalidPosition, name, base)
	}
	if p.Align != "" {
		if !aligns[p.Align] {
			return ap, fmt.Errorf("%w: %s alignment %q", ErrInvalidPosition, name, p.Align)
		}
		if p.Offset != 0 {
			return ap, fmt.Errorf("%w: %s position sets both Align and Offset", ErrInvalidPosition, name)
		}
	}
	if p.Offset < math.MinInt32 || p.Offset > math.MaxInt32 {
		return ap, fmt.Errorf("%w: %s offset %d EMU", ErrInvalidPosition, name, p.Offset)
	}
	ap.RelativeFrom, ap.Align, ap.Offset = string(base), string(p.Align), int64(p.Offset)
	return ap, nil
}

// allocRelativeHeight returns a relativeHeight above every floating object
// in the document and records it.
func (s *story) allocRelativeHeight() int64 {
	sc := s.scan()
	h := sc.NextRelativeHeight()
	sc.RelativeHeights = append(sc.RelativeHeights, h)
	return h
}

// Floating reports whether the image floats (wp:anchor) rather than sitting
// in the line of text.
func (i *Image) Floating() bool { return i.d.IsAnchor() }

// Crop is the share of a picture cut from each edge. A negative value adds
// space on that side instead.
type Crop struct {
	Left, Top, Right, Bottom ThousandthPercent
}

// Crop returns the picture's crop; the zero Crop means uncropped.
func (i *Image) Crop() Crop {
	l, t, r, b := i.d.Crop()
	return Crop{Left: clampPct(l), Top: clampPct(t), Right: clampPct(r), Bottom: clampPct(b)}
}

func clampPct(v int64) ThousandthPercent {
	switch {
	case v > math.MaxInt32:
		return math.MaxInt32
	case v < math.MinInt32:
		return math.MinInt32
	}
	return ThousandthPercent(v)
}

// SetCrop crops the picture (a:srcRect): c says how much of the image to cut
// from each edge, as a share of its width or height. The displayed size is
// unchanged, so the part kept is stretched to fill it; adjust it with
// SetSize to keep the proportions. The zero Crop removes the crop. A crop
// that leaves nothing (Left+Right or Top+Bottom of 100% or more) or an edge
// beyond ±100% is ignored.
func (i *Image) SetCrop(c Crop) {
	const whole = 100000
	for _, v := range []ThousandthPercent{c.Left, c.Top, c.Right, c.Bottom} {
		if v <= -whole || v >= whole {
			return
		}
	}
	if int64(c.Left)+int64(c.Right) >= whole || int64(c.Top)+int64(c.Bottom) >= whole {
		return
	}
	i.d.SetCrop(int64(c.Left), int64(c.Top), int64(c.Right), int64(c.Bottom))
}

// SVG returns the picture's SVG image, when it has one (an SVG added with a
// PNG fallback); Bytes returns the fallback.
func (i *Image) SVG() ([]byte, bool) {
	rid := i.d.SVGEmbedRID()
	if rid == "" {
		return nil, false
	}
	data, ok := i.st.pkg.ImageData(i.st.src, rid)
	if !ok {
		return nil, false
	}
	return append([]byte(nil), data...), true
}
