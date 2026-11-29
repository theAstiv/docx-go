package template

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Formatter transforms a value in a tag's pipe: {{total | number 2}} calls
// the "number" formatter with the value of total and args [2]. Arguments
// are strings or float64s. The result is written as text, or passed to the
// next formatter.
type Formatter func(v any, args []any) (any, error)

// builtin is a built-in formatter with its argument check, which runs on
// every tag that uses it whether or not the tag is rendered, so a wrong
// argument is a template error, not a data error.
type builtin struct {
	fn Formatter
	// args returns a non-empty detail when the arguments are invalid.
	args func(args []any) string
}

// defaultName is the formatter that also accepts a missing value.
const defaultName = "default"

var builtins = map[string]builtin{
	"upper":     {fn: textFormatter(strings.ToUpper), args: argsNone("upper")},
	"lower":     {fn: textFormatter(strings.ToLower), args: argsNone("lower")},
	defaultName: {fn: formatDefault, args: argsDefault},
	"number":    {fn: formatNumber, args: argsNumber},
	"currency":  {fn: formatCurrency, args: argsCurrency},
	"date":      {fn: formatDate, args: argsDate},
}

// formatterSet resolves formatter names for one Execute: Options.Funcs
// first, then the built-ins.
type formatterSet struct {
	funcs map[string]Formatter
}

// lookup returns the formatter and, for a built-in, its argument check.
func (fs formatterSet) lookup(name string) (Formatter, func([]any) string, bool) {
	if f, ok := fs.funcs[name]; ok && f != nil {
		return f, nil, true
	}
	if b, ok := builtins[name]; ok {
		return b.fn, b.args, true
	}
	return nil, nil, false
}

// callFormatter calls f, turning a panic in a caller's formatter into an
// error so Execute stays atomic and reports it like any other failure.
func callFormatter(f Formatter, v any, args []any) (out any, err error) {
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("panic: %v", r)
		}
	}()
	return f(v, args)
}

// errDefaultOverride is returned by Execute when Options.Funcs replaces
// "default", whose missing-key handling lives in the engine.
var errDefaultOverride = errors.New(`template: Options.Funcs cannot replace the built-in "default" formatter`)

// --- argument checks -------------------------------------------------------

func argsNone(name string) func([]any) string {
	return func(args []any) string {
		if len(args) != 0 {
			return name + " takes no arguments"
		}
		return ""
	}
}

func argsDefault(args []any) string {
	if len(args) != 1 {
		return `default takes one argument: default "text"`
	}
	return ""
}

// argsNumberTail checks "N ["sep" ["dec"]]" starting at args[0].
func argsNumberTail(name string, args []any) string {
	if len(args) < 1 || len(args) > 3 {
		return name + ` takes the number of decimals, then optional "thousands" and "decimal" separators`
	}
	n, ok := args[0].(float64)
	if !ok || n != math.Trunc(n) || n < 0 || n > 20 {
		return name + ": the number of decimals must be a whole number from 0 to 20"
	}
	for _, a := range args[1:] {
		if _, ok := a.(string); !ok {
			return name + ": separators must be quoted strings"
		}
	}
	return ""
}

func argsNumber(args []any) string { return argsNumberTail("number", args) }

func argsCurrency(args []any) string {
	if len(args) == 0 {
		return `currency takes a symbol, then the number of decimals: currency "€" 2`
	}
	if _, ok := args[0].(string); !ok {
		return "currency: the symbol must be a quoted string"
	}
	if len(args) == 1 {
		return "" // two decimals
	}
	return argsNumberTail("currency", args[1:])
}

func argsDate(args []any) string {
	if len(args) != 1 {
		return `date takes one argument, a Go layout: date "2 Jan 2006"`
	}
	if _, ok := args[0].(string); !ok {
		return "date: the layout must be a quoted string"
	}
	return ""
}

// --- formatters --------------------------------------------------------------

func textFormatter(f func(string) string) Formatter {
	return func(v any, _ []any) (any, error) {
		s, ok := format(v)
		if !ok {
			return nil, errors.New("a list or object has no text")
		}
		return f(s), nil
	}
}

// formatDefault replaces null and "" with its argument. A missing value is
// replaced by the engine before formatters run (see engine.value).
func formatDefault(v any, args []any) (any, error) {
	if v == nil {
		return args[0], nil
	}
	if s, ok := v.(string); ok && s == "" {
		return args[0], nil
	}
	return v, nil
}

func formatNumber(v any, args []any) (any, error) {
	neg, digits, err := roundDecimal(v, int(args[0].(float64)))
	if err != nil {
		return nil, err
	}
	s := groupDigits(digits, int(args[0].(float64)), sepArgs(args[1:]))
	if neg {
		s = "-" + s
	}
	return s, nil
}

func formatCurrency(v any, args []any) (any, error) {
	sym := args[0].(string)
	decimals := 2
	var seps []any
	if len(args) > 1 {
		decimals = int(args[1].(float64))
		seps = args[2:]
	}
	neg, digits, err := roundDecimal(v, decimals)
	if err != nil {
		return nil, err
	}
	s := sym + groupDigits(digits, decimals, sepArgs(seps))
	if neg {
		s = "-" + s
	}
	return s, nil
}

// separators are the thousands and decimal separators of number output.
type separators struct{ thousands, decimal string }

func sepArgs(args []any) separators {
	s := separators{thousands: ",", decimal: "."}
	if len(args) > 0 {
		s.thousands = args[0].(string)
	}
	if len(args) > 1 {
		s.decimal = args[1].(string)
	}
	return s
}

// roundDecimal rounds v to the given number of decimals, half away from
// zero, on its decimal value: a JSON number or numeric string is read
// exactly, and a float64 through its shortest decimal form, so 2.675 rounds
// to 2.68 (the float64 nearest 2.675 is just below it). It returns the sign
// and the digits of |v| * 10^decimals, without a leading zero beyond one;
// neg is false when the rounded value is zero.
//
// It works on the digits of the decimal text, so its cost follows the
// length of the text, not its exponent: 1e-999999 is zero at once, where an
// exact rational would expand 10^999999 (review L3). Rounding half up on
// |v|·10^decimals only needs the first digit after the cut, since the rest
// can only add to a fraction that digit already puts at or above one half.
func roundDecimal(v any, decimals int) (neg bool, digits string, err error) {
	s, err := decimalString(v)
	if err != nil {
		return false, "", err
	}
	neg, all, shift := splitDecimal(s)
	// |v|·10^decimals = all · 10^(shift+decimals); all has no leading zero.
	k := shift + int64(decimals)
	switch {
	case all == "":
		return false, "0", nil
	case k >= 0:
		// decimalString refused anything beyond float64, so this is at most
		// 309 + decimals digits; the check keeps that true for any input.
		if int64(len(all))+k > maxRoundedDigits {
			return false, "", fmt.Errorf("%q is too large", s)
		}
		return neg, all + strings.Repeat("0", int(k)), nil
	case -k > int64(len(all)):
		// Below 0.1 after scaling: rounds to zero.
		return false, "0", nil
	}
	cut := len(all) - int(-k) // 0 <= cut < len(all)
	q := []byte(all[:cut])
	if all[cut] >= '5' {
		q = incrementDigits(q)
	}
	digits = strings.TrimLeft(string(q), "0")
	if digits == "" {
		return false, "0", nil
	}
	return neg, digits, nil
}

// maxRoundedDigits bounds the digits roundDecimal writes. A finite float64
// has at most 309 integer digits and decimals is at most 20.
const maxRoundedDigits = 400

// maxExponent caps the exponent splitDecimal reads. Anything past it is far
// outside float64 for any mantissa decimalString lets through, and keeps the
// arithmetic on it from overflowing.
const maxExponent = 1 << 40

// decimalSyntax reports whether s is a plain decimal number: an optional
// sign, digits with at most one '.', at least one digit, and an optional
// exponent (e or E, optional sign, at least one digit). Hex, inf, nan and
// underscores, which strconv.ParseFloat also accepts, are refused.
//
// The check is ours, not ParseFloat's: Go 1.27's ParseFloat misreads
// mantissas of many thousand digits ("1" + 100,000 zeros + "e-100000" is
// out of range, "0." + 100,000 zeros + "15e100001" is 0), so the result
// would depend on the Go version.
func decimalSyntax(s string) bool {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	nd := 0
	for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
		nd++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
			nd++
		}
	}
	if nd == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		ne := 0
		for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
			ne++
		}
		if ne == 0 {
			return false
		}
	}
	return i == len(s)
}

// inFloat64Range reports whether the decimal number s (decimalSyntax) is
// within float64 range. Only overflow counts: a value too small for
// float64 rounds to zero, as ParseFloat does. ParseFloat sees a short form,
// the first 20 significant digits and the exponent, which every Go version
// reads alike; the truncation can only matter within 10^-19 of the largest
// float64.
func inFloat64Range(s string) bool {
	_, digits, shift := splitDecimal(s)
	if digits == "" {
		return true
	}
	keep := min(len(digits), 20)
	short := digits[:keep] + "e" + strconv.FormatInt(shift+int64(len(digits)-keep), 10)
	_, err := strconv.ParseFloat(short, 64)
	return err == nil
}

// splitDecimal splits a decimal number that decimalSyntax accepted into
// its sign, its significant digits (no leading zeros; "" for zero) and
// the power of ten they are scaled by: |v| = digits · 10^shift.
func splitDecimal(s string) (neg bool, digits string, shift int64) {
	if s != "" && (s[0] == '-' || s[0] == '+') {
		neg = s[0] == '-'
		s = s[1:]
	}
	mant, exp, _ := strings.Cut(strings.ToLower(s), "e")
	intPart, frac, _ := strings.Cut(mant, ".")
	digits = strings.TrimLeft(intPart+frac, "0")
	if digits == "" {
		return neg, "", 0
	}
	var e int64
	expNeg := false
	if exp != "" && (exp[0] == '-' || exp[0] == '+') {
		expNeg = exp[0] == '-'
		exp = exp[1:]
	}
	for i := 0; i < len(exp); i++ {
		if e < maxExponent {
			e = e*10 + int64(exp[i]-'0')
		}
	}
	if expNeg {
		e = -e
	}
	return neg, digits, e - int64(len(frac))
}

// incrementDigits adds one to a decimal digit string.
func incrementDigits(q []byte) []byte {
	for i := len(q) - 1; i >= 0; i-- {
		if q[i] < '9' {
			q[i]++
			return q
		}
		q[i] = '0'
	}
	return append([]byte{'1'}, q...)
}

// errNoValue is what number, currency and date return for null or "". A
// default anywhere later in the pipe absorbs it (engine.resolve).
var errNoValue = errors.New(`no value; add a default to the pipe, e.g. | default "—"`)

// decimalString returns v's decimal text.
func decimalString(v any) (string, error) {
	if isEmptyValue(v) {
		return "", errNoValue
	}
	switch x := v.(type) {
	case json.Number:
		// Same checks as a string: json.Number is not validated on decode
		// unless the decoder saw it, and 1e100000 would expand to 100k digits.
		return decimalString(x.String())
	case string:
		s := strings.TrimSpace(x)
		if !decimalSyntax(s) || !inFloat64Range(s) {
			return "", fmt.Errorf("%q is not a number", x)
		}
		return s, nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return "", fmt.Errorf("%v is not a finite number", x)
		}
		return strconv.FormatFloat(x, 'g', -1, 64), nil
	case float32:
		if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
			return "", fmt.Errorf("%v is not a finite number", x)
		}
		return strconv.FormatFloat(float64(x), 'g', -1, 32), nil
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(x), nil
	}
	return "", fmt.Errorf("a %T is not a number", v)
}

// groupDigits formats the digits of |v|·10^decimals with separators.
func groupDigits(digits string, decimals int, sep separators) string {
	if len(digits) <= decimals {
		digits = strings.Repeat("0", decimals-len(digits)+1) + digits
	}
	intPart, frac := digits[:len(digits)-decimals], digits[len(digits)-decimals:]
	var sb strings.Builder
	for i, c := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			sb.WriteString(sep.thousands)
		}
		sb.WriteRune(c)
	}
	if decimals > 0 {
		sb.WriteString(sep.decimal)
		sb.WriteString(frac)
	}
	return sb.String()
}

// dateLayouts are the input forms date accepts, after normalizeDate. Go's
// parser also takes fractional seconds after the seconds of each layout.
var dateLayouts = []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02"}

// normalizeDate rewrites the RFC 3339 variants Go's layouts don't take into
// the form they do: a space or a lowercase "t" between date and time
// (RFC 3339 §5.6 allows both) becomes "T", and a final lowercase "z"
// becomes "Z".
func normalizeDate(s string) string {
	if len(s) > 10 && (s[10] == ' ' || s[10] == 't') {
		s = s[:10] + "T" + s[11:]
	}
	if strings.HasSuffix(s, "z") {
		s = s[:len(s)-1] + "Z"
	}
	return s
}

func formatDate(v any, args []any) (any, error) {
	layout := args[0].(string)
	if isEmptyValue(v) {
		return nil, errNoValue
	}
	switch x := v.(type) {
	case time.Time:
		return x.Format(layout), nil
	case *time.Time:
		if x == nil {
			return formatDate(nil, args) // as a null value
		}
		return x.Format(layout), nil
	case string:
		s := normalizeDate(strings.TrimSpace(x))
		for _, in := range dateLayouts {
			if t, err := time.Parse(in, s); err == nil {
				return t.Format(layout), nil
			}
		}
		return nil, fmt.Errorf("%q is not an RFC 3339 date or time (2006-01-02, 2006-01-02T15:04:05 or 2006-01-02T15:04:05Z07:00; a space for T, lowercase t and z, and fractional seconds are accepted)", x)
	}
	return nil, fmt.Errorf("a %T is not a date; pass an RFC 3339 string or a time.Time", v)
}
