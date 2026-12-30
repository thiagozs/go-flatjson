package flatjson

import (
	"bytes"
	"encoding"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"
)

// packStructs encodes a collection of structs with a single encoding/json call
// and locates each cell in its output, avoiding a map per record. The result is
// identical to packRecords. It returns false for empty collections, custom
// marshalers and anything that would fail, leaving those to packRecords.
func (c config) packStructs(rv reflect.Value, t reflect.Type, fields []string) ([]byte, bool) {
	n := rv.Len()
	p := reflect.PointerTo(t)
	if n == 0 || p.Implements(reflect.TypeFor[json.Marshaler]()) || p.Implements(reflect.TypeFor[encoding.TextMarshaler]()) {
		return nil, false
	}
	// Elements of a non-addressable array do not use pointer receiver methods.
	if rv.Kind() == reflect.Array && !rv.CanAddr() {
		return nil, false
	}
	cols := fields
	if c.columns != nil {
		cols = c.columns
	} else if c.sorted {
		cols = slices.Clone(cols)
		slices.Sort(cols)
	}
	w := len(cols)
	if w == 0 || checkCols(cols, c.cols) != nil || n > int(^uint(0)>>1)/w || over(n*w, c.size) {
		return nil, false
	}
	// position maps each encoded field name to its column, or -1 if unselected.
	position := make(map[string]int, len(fields))
	for _, k := range fields {
		name, err := c.quote(k)
		if err != nil {
			return nil, false
		}
		position[name] = -1
	}
	names := make([]string, w)
	for i, k := range cols {
		var err error
		if names[i], err = c.quote(k); err != nil {
			return nil, false
		}
		if _, ok := position[names[i]]; ok {
			position[names[i]] = i
		}
	}
	// A named slice type may have its own MarshalJSON, so drop the name.
	data, err := c.json(rv.Slice(0, n).Convert(reflect.SliceOf(rv.Type().Elem())).Interface())
	if err != nil || !utf8.Valid(data) || len(data) < 2 || data[0] != '[' {
		return nil, false
	}
	cells := make([]raw, n*w)
	var bits []string
	mask := make([]byte, w)
	pos := 1
	for i := range n {
		if pos >= len(data) || data[pos] != '{' {
			return nil, false
		}
		pos++
		row := cells[i*w : (i+1)*w]
		next := 0
		for pos < len(data) && data[pos] != '}' {
			k := pos + valueEnd(data[pos:])
			if k >= len(data) || data[k] != ':' {
				return nil, false
			}
			key := data[pos:k]
			j := next
			// Fields usually arrive in column order.
			if j >= w || names[j] != string(key) {
				var ok bool
				if j, ok = position[string(key)]; !ok {
					return nil, false
				}
			}
			pos = k + 1 + valueEnd(data[k+1:])
			if pos >= len(data) {
				return nil, false
			}
			if j >= 0 {
				if row[j] != nil {
					return nil, false
				}
				row[j] = data[k+1 : pos]
				next = j + 1
			} else if c.unknown {
				return nil, false
			}
			if data[pos] == ',' {
				pos++
			}
		}
		pos += 2 // Skip the closing brace and the following comma or bracket.
		for j, v := range row {
			missing := v == nil
			if missing {
				if c.missing == MissingError {
					return nil, false
				}
				row[j] = raw("null")
			}
			if c.noNull && (missing || string(v) == "null") {
				return nil, false
			}
			if missing {
				mask[j] = '0'
			} else {
				mask[j] = '1'
			}
		}
		if c.missing == MissingPresence {
			bits = append(bits, string(mask))
		}
	}
	env := c.header(cols)
	env.Presence = bits
	head, err := c.json(env)
	if err != nil {
		return nil, false
	}
	out := c.appendLines(head, cells, n, w, len(data))
	if c.bounds(out) != nil {
		return nil, false
	}
	return out, true
}

// quote encodes a property name. Plain names skip encoding/json because a run
// of tiny encodes makes it discard the large buffer it reuses between calls.
func (c config) quote(s string) (string, error) {
	for i := range len(s) {
		if b := s[i]; b < ' ' || b > '~' || strings.IndexByte(`"\\<>&`, b) >= 0 {
			encoded, err := c.json(s)
			return string(encoded), err
		}
	}
	return `"` + s + `"`, nil
}

// appendLines adds the lines property to an encoded header. Cells are stored in
// row order and are already compact and escaped.
func (c config) appendLines(head []byte, cells []raw, n, w, size int) []byte {
	var out bytes.Buffer
	out.Grow(len(head) + size)
	out.Write(head[:len(head)-1])
	out.WriteString(`,"lines":[`)
	outer, inner := 1, n*w
	switch c.mode {
	case ModeRow:
		outer, inner = n, w
	case ModeColumn:
		outer, inner = w, n
	}
	for i := range outer {
		if i > 0 {
			out.WriteByte(',')
		}
		if c.mode != ModeFlat {
			out.WriteByte('[')
		}
		for j := range inner {
			if j > 0 {
				out.WriteByte(',')
			}
			index := j
			switch c.mode {
			case ModeRow:
				index = i*w + j
			case ModeColumn:
				index = j*w + i
			}
			out.Write(cells[index])
		}
		if c.mode != ModeFlat {
			out.WriteByte(']')
		}
	}
	out.WriteString("]}")
	return out.Bytes()
}

// valueEnd returns the length of the value that starts compact, valid JSON.
func valueEnd(b []byte) int {
	depth := 0
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case '"':
			for i++; i < len(b) && b[i] != '"'; i++ {
				if b[i] == '\\' {
					i++
				}
			}
		case '[', '{':
			depth++
		case ']', '}':
			if depth == 0 {
				return i
			}
			depth--
		case ',', ':':
			if depth == 0 {
				return i
			}
		}
	}
	return len(b)
}
