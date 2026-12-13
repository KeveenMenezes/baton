package stats

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The values stats.py prints are Python's: an int stays an int, a float prints as repr() (7.0, 0.8), json.dump
// writes them with indent=1 and ensure_ascii. These types keep that apart, and the key order of each dict.

// kv is one key of an ordered object.
type kv struct {
	k string
	v any
}

// obj is a Python dict: keys in insertion order.
type obj []kv

// pyFloat is a Python float (repr), as opposed to an int.
type pyFloat float64

// pyNum is a number read from JSON as written: an int when it has no fraction or exponent.
type pyNum json.Number

// repr is Python's repr() of a float.
func repr(f float64) string {
	switch {
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case math.IsNaN(f):
		return "NaN"
	}
	a := math.Abs(f)
	if a != 0 && (a < 1e-4 || a >= 1e16) {
		return strconv.FormatFloat(f, 'e', -1, 64) // 1e-05, 1e+16, as Python
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.ContainsAny(s, ".") {
		s += ".0"
	}
	return s
}

// round is Python's round(x, n) of a float: the exact binary value rounded to n decimals, ties to even.
func round(x float64, n int) float64 {
	f, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', n, 64), 64)
	return f
}

// str is Python's str() of a value printed in the text (an f-string field without a format).
func str(v any) string {
	switch x := v.(type) {
	case pyFloat:
		return repr(float64(x))
	case pyNum:
		return numText(x)
	case nil:
		return "None"
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	default:
		return fmt.Sprint(x)
	}
}

func numText(n pyNum) string {
	s := string(n)
	if strings.ContainsAny(s, ".eE") {
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return repr(f)
		}
	}
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return strconv.FormatInt(i, 10)
	}
	return s
}

// dump is json.dump(v, indent=1) (ensure_ascii, separators ", " and ": ").
func dump(v any) string {
	var b strings.Builder
	write(&b, v, 0)
	return b.String()
}

func write(b *strings.Builder, v any, depth int) {
	nl := func(d int) {
		b.WriteByte('\n')
		b.WriteString(strings.Repeat(" ", d))
	}
	switch x := v.(type) {
	case obj:
		if len(x) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteByte('{')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			nl(depth + 1)
			b.WriteString(quote(e.k))
			b.WriteString(": ")
			write(b, e.v, depth+1)
		}
		nl(depth)
		b.WriteByte('}')
	case []any:
		if len(x) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			nl(depth + 1)
			write(b, e, depth+1)
		}
		nl(depth)
		b.WriteByte(']')
	case string:
		b.WriteString(quote(x))
	case nil:
		b.WriteString("null")
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case int:
		b.WriteString(strconv.Itoa(x))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case pyFloat:
		b.WriteString(repr(float64(x)))
	case pyNum:
		b.WriteString(numText(x))
	default:
		panic(fmt.Sprintf("stats: dump %T", v))
	}
}

// quote is Python's json string with ensure_ascii: anything outside space..~ escaped, \uXXXX lower-case, astral
// characters as surrogate pairs.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			switch {
			case r >= ' ' && r <= '~':
				b.WriteRune(r)
			case r > 0xffff:
				r -= 0x10000
				fmt.Fprintf(&b, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
			default:
				fmt.Fprintf(&b, `\u%04x`, r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

type jsonNumber = json.Number

func itoa(n int) string { return strconv.Itoa(n) }
