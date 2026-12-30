package flatjson

import (
	"bytes"
	"encoding/json"
	"slices"
)

func Valid(data []byte) bool     { return Validate(data) == nil }
func Validate(data []byte) error { return ValidateWithOptions(data) }
func ValidateWithOptions(data []byte, opts ...Option) error {
	_, err := read(data, false, opts, nil)
	return err
}
func Unmarshal(data []byte, v any) error { return UnmarshalWithOptions(data, v) }
func UnmarshalWithOptions(data []byte, v any, opts ...Option) error {
	c, e := settings(opts)
	if e != nil {
		return e
	}
	b, e := Unpack(data, opts...)
	if e != nil {
		return e
	}
	return c.decode(b, v)
}
func Unpack(data []byte, opts ...Option) ([]byte, error) { return read(data, true, opts, nil) }
func (c config) resolve(h record) ([]string, Mode, error) {
	if c.strict || c.unknown {
		for k := range h {
			switch k {
			case "mode", "columns", "schema", "version", "schemaVersion", "presence", "lines":
			default:
				return nil, "", fail("unknown property %q", k)
			}
		}
	}
	m := ModeFlat
	if v := h["mode"]; v != nil && (string(v) == "null" || json.Unmarshal(v, &m) != nil || !validMode(m)) {
		return nil, "", fail("invalid mode")
	}
	if v := h["version"]; v != nil && string(v) != "1" {
		return nil, "", fail("unsupported version")
	}
	var cols []string
	if v := h["schema"]; v != nil {
		var id string
		if c.registry == nil || json.Unmarshal(v, &id) != nil || id == "" || c.ref != "" && id != c.ref || h["columns"] != nil {
			return nil, "", fail("invalid or disabled schema reference")
		}
		s, ok := c.registry.Lookup(id)
		var ver uint32
		if b := h["schemaVersion"]; b != nil && (string(b) == "null" || json.Unmarshal(b, &ver) != nil) {
			return nil, "", fail("invalid schema version")
		}
		if !ok || s.Version != ver {
			return nil, "", fail("unknown schema or version mismatch")
		}
		cols = s.Columns
	} else if h["schemaVersion"] != nil || json.Unmarshal(h["columns"], &cols) != nil || cols == nil {
		return nil, "", fail("expected columns")
	}
	if c.columns != nil && !slices.Equal(cols, c.columns) {
		return nil, "", fail("schema mismatch")
	}
	return cols, m, checkCols(cols, c.cols)
}

// Info describes a validated envelope without expanding its records.
type Info struct {
	Mode    Mode     `json:"mode"`
	Records int      `json:"records"`
	Columns []string `json:"columns"`
}

func Inspect(data []byte, opts ...Option) (Info, error) {
	var info Info
	_, err := read(data, false, opts, &info)
	return info, err
}
func read(data []byte, emit bool, opts []Option, info *Info) ([]byte, error) {
	c, e := settings(opts)
	if e != nil {
		return nil, e
	}
	if e = c.bounds(data); e != nil {
		return nil, e
	}
	h, _, e := object(data, c.strict)
	if e != nil {
		return nil, e
	}
	cols, m, e := c.resolve(h)
	if e != nil {
		return nil, e
	}
	lines, e := split(h["lines"])
	if e != nil {
		return nil, e
	}
	w, n := len(cols), len(lines)
	if w == 0 && n != 0 {
		return nil, fail("zero-width records")
	}
	var vectors [][]raw
	switch m {
	case ModeFlat:
		if w > 0 {
			if n%w != 0 {
				return nil, fail("incomplete record")
			}
			n /= w
		}
	case ModeColumn:
		if n != w {
			return nil, fail("column count mismatch")
		}
		vectors = make([][]raw, w)
		for i, v := range lines {
			a, err := split(v)
			if err != nil {
				return nil, err
			}
			if i > 0 && len(a) != n {
				return nil, fail("unequal columns")
			}
			n = len(a)
			vectors[i] = a
		}
	}
	if over(n, c.records) {
		return nil, fail("too many records")
	}
	var masks []string
	if v := h["presence"]; v != nil && (json.Unmarshal(v, &masks) != nil || masks == nil || len(masks) != n) {
		return nil, fail("invalid presence")
	}
	var out []byte
	keys := make([][]byte, w)
	width := 2
	for i, k := range cols {
		keys[i], _ = c.json(k)
		width += len(keys[i]) + 2
	}
	if emit {
		out = append(make([]byte, 0, c.expandedSize(len(h["lines"]), n, width)), '[')
	}
	row := make([]raw, w)
	var parsed []raw
	for i := range n {
		switch m {
		case ModeColumn:
			for j := range w {
				row[j] = vectors[j][i]
			}
		case ModeRow:
			parsed, e = splitInto(parsed[:0], lines[i])
			row = parsed
			if e != nil || len(row) != w {
				return nil, fail("invalid row %d", i)
			}
		default:
			row = lines[i*w : (i+1)*w]
		}
		if masks != nil && len(masks[i]) != w {
			return nil, fail("invalid presence width")
		}
		if emit {
			if i > 0 {
				out = append(out, ',')
			}
			out = append(out, '{')
		}
		first := true
		for j, v := range row {
			if c.noNull && string(v) == "null" {
				return nil, fail("null cell")
			}
			if masks != nil {
				switch masks[i][j] {
				case '0':
					if string(v) != "null" || c.missing == MissingError {
						return nil, fail("invalid missing value")
					}
					continue
				case '1':
				default:
					return nil, fail("invalid presence bit")
				}
			}
			if emit {
				if !first {
					out = append(out, ',')
				}
				first = false
				out = append(out, keys[j]...)
				out = append(out, ':')
				out = append(out, v...)
				if over(len(out), c.size) {
					return nil, fail("expanded payload too large")
				}
			}
		}
		if emit {
			out = append(out, '}')
		}
	}
	if info != nil {
		*info = Info{m, n, cols}
	}
	if !emit {
		return nil, nil
	}
	out = append(out, ']')
	if !c.noHTML && needsHTMLEscape(out) {
		var buf bytes.Buffer
		json.HTMLEscape(&buf, out)
		out = buf.Bytes()
	}
	return out, c.bounds(out)
}

// expandedSize estimates the length of the records rebuilt from an envelope.
func (c config) expandedSize(cells, records, width int) int {
	limit := maxPrealloc * 64
	if c.size > 0 {
		limit = min(limit, c.size)
	}
	if records > (limit-cells)/width {
		return max(limit, 1)
	}
	return max(cells+records*width+1, 1)
}

// needsHTMLEscape reports whether json.HTMLEscape would change b.
func needsHTMLEscape(b []byte) bool {
	return bytes.IndexByte(b, '<') >= 0 || bytes.IndexByte(b, '>') >= 0 || bytes.IndexByte(b, '&') >= 0 ||
		bytes.Contains(b, []byte("\u2028")) || bytes.Contains(b, []byte("\u2029"))
}
