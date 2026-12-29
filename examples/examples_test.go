package examples

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"io"
	"testing"
)

func TestCompression(t *testing.T) {
	for _, format := range []string{"deflate", "zlib", "gzip"} {
		var buf bytes.Buffer
		if err := Compress(t.Context(), &buf, format, 100); err != nil {
			t.Fatal(err)
		}
		var r io.ReadCloser
		var err error
		switch format {
		case "gzip":
			r, err = gzip.NewReader(&buf)
		case "zlib":
			r, err = zlib.NewReader(&buf)
		default:
			r = flate.NewReader(&buf)
		}
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		err = Consume(t.Context(), r, func(p Person) error {
			if p.ID != uint64(n) {
				t.Fatal(p)
			}
			n++
			return nil
		})
		if err != nil || n != 100 {
			t.Fatal(err, n)
		}
		if _, err = io.Copy(io.Discard, r); err != nil {
			t.Fatal(err)
		}
		if err = r.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
