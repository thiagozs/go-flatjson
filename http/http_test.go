package http

import (
	"bytes"
	"net/http/httptest"
	"testing"
)

func TestHTTP(t *testing.T) {
	for _, a := range []string{"", "*/*", MediaType, MediaType + ";q=0.2, application/json", "text/plain"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept", a)
		r.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		e := Write(w, r, 200, []map[string]int{{"x": 1}})
		if a == "text/plain" {
			if w.Code != 406 {
				t.Fatal()
			}
			continue
		}
		if e != nil || (a == MediaType) != (w.Header().Get("Content-Type") == MediaType) {
			t.Fatal(e, a)
		}
		req := httptest.NewRequest("POST", "/", bytes.NewReader(w.Body.Bytes()))
		req.Header = w.Header()
		var x []map[string]int
		if Decode(httptest.NewRecorder(), req, &x) != nil || x[0]["x"] != 1 {
			t.Fatal()
		}
	}
}
