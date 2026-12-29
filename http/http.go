// Package http negotiates FlatJSON and ordinary JSON over net/http.
package http

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	flat "github.com/thiagozs/go-flatjson"
)

const MediaType = "application/vnd.flatjson+json"
const DefaultMaxBytes = 8 << 20

type Options struct {
	MaxBytes    int64
	Codec       []flat.Option
	DisableGZIP bool
}

// quality chooses the most specific matching range, then the highest quality.
func quality(header, name string, wild bool) float64 {
	score, best := -1, -1.0
	for _, part := range strings.Split(header, ",") {
		token, params, err := mime.ParseMediaType(strings.TrimSpace(part))
		if err != nil {
			continue
		}
		q := 1.0
		if v, ok := params["q"]; ok {
			q, err = strconv.ParseFloat(v, 64)
			if err != nil || !(q >= 0 && q <= 1) {
				q = 0
			}
		}
		rank := -1
		switch {
		case token == name:
			rank = 2
		case wild && strings.Contains(name, "/") && token == "application/*":
			rank = 1
		case wild && (token == "*/*" && strings.Contains(name, "/") || token == "*" && !strings.Contains(name, "/")):
			rank = 0
		}
		if rank >= 0 && (rank > score || rank == score && q > best) {
			score, best = rank, q
		}
	}
	return best
}
func header(r *http.Request, k string) string { return strings.Join(r.Header.Values(k), ",") }

// Negotiate returns the selected media type and content coding, or an empty type for 406.
func (o Options) Negotiate(r *http.Request) (string, string) {
	a := header(r, "Accept")
	typ := "application/json"
	j, f := quality(a, typ, true), quality(a, MediaType, false)
	if f > 0 && f >= j {
		typ = MediaType
	} else if j <= 0 && strings.TrimSpace(a) != "" {
		return "", ""
	}
	enc := header(r, "Accept-Encoding")
	g, id := quality(enc, "gzip", true), quality(enc, "identity", false)
	if id < 0 && quality(enc, "*", false) == 0 {
		id = 0
	}
	if !o.DisableGZIP && g > 0 && g >= id {
		return typ, "gzip"
	}
	if id == 0 {
		return "", ""
	}
	return typ, "identity"
}
func reject(w http.ResponseWriter, status int, err error) error {
	http.Error(w, http.StatusText(status), status)
	return err
}
func Write(w http.ResponseWriter, r *http.Request, status int, v any) error {
	return Options{}.Write(w, r, status, v)
}

// Write sends a complete response, including a generic error response on failure before headers.
func (o Options) Write(w http.ResponseWriter, r *http.Request, status int, v any) error {
	h := w.Header()
	h.Add("Vary", "Accept")
	h.Add("Vary", "Accept-Encoding")
	typ, enc := o.Negotiate(r)
	if typ == "" {
		return reject(w, 406, errors.New("no acceptable representation"))
	}
	var b []byte
	var err error
	if typ == MediaType {
		b, err = flat.MarshalWithOptions(v, o.Codec...)
	} else {
		b, err = json.Marshal(v)
	}
	if err != nil {
		return reject(w, 500, err)
	}
	h.Set("Content-Type", typ)
	h.Del("Content-Length")
	h.Del("Content-Encoding")
	if enc == "gzip" {
		h.Set("Content-Encoding", enc)
	}
	w.WriteHeader(status)
	if r.Method == "HEAD" || status == 204 || status == 304 {
		return nil
	}
	if enc == "gzip" {
		z := gzip.NewWriter(w)
		_, err = z.Write(b)
		return errors.Join(err, z.Close())
	}
	n, err := w.Write(b)
	if err == nil && n != len(b) {
		return io.ErrShortWrite
	}
	return err
}

var tooLarge = errors.New("body too large")

func (o Options) read(r io.Reader) ([]byte, error) {
	n := o.MaxBytes
	if n <= 0 {
		n = DefaultMaxBytes
	}
	b, e := io.ReadAll(io.LimitReader(r, n+1))
	if int64(len(b)) > n {
		return nil, tooLarge
	}
	return b, e
}
func Decode(w http.ResponseWriter, r *http.Request, v any) error { return Options{}.Decode(w, r, v) }

// Decode writes 400, 413 or 415 on error. Handlers should return immediately.
func (o Options) Decode(w http.ResponseWriter, r *http.Request, v any) error {
	typ, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	enc := strings.ToLower(strings.TrimSpace(header(r, "Content-Encoding")))
	if err != nil || typ != MediaType && typ != "application/json" || enc != "" && enc != "identity" && (enc != "gzip" || o.DisableGZIP) {
		return reject(w, 415, errors.New("unsupported representation"))
	}
	b, err := o.read(r.Body)
	if err == nil && enc == "gzip" {
		var z *gzip.Reader
		z, err = gzip.NewReader(bytes.NewReader(b))
		if err == nil {
			b, err = o.read(z)
			z.Close()
		}
	}
	if errors.Is(err, tooLarge) {
		return reject(w, 413, err)
	}
	if err == nil {
		if typ == MediaType {
			n := o.MaxBytes
			if n <= 0 {
				n = DefaultMaxBytes
			}
			opts := append([]flat.Option{flat.WithMaxPayloadSize(int(n))}, o.Codec...)
			err = flat.UnmarshalWithOptions(b, v, opts...)
		} else if !json.Valid(b) {
			err = errors.New("invalid JSON")
		} else {
			d := json.NewDecoder(bytes.NewReader(b))
			d.UseNumber()
			err = d.Decode(v)
		}
	}
	if err != nil {
		return reject(w, 400, err)
	}
	return nil
}
