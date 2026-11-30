package docx

import "math"

// Twip is a twentieth of a typographical point (1440 per inch).
// Used for indents, paragraph spacing, and table widths.
type Twip int64

// EMU is an English Metric Unit (914400 per inch).
// Used for DrawingML positions and sizes.
type EMU int64

// HalfPoint is half of a typographical point.
// Used for font sizes (e.g. 24 HalfPoints = 12pt).
type HalfPoint int32

// EighthPoint is one eighth of a typographical point.
// Used for border widths.
type EighthPoint int32

// FiftiethPercent is one fiftieth of a percent (i.e. 5000 = 100%).
// Used for table widths expressed as percentages.
type FiftiethPercent int32

// ThousandthPercent is one thousandth of a percent (100000 = 100%), the
// DrawingML percentage (ST_Percentage). Used for picture crops.
type ThousandthPercent int32

// PercentThousandths returns a ThousandthPercent value for the given
// percentage (PercentThousandths(12.5) is 12500).
func PercentThousandths(pct float64) ThousandthPercent {
	return ThousandthPercent(round32(pct * 1000))
}

// Percent converts a ThousandthPercent to a floating-point percentage.
func (p ThousandthPercent) Percent() float64 { return float64(p) / 1000 }

// LineSpacing240 is one two-hundred-fortieth of a line.
// Used for w:spacing/@w:line when lineRule="auto".
type LineSpacing240 int32

// ---- Constructors -----------------------------------------------------------

const (
	twipsPerInch = 1440
	twipsPerPt   = 20
	twipsPerPx   = 15 // at 96 dpi: 1px = 0.75pt = 15 twips
	emuPerInch   = 914400
	emuPerTwip   = emuPerInch / twipsPerInch // 635
)

// Inches returns a Twip value for the given number of inches.
func Inches(n float64) Twip { return Twip(round64(n * twipsPerInch)) }

// Cm returns a Twip value for the given number of centimetres.
// Computed from twipsPerInch / 2.54 to stay consistent with Inches.
func Cm(n float64) Twip { return Twip(round64(n * twipsPerInch / 2.54)) }

// Mm returns a Twip value for the given number of millimetres.
// Computed from twipsPerInch / 25.4 to stay consistent with Inches.
func Mm(n float64) Twip { return Twip(round64(n * twipsPerInch / 25.4)) }

// Pt returns a Twip value for the given number of typographical points.
func Pt(n float64) Twip { return Twip(round64(n * twipsPerPt)) }

// Px returns a Twip value for the given number of CSS pixels (at 96 dpi).
func Px(n float64) Twip { return Twip(round64(n * twipsPerPx)) }

// Percent returns a FiftiethPercent value for the given percentage (0–100).
func Percent(pct float64) FiftiethPercent { return FiftiethPercent(round32(pct * 50)) }

// EMUInches returns an EMU value for the given number of inches.
func EMUInches(n float64) EMU { return EMU(round64(n * emuPerInch)) }

// round64 rounds v to the nearest integer, halves away from zero, and
// saturates at the int64 range (NaN gives 0). A plain conversion truncates
// (Mm(1) would be 56, not 57) and is undefined out of range.
func round64(v float64) int64 {
	switch {
	case math.IsNaN(v):
		return 0
	case v >= math.MaxInt64:
		return math.MaxInt64
	case v <= math.MinInt64:
		return math.MinInt64
	}
	return int64(math.Round(v))
}

// round32 is round64 for the int32-based unit types.
func round32(v float64) int32 {
	switch {
	case math.IsNaN(v):
		return 0
	case v >= math.MaxInt32:
		return math.MaxInt32
	case v <= math.MinInt32:
		return math.MinInt32
	}
	return int32(math.Round(v))
}

// ---- LineSpacing240 helpers -------------------------------------------------

// SingleLine returns 240 — single-line spacing for use with SetLineSpacingAuto.
func SingleLine() LineSpacing240 { return 240 }

// OneAndAHalfLine returns 360 — 1.5-line spacing for use with SetLineSpacingAuto.
func OneAndAHalfLine() LineSpacing240 { return 360 }

// DoubleLine returns 480 — double-line spacing for use with SetLineSpacingAuto.
func DoubleLine() LineSpacing240 { return 480 }

// MultipleLine converts a multiplier to LineSpacing240 (e.g. MultipleLine(1.15) → 276).
func MultipleLine(n float64) LineSpacing240 { return LineSpacing240(round32(n * 240)) }

// ---- Conversions ------------------------------------------------------------

// EMU converts a Twip to EMU.
func (t Twip) EMU() EMU { return EMU(t) * emuPerTwip }

// Twip converts an EMU to Twip.
func (e EMU) Twip() Twip { return Twip(e / emuPerTwip) }

// Pt converts a HalfPoint to floating-point typographical points.
func (h HalfPoint) Pt() float64 { return float64(h) / 2 }

// HalfPoints converts a floating-point point size to HalfPoint.
func HalfPoints(pt float64) HalfPoint { return HalfPoint(round32(pt * 2)) }

// Pt converts an EighthPoint to floating-point points.
func (ep EighthPoint) Pt() float64 { return float64(ep) / 8 }
