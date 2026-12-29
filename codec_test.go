package flatjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"reflect"
	"sync"
	"testing"
	"testing/iotest"
	"time"
)

type Base struct {
	ID uint64 `json:"id,string"`
}
type person struct {
	Base
	Name    string `json:"name,omitempty"`
	Ignored int    `json:"-"`
	Data    []any
	Time    time.Time
	Bytes   []byte
}

func TestModes(t *testing.T) {
	v := []person{{Base: Base{math.MaxUint64}, Data: []any{json.Number("9007199254740993"), true, []any{"a:b,"}}, Time: time.Unix(0, 0).UTC(), Bytes: []byte("test")}, {Name: "<>"}}
	for _, m := range []Mode{ModeFlat, ModeRow, ModeColumn} {
		b, e := Encode(v, WithMode(m), WithVersion(1))
		if e != nil || !Valid(b) {
			t.Fatal(string(b), e)
		}
		x, e := Decode[person](b)
		if e != nil || !reflect.DeepEqual(x, v) {
			t.Fatal(string(b), x, e)
		}
		for _, empty := range []any{[]person{}, []map[string]int{}} {
			b, e = MarshalWithOptions(empty, WithMode(m))
			if e != nil || !Valid(b) {
				t.Fatal(string(b), e)
			}
		}
	}
}
func TestPresence(t *testing.T) {
	b := []byte(`[{"a":null},{"b":18446744073709551615}]`)
	if _, e := Pack(b); e == nil {
		t.Fatal()
	}
	p, e := Pack(b, WithUnion(true), WithMissing(MissingPresence))
	if e != nil {
		t.Fatal(e)
	}
	x, e := Unpack(p)
	if e != nil || !bytes.Equal(x, b) {
		t.Fatal(string(x), e)
	}
}
func TestInvalid(t *testing.T) {
	for _, s := range []string{`null`, `{}`, `{"columns":["a","a"],"lines":[]}`, `{"columns":[],"lines":[1]}`, `{"columns":[],"lines":[],"lines":[]}`, `{"columns":["a","b"],"lines":[1]}`, `{"mode":"row","columns":["x"],"lines":[[]]}`, `{"mode":"column","columns":["a","b"],"lines":[[],[1]]}`, `{"version":2,"columns":[],"lines":[]}`, `{"mode":"auto","columns":[],"lines":[]}`, `{"columns":["x"],"lines":[1],"presence":["0"]}`} {
		if Valid([]byte(s)) {
			t.Fatal(s)
		}
	}
	m := map[string]any{}
	m["x"] = m
	for _, x := range []any{m, []int{1}, []any{m}, []any{map[string]float64{"x": math.NaN()}}} {
		if _, e := Marshal(x); e == nil {
			t.Fatal()
		}
	}
	b := []byte(`{"columns":["x","y"],"lines":[[],1,2,3]}`)
	for _, o := range []Option{WithMaxColumns(1), WithMaxDepth(2), WithMaxRecords(1), WithMaxPayloadSize(10)} {
		if ValidateWithOptions(b, o) == nil {
			t.Fatal()
		}
	}
}
func TestRegistry(t *testing.T) {
	r := NewRegistry(1)
	s := Schema{"x", 1, []string{"a"}}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if e := r.Register(s); e != nil {
				t.Error(e)
			}
			x, _ := r.Lookup("x")
			x.Columns[0] = "b"
		})
	}
	wg.Wait()
	opts := []Option{WithRegistry(r), WithSchemaReference("x")}
	p, e := Pack([]byte(`[{"a":1}]`), opts...)
	if e != nil || Valid(p) || ValidateWithOptions(p, opts...) != nil {
		t.Fatal(string(p), e)
	}
	r.Remove("x")
	if ValidateWithOptions(p, opts...) == nil {
		t.Fatal()
	}
}

type short struct{}

func (short) Write(b []byte) (int, error) { return 0, nil }
func TestStream(t *testing.T) {
	if !errors.Is(NewEncoder(short{}).Encode([]person{}), io.ErrShortWrite) {
		t.Fatal()
	}
	for _, m := range []Mode{ModeFlat, ModeRow} {
		var b bytes.Buffer
		e := NewEncoderWithOptions(&b, WithMode(m))
		s, _ := SchemaFor[person]()
		if e.Begin(s) != nil || e.WriteRecord(person{Name: "x"}) != nil || e.End() != nil || !Valid(b.Bytes()) {
			t.Fatal(b.String())
		}
		d := NewDecoder(iotest.OneByteReader(&b))
		if _, err := d.Begin(); err != nil {
			t.Fatal(err)
		}
		var x person
		if err := d.ReadRecord(&x); err != nil || x.Name != "x" || d.ReadRecord(&x) != io.EOF {
			t.Fatal(err, x)
		}
	}
}
func FuzzEnvelope(f *testing.F) {
	f.Add([]byte(`{"columns":["a"],"lines":[[1]]}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		x, e := Unpack(b)
		if e == nil && !json.Valid(x) {
			t.Fatal(string(x))
		}
		Pack(b)
	})
}

func TestTruncation(t *testing.T) {
	b := []byte(`{"columns":["x","y"],"lines":[1,2,3,4]}`)
	for i := 1; i < len(b); i++ {
		d := NewDecoder(bytes.NewReader(b[:i]))
		if _, err := d.Begin(); err != nil {
			continue
		}
		var v any
		for {
			err := d.ReadRecord(&v)
			if err == io.EOF {
				t.Fatalf("accepted %s", b[:i])
			}
			if err != nil {
				break
			}
		}
	}
}
