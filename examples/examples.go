// Package examples demonstrates HTTP, compression and bounded record iteration.
package examples

import (
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	flat "github.com/thiagozs/go-flatjson"
	flathttp "github.com/thiagozs/go-flatjson/http"
)

type Person struct {
	ID   uint64 `json:"id"`
	Name string `json:"name"`
}

// Handler negotiates JSON, FlatJSON and gzip using request headers.
func Handler(w http.ResponseWriter, r *http.Request) {
	if err := flathttp.Write(w, r, http.StatusOK, []Person{{1, "Amy"}}); err != nil {
		return
	}
}

// Fetch explicitly requests FlatJSON. The default transport handles gzip automatically.
func Fetch(ctx context.Context, url string) ([]Person, error) {
	r, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Accept", flathttp.MediaType)
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("unexpected status %s", res.Status)
	}
	var people []Person
	err = flat.NewDecoderWithOptions(res.Body, flat.WithMaxPayloadSize(8<<20)).Decode(&people)
	return people, err
}
func Stream(ctx context.Context, w io.Writer, n int) error {
	s, err := flat.SchemaFor[Person]()
	if err != nil {
		return err
	}
	e := flat.NewEncoder(w)
	if err = e.Begin(s); err != nil {
		return err
	}
	for i := range n {
		if err = e.WriteRecordContext(ctx, Person{uint64(i), "Amy"}); err != nil {
			return err
		}
	}
	return e.End()
}
func Consume(ctx context.Context, r io.Reader, visit func(Person) error) error {
	d := flat.NewDecoder(r)
	if _, err := d.Begin(); err != nil {
		return err
	}
	for {
		var p Person
		err := d.ReadRecordContext(ctx, &p)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err = visit(p); err != nil {
			return err
		}
	}
}

// Compress writes one complete compressed stream including its trailer.
func Compress(ctx context.Context, w io.Writer, format string, n int) error {
	var z io.WriteCloser
	switch format {
	case "gzip":
		z = gzip.NewWriter(w)
	case "zlib":
		z = zlib.NewWriter(w)
	case "deflate":
		f, e := flate.NewWriter(w, flate.DefaultCompression)
		if e != nil {
			return e
		}
		z = f
	default:
		return fmt.Errorf("unsupported compression %q", format)
	}
	return errors.Join(Stream(ctx, z, n), z.Close())
}
