package flatjson

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"unicode/utf8"
)

type Encoder struct {
	w            io.Writer
	opts         []Option
	c            config
	cols         []string
	count, total int
	err          error
}

func NewEncoder(w io.Writer) *Encoder { return NewEncoderWithOptions(w) }
func NewEncoderWithOptions(w io.Writer, opts ...Option) *Encoder {
	return &Encoder{w: w, opts: slices.Clone(opts)}
}
func (e *Encoder) write(b []byte) error {
	if e.err != nil {
		return e.err
	}
	if e.c.size > 0 && len(b) > e.c.size-e.total {
		e.err = fail("payload too large")
		return e.err
	}
	n, err := e.w.Write(b)
	if err == nil && n != len(b) {
		err = io.ErrShortWrite
	}
	e.err = err
	e.total += n
	return err
}
func (e *Encoder) Encode(v any) error {
	if e.cols != nil {
		return fail("stream active")
	}
	b, err := MarshalWithOptions(v, e.opts...)
	if err != nil {
		return err
	}
	e.c = config{}
	return e.write(append(b, '\n'))
}

// Begin starts an envelope with a fixed schema. Call End after the last record.
func (e *Encoder) Begin(s Schema) error {
	if e.cols != nil {
		return fail("stream active")
	}
	c, err := settings(e.opts)
	if err != nil {
		return err
	}
	if err = s.Validate(); err != nil {
		return err
	}
	if c.mode == ModeColumn || c.missing == MissingPresence || over(len(s.Columns), c.cols) || c.columns != nil && !slices.Equal(c.columns, s.Columns) || c.ref != "" && !s.Equal(*c.schema) {
		return fail("unsupported streaming options or schema mismatch")
	}
	b, err := c.json(c.header(s.Columns))
	if err != nil {
		return err
	}
	b = append(b[:len(b)-1], `,"lines":[`...)
	if err = c.bounds(b); err != nil {
		return err
	}
	e.c = c
	e.cols = slices.Clone(s.Columns)
	e.count = 0
	e.total = 0
	return e.write(b)
}
func (e *Encoder) WriteRecord(v any) error { return e.WriteRecordContext(context.Background(), v) }
func (e *Encoder) WriteRecordContext(ctx context.Context, v any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(e.cols) == 0 || over(e.count+1, e.c.records) {
		return fail("no writable schema or record limit reached")
	}
	b, err := e.c.json(v)
	if err != nil {
		return err
	}
	m, _, err := object(b, e.c.strict)
	if err != nil {
		return err
	}
	row, _, err := e.c.row(m, e.cols)
	if err != nil {
		return err
	}
	b, err = e.c.json(row)
	if err != nil {
		return err
	}
	if e.c.mode == ModeFlat {
		b = b[1 : len(b)-1]
	}
	if e.c.depth > 0 {
		if err = e.c.bounds(append([]byte("{["), b...)); err != nil {
			return err
		}
	}
	if e.count > 0 {
		b = append([]byte{','}, b...)
	}
	e.count++
	return e.write(b)
}
func (e *Encoder) End() error {
	if e.cols == nil {
		return fail("no stream active")
	}
	e.cols = nil
	if err := e.write([]byte("]}")); err != nil {
		return err
	}
	e.c = config{}
	return e.write([]byte("\n"))
}

type Decoder struct {
	d     *json.Decoder
	limit *io.LimitedReader
	opts  []Option
	c     config
	err   error
	cols  []string
	count int
	mode  Mode
}

func NewDecoder(r io.Reader) *Decoder { return NewDecoderWithOptions(r) }
func NewDecoderWithOptions(r io.Reader, opts ...Option) *Decoder {
	c, err := settings(opts)
	d := &Decoder{opts: slices.Clone(opts), c: c, err: err}
	if c.size > 0 {
		d.limit = &io.LimitedReader{R: r, N: int64(c.size)}
		r = d.limit
	}
	d.d = json.NewDecoder(r)
	d.d.UseNumber()
	return d
}
func (d *Decoder) start() error {
	if d.err != nil {
		return d.err
	}
	if d.cols != nil {
		return fail("stream active")
	}
	if d.limit != nil {
		n, _ := io.Copy(io.Discard, d.d.Buffered())
		d.limit.N = int64(d.c.size) - n
	}
	return nil
}
func (d *Decoder) Decode(v any) error {
	if err := d.start(); err != nil {
		return err
	}
	var b raw
	if err := d.d.Decode(&b); err != nil {
		return err
	}
	return UnmarshalWithOptions(b, v, d.opts...)
}
func unexpected(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}
func (d *Decoder) expect(ch json.Delim) error {
	t, err := d.d.Token()
	if err != nil {
		return unexpected(err)
	}
	if t != ch {
		return fail("expected %q", ch)
	}
	return nil
}

// Begin reads metadata up to lines. Only ordered flat and row streams are supported.
func (d *Decoder) Begin() (Schema, error) {
	var s Schema
	if err := d.start(); err != nil {
		return s, err
	}
	t, err := d.d.Token()
	if err != nil {
		return s, err
	}
	if t != json.Delim('{') {
		return s, fail("expected envelope")
	}
	h := record{}
	for d.d.More() {
		k, err := d.d.Token()
		if err != nil {
			return s, unexpected(err)
		}
		key, ok := k.(string)
		if !ok {
			return s, fail("expected property")
		}
		if key == "lines" {
			cols, m, err := d.c.resolve(h)
			if err != nil {
				return s, err
			}
			if m == ModeColumn || h["presence"] != nil {
				return s, fail("requires batch decoding")
			}
			if err = d.expect('['); err != nil {
				return s, err
			}
			if d.c.depth == 1 {
				return s, fail("depth limit exceeded")
			}
			d.cols = cols
			d.mode = m
			d.count = 0
			s.Columns = slices.Clone(cols)
			if h["schema"] != nil {
				json.Unmarshal(h["schema"], &s.ID)
				if h["schemaVersion"] != nil {
					json.Unmarshal(h["schemaVersion"], &s.Version)
				}
			}
			return s, nil
		}
		if h[key] != nil && d.c.strict {
			return s, fail("duplicate %q", key)
		}
		var b raw
		if err = d.d.Decode(&b); err != nil {
			return s, unexpected(err)
		}
		if !utf8.Valid(b) {
			return s, fail("invalid UTF-8")
		}
		if err = d.c.bounds(append([]byte{'{'}, b...)); err != nil {
			return s, err
		}
		switch key {
		case "schema", "schemaVersion", "columns", "mode", "version":
			h[key] = b
		default:
			return s, fail("unsupported stream property %q", key)
		}
	}
	if err = d.expect('}'); err != nil {
		return s, err
	}
	return s, fail("missing lines")
}

// ReadRecord returns io.EOF only after consuming the closing array and object.
func (d *Decoder) ReadRecord(v any) error { return d.ReadRecordContext(context.Background(), v) }
func (d *Decoder) ReadRecordContext(ctx context.Context, v any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d.cols == nil {
		return fail("call Begin first")
	}
	if !d.d.More() {
		if err := d.expect(']'); err != nil {
			return err
		}
		if err := d.expect('}'); err != nil {
			return err
		}
		d.cols = nil
		return io.EOF
	}
	if len(d.cols) == 0 || over(d.count+1, d.c.records) {
		return fail("invalid width or record limit")
	}
	row := make([]raw, len(d.cols))
	if d.mode == ModeRow {
		var b raw
		if err := d.d.Decode(&b); err != nil {
			return unexpected(err)
		}
		if err := d.c.bounds(append([]byte("{["), b...)); err != nil {
			return err
		}
		a, err := split(b)
		if err != nil || len(a) != len(row) {
			return fail("invalid row")
		}
		row = a
	} else {
		for i := range row {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := d.d.Decode(&row[i]); err != nil {
				return unexpected(err)
			}
			if err := d.c.bounds(append([]byte("{["), row[i]...)); err != nil {
				return err
			}
		}
	}
	obj := record{}
	for i, k := range d.cols {
		if !utf8.Valid(row[i]) || d.c.noNull && string(row[i]) == "null" {
			return fail("invalid cell")
		}
		obj[k] = row[i]
	}
	b, err := d.c.json(obj)
	if err != nil {
		return err
	}
	d.count++
	return d.c.decode(b, v)
}
