package parts

import (
	"bytes"
	"encoding/xml"
	"errors"
	"math"
	"strconv"
	"strings"
)

// ErrNotSVG reports data whose root element is not an SVG svg element.
var ErrNotSVG = errors.New("parts: not an SVG document")

// svgNS is the SVG namespace.
const svgNS = "http://www.w3.org/2000/svg"

// SVGSize returns the natural size of an SVG image in CSS pixels (96 per
// inch): its width and height attributes when both are absolute lengths
// (px, pt, pc, mm, cm, in or no unit), else the width and height of its
// viewBox. ok is false when neither gives a positive size (percentages,
// font-relative units, no attributes). Only the root element is read; it
// must be an svg element, without or in the SVG namespace, else ErrNotSVG.
func SVGSize(data []byte) (w, h float64, ok bool, err error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := dec.Token()
		if err != nil {
			return 0, 0, false, ErrNotSVG
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local != "svg" || (t.Name.Space != "" && t.Name.Space != svgNS) {
				return 0, 0, false, ErrNotSVG
			}
			w, h, ok = svgRootSize(t.Attr)
			return w, h, ok, nil
		case xml.CharData:
			if len(bytes.TrimSpace(t)) != 0 {
				return 0, 0, false, ErrNotSVG
			}
		}
	}
}

func svgRootSize(attrs []xml.Attr) (w, h float64, ok bool) {
	var ws, hs, vb string
	for _, a := range attrs {
		if a.Name.Space != "" {
			continue
		}
		switch a.Name.Local {
		case "width":
			ws = a.Value
		case "height":
			hs = a.Value
		case "viewBox":
			vb = a.Value
		}
	}
	w, wok := cssLength(ws)
	h, hok := cssLength(hs)
	if wok && hok {
		return w, h, true
	}
	f := strings.FieldsFunc(vb, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' })
	if len(f) == 4 {
		vw, err1 := strconv.ParseFloat(f[2], 64)
		vh, err2 := strconv.ParseFloat(f[3], 64)
		if err1 == nil && err2 == nil && sane(vw) && sane(vh) {
			// One absolute side scales the other by the viewBox ratio.
			switch {
			case wok:
				return w, w * vh / vw, true
			case hok:
				return h * vw / vh, h, true
			}
			return vw, vh, true
		}
	}
	return 0, 0, false
}

// cssPx maps the absolute CSS length units to pixels.
var cssPx = map[string]float64{
	"":   1,
	"px": 1,
	"pt": 96.0 / 72,
	"pc": 16,
	"in": 96,
	"cm": 96 / 2.54,
	"mm": 96 / 25.4,
}

// cssLength reads an absolute CSS length in pixels.
func cssLength(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	i := len(s)
	for i > 0 && (s[i-1] >= 'a' && s[i-1] <= 'z') {
		i--
	}
	scale, known := cssPx[s[i:]]
	if !known {
		return 0, false
	}
	v, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return 0, false
	}
	v *= scale
	return v, sane(v)
}

// sane reports a positive, finite size below a kilometre of pixels.
func sane(v float64) bool {
	return v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v) && v < 4e6
}
