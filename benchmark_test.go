package flatjson_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	flat "github.com/thiagozs/go-flatjson"
)

type small struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	On   bool   `json:"on"`
}

func dataset(n int, wide bool) any {
	if !wide {
		a := make([]small, n)
		for i := range a {
			a[i] = small{i, "amy", i%2 == 0}
		}
		return a
	}
	keys := [20]string{}
	for i := range keys {
		keys[i] = fmt.Sprintf("customer_transaction_attribute_%02d", i)
	}
	a := make([]map[string]int, n)
	for i := range a {
		m := make(map[string]int, 20)
		for j, k := range keys {
			m[k] = i + j
		}
		a[i] = m
	}
	return a
}
func zip(b []byte) []byte {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	z.Write(b)
	z.Close()
	return buf.Bytes()
}
func BenchmarkCodec(b *testing.B) {
	sizes := []int{1, 2, 10, 100, 1000, 10000, 100000}
	if os.Getenv("FLATJSON_MILLION") == "1" {
		sizes = append(sizes, 1000000)
	}
	for _, profile := range []string{"small", "wide"} {
		for _, n := range sizes {
			b.Run(fmt.Sprintf("%s/%d", profile, n), func(b *testing.B) {
				var data any
				for _, mode := range []flat.Mode{"json", flat.ModeFlat, flat.ModeRow, flat.ModeColumn} {
					for _, compressed := range []bool{false, true} {
						name := string(mode)
						if compressed {
							name += "+gzip"
						}
						b.Run(name, func(b *testing.B) {
							if data == nil {
								data = dataset(n, profile == "wide")
							}
							b.ReportAllocs()
							var size int
							for b.Loop() {
								var buf []byte
								var e error
								if mode == "json" {
									buf, e = json.Marshal(data)
								} else {
									buf, e = flat.MarshalWithOptions(data, flat.WithMode(mode))
								}
								if e != nil {
									b.Fatal(e)
								}
								if compressed {
									buf = zip(buf)
								}
								size = len(buf)
							}
							b.ReportMetric(float64(size), "wire-B")
						})
					}
				}
			})
		}
	}
}
func BenchmarkDecode(b *testing.B) {
	data := dataset(1000, false)
	for _, m := range []flat.Mode{"json", flat.ModeFlat, flat.ModeRow, flat.ModeColumn} {
		b.Run(string(m), func(b *testing.B) {
			var p []byte
			var e error
			if m == "json" {
				p, e = json.Marshal(data)
			} else {
				p, e = flat.MarshalWithOptions(data, flat.WithMode(m))
			}
			if e != nil {
				b.Fatal(e)
			}
			b.ReportAllocs()
			for b.Loop() {
				var out []small
				if m == "json" {
					e = json.Unmarshal(p, &out)
				} else {
					e = flat.Unmarshal(p, &out)
				}
				if e != nil {
					b.Fatal(e)
				}
			}
		})
	}
}
