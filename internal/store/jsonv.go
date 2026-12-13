package store

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// jv is a JSON value that keeps the order of an object's keys, so a file baton rewrites keeps the keys it does not
// know (written by the retired bash task, or by a newer baton) where they were. Scalars keep their literal (canonical for
// strings: what jq and Python write).
type jv struct {
	kind  byte // 'o' object, 'a' array, 's' scalar
	keys  []string
	vals  []*jv
	raw   string          // a scalar's literal
	known map[string]bool // object built by baton: the keys it owns (one missing from it was deleted)
	soft  map[string]bool // keys added to an existing object only when not zero (or forced)
}

func scalar(raw string) *jv { return &jv{kind: 's', raw: raw} }

var jnull = scalar("null")

func jstr(s string) *jv { return scalar(quote(s)) }

func jint(n int64) *jv { return scalar(strconv.FormatInt(n, 10)) }

func jbool(b bool) *jv { return scalar(strconv.FormatBool(b)) }

func jstrOrNull(s string) *jv {
	if s == "" {
		return jnull
	}
	return jstr(s)
}

func jstrs(ss []string) *jv {
	a := &jv{kind: 'a'}
	for _, s := range ss {
		a.vals = append(a.vals, jstr(s))
	}
	return a
}

// object starts an object baton owns: every key named here is known, set or not.
func object(known ...string) *jv {
	o := &jv{kind: 'o', known: map[string]bool{}}
	for _, k := range known {
		o.known[k] = true
	}
	return o
}

func (v *jv) set(k string, x *jv) *jv {
	for i, key := range v.keys {
		if key == k {
			v.vals[i] = x
			return v
		}
	}
	v.keys, v.vals = append(v.keys, k), append(v.vals, x)
	if v.known != nil {
		v.known[k] = true
	}
	return v
}

// opt sets a key that an existing object gets only when its value is not zero (a field older files lack).
func (v *jv) opt(k string, x *jv) *jv {
	if v.soft == nil {
		v.soft = map[string]bool{}
	}
	v.soft[k] = true
	return v.set(k, x)
}

func (v *jv) get(k string) *jv {
	if v == nil || v.kind != 'o' {
		return nil
	}
	for i, key := range v.keys {
		if key == k {
			return v.vals[i]
		}
	}
	return nil
}

func (v *jv) zero() bool {
	switch v.kind {
	case 'o', 'a':
		return len(v.vals) == 0
	}
	return v.raw == "null" || v.raw == `""` || v.raw == "false" || v.raw == "0"
}

// parse reads one JSON document.
func parse(b []byte) (*jv, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	v, err := parseValue(d)
	if err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing data after the JSON value")
	}
	return v, nil
}

func parseValue(d *json.Decoder) (*jv, error) {
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch x := t.(type) {
	case json.Delim:
		switch x {
		case '{':
			o := &jv{kind: 'o'}
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return nil, err
				}
				val, err := parseValue(d)
				if err != nil {
					return nil, err
				}
				o.keys, o.vals = append(o.keys, k.(string)), append(o.vals, val)
			}
			_, err := d.Token()
			return o, err
		case '[':
			a := &jv{kind: 'a'}
			for d.More() {
				val, err := parseValue(d)
				if err != nil {
					return nil, err
				}
				a.vals = append(a.vals, val)
			}
			_, err := d.Token()
			return a, err
		}
		return nil, fmt.Errorf("unexpected %v", x)
	case string:
		return jstr(x), nil
	case json.Number:
		return scalar(x.String()), nil
	case bool:
		return jbool(x), nil
	case nil:
		return jnull, nil
	}
	return nil, fmt.Errorf("unexpected token %v", t)
}

// quote writes a string the way jq and Python's json (ensure_ascii=False) do: UTF-8 as is, only the quote, the
// backslash and control characters escaped.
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
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// indent is the file format: jq's default output and Python's json.dump(indent=2), with a final newline.
func (v *jv) indent() []byte {
	var b strings.Builder
	v.write(&b, 0)
	b.WriteByte('\n')
	return []byte(b.String())
}

func (v *jv) write(b *strings.Builder, depth int) {
	pad := func(n int) { b.WriteString(strings.Repeat("  ", n)) }
	switch v.kind {
	case 's':
		b.WriteString(v.raw)
	case 'o', 'a':
		open, end := "{", "}"
		if v.kind == 'a' {
			open, end = "[", "]"
		}
		if len(v.vals) == 0 {
			b.WriteString(open + end)
			return
		}
		b.WriteString(open + "\n")
		for i, x := range v.vals {
			pad(depth + 1)
			if v.kind == 'o' {
				b.WriteString(quote(v.keys[i]) + ": ")
			}
			x.write(b, depth+1)
			if i < len(v.vals)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		pad(depth)
		b.WriteString(end)
	}
}

// compact is Python's json.dumps default: one line, ", " and ": " separators.
func (v *jv) compact() string {
	switch v.kind {
	case 'o':
		parts := make([]string, len(v.vals))
		for i, x := range v.vals {
			parts[i] = quote(v.keys[i]) + ": " + x.compact()
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case 'a':
		parts := make([]string, len(v.vals))
		for i, x := range v.vals {
			parts[i] = x.compact()
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return v.raw
}

// merge lays what baton wrote (nw) over what was on disk (old): an object keeps old's key order and the keys baton
// does not own; a key nw owns but left out is deleted; a key new to the object is added at the end, unless it was
// set with opt and is zero (force names the top-level keys a transition writes even then, as the bash filters do). Array
// elements pair up by "id" when they have one, else by position.
func merge(old, nw *jv, force map[string]bool) *jv {
	if old == nil || old.kind != nw.kind || nw.kind == 's' {
		return nw
	}
	if nw.kind == 'a' {
		out := &jv{kind: 'a'}
		byID := map[string]*jv{}
		for _, o := range old.vals {
			if id := o.get("id"); id != nil && id.kind == 's' {
				byID[id.raw] = o
			}
		}
		for i, x := range nw.vals {
			var o *jv
			if id := x.get("id"); id != nil && id.kind == 's' {
				o = byID[id.raw]
			} else if i < len(old.vals) && old.vals[i].get("id") == nil {
				o = old.vals[i]
			}
			out.vals = append(out.vals, merge(o, x, nil))
		}
		return out
	}
	out := &jv{kind: 'o'}
	for i, k := range old.keys {
		if x := nw.get(k); x != nil {
			out.keys, out.vals = append(out.keys, k), append(out.vals, merge(old.vals[i], x, nil))
		} else if !nw.known[k] {
			out.keys, out.vals = append(out.keys, k), append(out.vals, old.vals[i])
		}
	}
	for i, k := range nw.keys {
		if old.get(k) == nil && (!nw.soft[k] || force[k] || !nw.vals[i].zero()) {
			out.keys, out.vals = append(out.keys, k), append(out.vals, nw.vals[i])
		}
	}
	return out
}
