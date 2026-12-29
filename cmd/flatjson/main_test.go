package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLI(t *testing.T) {
	var out, diag bytes.Buffer
	input := `[{"id":1}]`
	path := filepath.Join(t.TempDir(), "out")
	for i := range 2 {
		if run([]string{"pack", "-o", path, "--mode", "column"}, strings.NewReader(input), &out, &diag) != i {
			t.Fatal(diag.String())
		}
	}
	if run([]string{"unpack", path, "--stats"}, nil, &out, &diag) != 0 || out.String() != input {
		t.Fatal(out.String())
	}
}
