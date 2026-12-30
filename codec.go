package flatjson

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"unicode/utf8"
)

type raw = json.RawMessage
type record = map[string]raw

// trim removes JSON whitespace and returns nil when nothing remains.
func trim(b []byte) []byte {
	for len(b) > 0 && space(b[0]) {
		b = b[1:]
	}
	for len(b) > 0 && space(b[len(b)-1]) {
		b = b[:len(b)-1]
	}
	if len(b) == 0 {
		return nil
	}
	return b
}
func space(c byte) bool { return c == ' ' || c == '\n' || c == '\r' || c == '\t' }

// end returns the end of one value in already validated JSON.
func end(b []byte) int {
	depth := 0
	quoted := false
	for i := 0; i < len(b); i++ {
		ch := b[i]
		if quoted {
			if ch == '\\' {
				i++
			} else if ch == '"' {
				quoted = false
			}
			continue
		}
		switch ch {
		case '"':
			quoted = true
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		case ',', ':':
			if depth == 0 {
				return i
			}
		}
	}
	return len(b)
}
func split(b []byte) ([]raw, error) { return splitInto(nil, b) }

// maxPrealloc bounds the capacity reserved from estimates about untrusted input.
const maxPrealloc = 1 << 16

// splitInto appends the elements of an array to out, reusing its capacity.
func splitInto(out []raw, b []byte) ([]raw, error) {
	b = trim(b)
	if len(b) < 2 || b[0] != '[' {
		return nil, fail("expected array")
	}
	b = trim(b[1 : len(b)-1])
	if out == nil && len(b) > 0 {
		// Commas inside strings or nested values only make this an overestimate.
		out = make([]raw, 0, min(bytes.Count(b, []byte{','})+1, maxPrealloc))
	}
	for len(b) > 0 {
		i := end(b)
		out = append(out, trim(b[:i]))
		if i == len(b) {
			break
		}
		b = trim(b[i+1:])
	}
	return out, nil
}
func object(b []byte, strict bool) (record, []string, error) {
	if !json.Valid(b) || !utf8.Valid(b) {
		return nil, nil, fail("invalid JSON")
	}
	return parseObject(trim(b), strict)
}
func parseObject(b []byte, strict bool) (record, []string, error) {
	if len(b) < 2 || b[0] != '{' {
		return nil, nil, fail("expected JSON object")
	}
	b = trim(b[1 : len(b)-1])
	m := record{}
	keys := []string{}
	for len(b) > 0 {
		i := end(b)
		var k string
		key := trim(b[:i])
		if len(key) >= 2 && !bytes.ContainsRune(key, '\\') {
			k = string(key[1 : len(key)-1])
		} else if err := json.Unmarshal(key, &k); err != nil || i == len(b) {
			return nil, nil, fail("invalid key")
		}
		if _, ok := m[k]; ok {
			if strict {
				return nil, nil, fail("duplicate property %q", k)
			}
		} else {
			keys = append(keys, k)
		}
		b = trim(b[i+1:])
		i = end(b)
		m[k] = trim(b[:i])
		if i == len(b) {
			break
		}
		b = trim(b[i+1:])
	}
	return m, keys, nil
}
func (c config) bounds(b []byte) error {
	if over(len(b), c.size) {
		return fail("payload too large")
	}
	if c.depth > 0 {
		d := 0
		q := false
		for i := 0; i < len(b); i++ {
			ch := b[i]
			if q {
				if ch == '\\' {
					i++
				} else if ch == '"' {
					q = false
				}
				continue
			}
			switch ch {
			case '"':
				q = true
			case '[', '{':
				d++
				if d > c.depth {
					return fail("depth limit exceeded")
				}
			case ']', '}':
				d--
			}
		}
	}
	return nil
}
func (c config) json(v any) ([]byte, error) {
	if !c.noHTML {
		return json.Marshal(v)
	}
	var buf bytes.Buffer
	e := json.NewEncoder(&buf)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return trim(buf.Bytes()), nil
}
func (c config) decode(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewBuffer(b))
	if !c.floats {
		d.UseNumber()
	}
	if c.unknown {
		d.DisallowUnknownFields()
	}
	return d.Decode(v)
}
func Marshal(v any) ([]byte, error) { return MarshalWithOptions(v) }
func MarshalIndent(v any, prefix, indent string) ([]byte, error) {
	b, e := Marshal(v)
	if e != nil {
		return nil, e
	}
	var out bytes.Buffer
	e = json.Indent(&out, b, prefix, indent)
	return out.Bytes(), e
}
func Encode[T any](values []T, opts ...Option) ([]byte, error) {
	return MarshalWithOptions(values, opts...)
}
func Decode[T any](data []byte, opts ...Option) ([]T, error) {
	var v []T
	err := UnmarshalWithOptions(data, &v, opts...)
	return v, err
}
func MarshalWithOptions(v any, opts ...Option) ([]byte, error) {
	c, e := settings(opts)
	if e != nil {
		return nil, e
	}
	rv := reflect.ValueOf(v)
	for seen := map[reflect.Type]bool{}; rv.Kind() == reflect.Pointer; {
		if seen[rv.Type()] {
			return nil, fail("recursive pointer")
		}
		seen[rv.Type()] = true
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, fail("expected slice or array, got %T", v)
	}
	if over(rv.Len(), c.records) {
		return nil, fail("too many records")
	}
	t := rv.Type().Elem()
	var cols []string
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() == reflect.Map && t.Key().Kind() != reflect.String {
		return nil, fail("expected string map keys")
	}
	if t.Kind() == reflect.Struct && !reflect.PointerTo(t).Implements(reflect.TypeFor[json.Marshaler]()) {
		s, err := SchemaFromType(t)
		if err != nil {
			return nil, err
		}
		cols = s.Columns
	}
	if t.Kind() == reflect.Struct && cols != nil {
		if b, ok := c.packStructs(rv, t, cols); ok {
			return b, nil
		}
	}
	return c.packRecords(rv, cols)
}

// packRecords encodes one record at a time. It handles every input and reports
// the errors for the ones packStructs declines.
func (c config) packRecords(rv reflect.Value, cols []string) ([]byte, error) {
	return c.pack(rv.Len(), cols, func(i int) (record, []string, error) {
		x := rv.Index(i)
		if x.CanAddr() && x.Kind() == reflect.Struct {
			x = x.Addr()
		}
		b, err := c.json(x.Interface())
		if err != nil {
			return nil, nil, err
		}
		if !utf8.Valid(b) {
			return nil, nil, fail("invalid UTF-8")
		}
		return parseObject(b, c.strict)
	})
}

// Pack converts a JSON array of objects, retaining number lexemes.
func Pack(data []byte, opts ...Option) ([]byte, error) {
	c, e := settings(opts)
	if e != nil {
		return nil, e
	}
	if e = c.bounds(data); e != nil {
		return nil, e
	}
	if !json.Valid(data) || !utf8.Valid(data) {
		return nil, fail("invalid JSON")
	}
	items, e := split(data)
	if e != nil {
		return nil, e
	}
	return c.pack(len(items), nil, func(i int) (record, []string, error) { return parseObject(items[i], c.strict) })
}
func (c config) pack(n int, cols []string, get func(int) (record, []string, error)) ([]byte, error) {
	if over(n, c.records) {
		return nil, fail("too many records")
	}
	fixed := c.columns != nil || cols != nil
	if c.columns != nil {
		cols = c.columns
	}
	rows := make([]record, n)
	seen := map[string]bool{}
	for i := range n {
		m, keys, e := get(i)
		if e != nil {
			return nil, fail("record %d: %w", i, e)
		}
		rows[i] = m
		if !fixed {
			if i > 0 && !c.union && len(m) != len(cols) {
				return nil, fail("record %d: heterogeneous fields", i)
			}
			for _, k := range keys {
				if !seen[k] {
					if i > 0 && !c.union {
						return nil, fail("record %d: unexpected field %q", i, k)
					}
					seen[k] = true
					cols = append(cols, k)
				}
			}
		}
	}
	if cols == nil {
		cols = []string{}
	}
	if c.sorted && c.columns == nil {
		slices.Sort(cols)
	}
	if e := checkCols(cols, c.cols); e != nil {
		return nil, e
	}
	if n > 0 && len(cols) == 0 {
		return nil, fail("zero-width records")
	}
	env := c.header(cols)
	// Even the smallest cell occupies at least one byte. Bound sparse expansion before allocation.
	if n > 0 && len(cols) > int(^uint(0)>>1)/n || over(n*len(cols), c.size) {
		return nil, fail("too many cells")
	}
	var lines []raw
	var vectors [][]raw
	switch c.mode {
	case ModeFlat:
		lines = make([]raw, 0, n*len(cols))
	case ModeRow:
		vectors = make([][]raw, n)
	case ModeColumn:
		vectors = make([][]raw, len(cols))
		for i := range vectors {
			vectors[i] = make([]raw, n)
		}
	}
	var bits []string
	for i, m := range rows {
		row, mask, e := c.row(m, cols)
		if e != nil {
			return nil, fail("record %d: %w", i, e)
		}
		if mask != "" {
			bits = append(bits, mask)
		}
		switch c.mode {
		case ModeRow:
			vectors[i] = row
		case ModeColumn:
			for j, v := range row {
				vectors[j][i] = v
			}
		default:
			lines = append(lines, row...)
		}
	}
	if c.mode == ModeFlat {
		env.Lines = lines
	} else {
		env.Lines = vectors
	}
	if len(bits) > 0 {
		env.Presence = bits
	}
	return c.output(env)
}

type envelope struct {
	Version       uint32    `json:"version,omitempty"`
	Mode          Mode      `json:"mode,omitempty"`
	ID            string    `json:"schema,omitempty"`
	SchemaVersion uint32    `json:"schemaVersion,omitempty"`
	Columns       *[]string `json:"columns,omitempty"`
	Presence      []string  `json:"presence,omitempty"`
	Lines         any       `json:"lines,omitempty"`
}

func (c config) header(cols []string) envelope {
	h := envelope{Version: c.version}
	if c.mode != ModeFlat {
		h.Mode = c.mode
	}
	if c.ref != "" {
		h.ID = c.ref
		h.SchemaVersion = c.schema.Version
	} else {
		h.Columns = &cols
	}
	return h
}
func (c config) output(v any) ([]byte, error) {
	b, e := c.json(v)
	if e == nil {
		e = c.bounds(b)
	}
	if e != nil {
		return nil, e
	}
	return b, nil
}
func (c config) row(m record, cols []string) ([]raw, string, error) {
	row := make([]raw, len(cols))
	var mask []byte
	if c.missing == MissingPresence {
		mask = make([]byte, len(cols))
	}
	used := 0
	for i, k := range cols {
		v, ok := m[k]
		if ok {
			used++
		} else if c.missing == MissingError {
			return nil, "", fail("missing %q", k)
		}
		if mask != nil {
			mask[i] = '0'
			if ok {
				mask[i] = '1'
			}
		}
		if c.noNull && (!ok || string(v) == "null") {
			return nil, "", fail("null in %q", k)
		}
		row[i] = v
	}
	if c.unknown && used != len(m) {
		return nil, "", fail("unknown fields")
	}
	return row, string(mask), nil
}
