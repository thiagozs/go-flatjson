package flatjson

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"
)

type pointerText struct{ v string }

func (p *pointerText) MarshalJSON() ([]byte, error) {
	return []byte(` { "\u0041<": [1.50e+2, "` + p.v + `\/"] } `), nil
}

type Embedded struct {
	Inner string `json:"inner"`
}

type tricky struct {
	*Embedded
	Quoted  int             `json:"a<b,string"`
	Empty   string          `json:"empty,omitempty"`
	Zero    time.Time       `json:"zero,omitzero"`
	Custom  pointerText     `json:"custom"`
	Raw     json.RawMessage `json:"raw"`
	Any     any             `json:"any"`
	Map     map[string]int  `json:"map"`
	Float   float64         `json:"float"`
	private int
}

type namedSlice []tricky

func (namedSlice) MarshalJSON() ([]byte, error) { return []byte(`"named"`), nil }

type textStruct struct{ A int }

func (textStruct) MarshalText() ([]byte, error) { return []byte("x"), nil }

// TestStructEncodingMatchesRecords compares the single pass struct encoder with
// the record by record encoder, for both output and errors.
func TestStructEncodingMatchesRecords(t *testing.T) {
	values := []tricky{
		{Embedded: &Embedded{"a,}]:\"\\"}, Quoted: 1, Empty: "x", Zero: time.Unix(1, 0).UTC(), Custom: pointerText{"<&>"}, Raw: json.RawMessage(` [ {"a" : 1E3} ] `), Any: "\u2028\xff{", Map: map[string]int{"}": 1}, Float: 1e21},
		{Float: -0.0},
		{Raw: json.RawMessage(`null`), Any: []any{nil, math.MaxFloat64}},
	}
	inputs := []any{
		values,
		[]*tricky{&values[0], &values[1]},
		namedSlice(values),
		[2]tricky{values[0], values[1]},
		&[2]tricky{values[0], values[1]},
		[]tricky{},
		[]*tricky{nil},
		[]textStruct{{1}},
		[]struct{}{{}},
		[]tricky{{Float: math.NaN()}},
		[]tricky{{Raw: json.RawMessage(`{`)}},
	}
	columns := []string{"float", "missing", "inner"}
	options := [][]Option{
		nil,
		{WithEscapeHTML(false)},
		{WithSortedColumns(true)},
		{WithColumns(columns...)},
		{WithColumns(columns...), WithRejectUnknownFields(true)},
		{WithColumns(columns...), WithMissing(MissingError)},
		{WithMissing(MissingPresence), WithVersion(1)},
		{WithMissing(MissingError)},
		{WithRejectNull(true)},
		{WithMaxPayloadSize(400)},
		{WithMaxDepth(3)},
		{WithMaxColumns(2)},
		{WithMaxRecords(1)},
		{WithSchema(Schema{ID: "s", Version: 2, Columns: columns})},
	}
	for i, input := range inputs {
		for o, opts := range options {
			for _, mode := range []Mode{ModeFlat, ModeRow, ModeColumn} {
				opts := append([]Option{WithMode(mode)}, opts...)
				got, gotErr := MarshalWithOptions(input, opts...)
				want, wantErr := marshalRecords(input, opts...)
				if !bytes.Equal(got, want) || (gotErr == nil) != (wantErr == nil) || gotErr != nil && gotErr.Error() != wantErr.Error() {
					t.Errorf("input %d, options %d, %s:\n got %s %v\nwant %s %v", i, o, mode, got, gotErr, want, wantErr)
				}
			}
		}
	}
}

// marshalRecords is MarshalWithOptions without the struct shortcut.
func marshalRecords(v any, opts ...Option) ([]byte, error) {
	c, err := settings(opts)
	if err != nil {
		return nil, err
	}
	rv := reflect.Indirect(reflect.ValueOf(v))
	if over(rv.Len(), c.records) {
		return nil, fail("too many records")
	}
	t := rv.Type().Elem()
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	var cols []string
	if !reflect.PointerTo(t).Implements(reflect.TypeFor[json.Marshaler]()) {
		s, err := SchemaFromType(t)
		if err != nil {
			return nil, err
		}
		cols = s.Columns
	}
	return c.packRecords(rv, cols)
}

// The shortcut must be taken for valid structs, or the comparison is vacuous.
func TestStructShortcutApplies(t *testing.T) {
	v := []tricky{{Embedded: &Embedded{"a"}, Custom: pointerText{"<"}, Raw: json.RawMessage(`[1]`)}, {}}
	s, err := SchemaFor[tricky]()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []Mode{ModeFlat, ModeRow, ModeColumn} {
		c, _ := settings([]Option{WithMode(mode), WithMissing(MissingPresence)})
		if _, ok := c.packStructs(reflect.ValueOf(v), reflect.TypeFor[tricky](), s.Columns); !ok {
			t.Fatal("struct shortcut declined")
		}
	}
}

func FuzzStructEncoding(f *testing.F) {
	f.Add("a\",}]:\\", []byte(`{"a":[1,"]"]}`), 1.5, true)
	f.Fuzz(func(t *testing.T, s string, raw []byte, n float64, escape bool) {
		input := []tricky{{Embedded: &Embedded{s}, Empty: s, Raw: raw, Any: s, Map: map[string]int{s: 1}, Float: n}, {Custom: pointerText{"x"}}}
		for _, mode := range []Mode{ModeFlat, ModeRow, ModeColumn} {
			opts := []Option{WithMode(mode), WithEscapeHTML(escape), WithMissing(MissingPresence)}
			got, gotErr := MarshalWithOptions(input, opts...)
			want, wantErr := marshalRecords(input, opts...)
			if !bytes.Equal(got, want) || (gotErr == nil) != (wantErr == nil) {
				t.Fatalf("got %s %v\nwant %s %v", got, gotErr, want, wantErr)
			}
		}
	})
}

func TestQuoteMatchesJSON(t *testing.T) {
	for _, escape := range []bool{true, false} {
		c, _ := settings([]Option{WithEscapeHTML(escape)})
		for r := range rune(0x3000) {
			s := "a" + string(r)
			want, err := c.json(s)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := c.quote(s); err != nil || got != string(want) {
				t.Fatalf("%q: got %s, want %s", s, got, want)
			}
		}
	}
}

// Escaping is skipped when there is nothing to escape, so check each trigger.
func TestUnpackEscapesHTML(t *testing.T) {
	for _, s := range []string{"<", ">", "&", "\u2028", "\u2029"} {
		in := []byte(`{"columns":["a"],"lines":["` + s + `"]}`)
		var want bytes.Buffer
		json.HTMLEscape(&want, []byte(`[{"a":"`+s+`"}]`))
		got, err := Unpack(in)
		if err != nil || !bytes.Equal(got, want.Bytes()) {
			t.Fatalf("%q: got %s %v, want %s", s, got, err, want.Bytes())
		}
	}
}
