package flatjson_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"testing"

	flat "github.com/thiagozs/go-flatjson"
)

type sensorReading struct {
	Device      string  `json:"device_identifier"`
	Timestamp   int64   `json:"timestamp_unix_seconds"`
	Temperature float64 `json:"temperature_celsius"`
	Online      bool    `json:"connection_active"`
}

// sensorReadings uses a fixed seed so every run measures the same bytes.
func sensorReadings(n int) []sensorReading {
	r := rand.New(rand.NewPCG(1, 2))
	out := make([]sensorReading, n)
	ts := int64(1800000000)
	for i := range out {
		ts += r.Int64N(30)
		out[i] = sensorReading{
			Device:      fmt.Sprintf("device-%04d", r.IntN(500)),
			Timestamp:   ts,
			Temperature: float64(r.IntN(4000)) / 100,
			Online:      r.IntN(10) != 0,
		}
	}
	return out
}

// BenchmarkGZIP measures each side of a transfer: encode covers serialization
// and compression, decode covers decompression and deserialization. The gzip
// writer and reader are reset and reused, as in a server that pools them.
func BenchmarkGZIP(b *testing.B) {
	for _, n := range []int{10, 100, 1000, 10000} {
		data := sensorReadings(n)
		for _, mode := range []flat.Mode{"json", flat.ModeFlat, flat.ModeRow, flat.ModeColumn} {
			marshal := func() ([]byte, error) {
				if mode == "json" {
					return json.Marshal(data)
				}
				return flat.MarshalWithOptions(data, flat.WithMode(mode))
			}
			unmarshal := func(p []byte, out *[]sensorReading) error {
				if mode == "json" {
					return json.Unmarshal(p, out)
				}
				return flat.Unmarshal(p, out)
			}
			for _, compressed := range []bool{false, true} {
				name := fmt.Sprintf("%d/%s", n, mode)
				if compressed {
					name += "+gzip"
				}
				var packed bytes.Buffer
				zw := gzip.NewWriter(&packed)
				encode := func() ([]byte, error) {
					p, err := marshal()
					if err != nil || !compressed {
						return p, err
					}
					packed.Reset()
					zw.Reset(&packed)
					if _, err := zw.Write(p); err != nil {
						return nil, err
					}
					err = zw.Close()
					return packed.Bytes(), err
				}
				var src bytes.Reader
				var plain bytes.Buffer
				zr := new(gzip.Reader)
				decode := func(wire []byte, out *[]sensorReading) error {
					if !compressed {
						return unmarshal(wire, out)
					}
					src.Reset(wire)
					if err := zr.Reset(&src); err != nil {
						return err
					}
					plain.Reset()
					if _, err := io.Copy(&plain, zr); err != nil {
						return err
					}
					return unmarshal(plain.Bytes(), out)
				}
				wire := func(b *testing.B) []byte {
					p, err := encode()
					if err != nil {
						b.Fatal(err)
					}
					p = bytes.Clone(p)
					var out []sensorReading
					if err := decode(p, &out); err != nil {
						b.Fatal(err)
					}
					if !slices.Equal(out, data) {
						b.Fatal("round trip changed the records")
					}
					return p
				}
				b.Run(name+"/encode", func(b *testing.B) {
					size := len(wire(b))
					b.ReportAllocs()
					for b.Loop() {
						if _, err := encode(); err != nil {
							b.Fatal(err)
						}
					}
					b.ReportMetric(float64(size), "wire-B")
				})
				b.Run(name+"/decode", func(b *testing.B) {
					p := wire(b)
					b.ReportAllocs()
					for b.Loop() {
						var out []sensorReading
						if err := decode(p, &out); err != nil {
							b.Fatal(err)
						}
					}
				})
			}
		}
	}
}
