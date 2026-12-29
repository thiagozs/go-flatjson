// Command flatjson converts, validates and measures positional JSON collections.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"time"

	flat "github.com/thiagozs/go-flatjson"
)

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }
func run(args []string, in io.Reader, out, diag io.Writer) int {
	bad := func(e error) int { fmt.Fprintln(diag, e); return 1 }
	if len(args) == 0 {
		fmt.Fprintln(diag, "usage: flatjson pack|unpack|validate|inspect|stats|compare|benchmark|version [file] [flags]")
		return 2
	}
	cmd := args[0]
	args = args[1:]
	switch cmd {
	case "version":
		v := "devel"
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
			v = info.Main.Version
		}
		fmt.Fprintln(out, "flatjson", v)
		return 0
	case "pack", "unpack", "validate", "inspect", "stats", "compare", "benchmark":
	default:
		fmt.Fprintln(diag, "unknown command", cmd)
		return 2
	}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(diag)
	input := fs.String("i", "-", "input path")
	output := fs.String("o", "-", "output path")
	fs.StringVar(input, "input", "-", "input path")
	fs.StringVar(output, "output", "-", "output path")
	force := fs.Bool("force", false, "allow overwriting output")
	mode := fs.String("mode", "flat", "flat, row or column")
	pretty := fs.Bool("pretty", false, "indent output")
	strict := fs.Bool("strict", true, "strict envelope and homogeneous fields")
	gz := fs.Bool("gzip", false, "compress pack output or decompress other inputs")
	maxSize := fs.Int64("max-size", 64<<20, "maximum input bytes")
	schema := fs.String("schema", "", "schema JSON file")
	stats := fs.Bool("stats", false, "write sizes to stderr")
	machine := fs.Bool("json", false, "JSON statistics")
	presence := fs.Bool("presence", false, "track missing fields")
	if len(args) > 0 && (!strings.HasPrefix(args[0], "-") || args[0] == "-") {
		*input = args[0]
		args = args[1:]
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() == 1 && *input == "-" {
		*input = fs.Arg(0)
	} else if fs.NArg() != 0 {
		fmt.Fprintln(diag, "unexpected arguments")
		return 2
	}
	if *maxSize <= 0 || *maxSize >= 1<<62 {
		fmt.Fprintln(diag, "invalid maximum size")
		return 2
	}
	if *input != "-" {
		f, e := os.Open(*input)
		if e != nil {
			return bad(e)
		}
		defer f.Close()
		in = f
	}
	read := func(r io.Reader) ([]byte, error) {
		b, e := io.ReadAll(io.LimitReader(r, *maxSize+1))
		if int64(len(b)) > *maxSize {
			return nil, errors.New("input too large")
		}
		return b, e
	}
	b, e := read(in)
	if e != nil {
		return bad(e)
	}
	if *gz && cmd != "pack" {
		z, e := gzip.NewReader(bytes.NewReader(b))
		if e != nil {
			return bad(e)
		}
		defer z.Close()
		b, e = read(z)
		if e != nil {
			return bad(e)
		}
	}
	opts := []flat.Option{flat.WithMode(flat.Mode(*mode)), flat.WithStrictValidation(*strict), flat.WithUnion(!*strict)}
	if *presence {
		opts = append(opts, flat.WithMissing(flat.MissingPresence))
	}
	if *schema != "" {
		f, e := os.Open(*schema)
		if e != nil {
			return bad(e)
		}
		defer f.Close()
		data, e := read(f)
		if e != nil {
			return bad(e)
		}
		var s flat.Schema
		if e = json.Unmarshal(data, &s); e != nil {
			return bad(e)
		}
		opts = append(opts, flat.WithSchema(s))
		if s.ID != "" {
			r := flat.NewRegistry(1)
			if e = r.Register(s); e != nil {
				return bad(e)
			}
			opts = append(opts, flat.WithRegistry(r), flat.WithSchemaReference(s.ID))
		}
	}
	if cmd == "unpack" {
		opts = append(opts, flat.WithMaxPayloadSize(int(*maxSize)))
	}
	var result []byte
	switch cmd {
	case "pack":
		result, e = flat.Pack(b, opts...)
	case "unpack":
		result, e = flat.Unpack(b, opts...)
	case "validate":
		e = flat.ValidateWithOptions(b, opts...)
		if e == nil {
			result = []byte("valid")
		}
	case "inspect":
		result, e = inspect(b, opts, *machine)
	default:
		result, e = measure(cmd, b, opts, *machine)
	}
	if e != nil {
		return bad(e)
	}
	if *pretty && json.Valid(result) {
		var buf bytes.Buffer
		if e = json.Indent(&buf, result, "", "  "); e != nil {
			return bad(e)
		}
		result = buf.Bytes()
	}
	if *gz && cmd == "pack" {
		result = compress(result)
	}
	if *stats {
		if *machine {
			fmt.Fprintf(diag, "{\"input_bytes\":%d,\"output_bytes\":%d}\n", len(b), len(result))
		} else {
			fmt.Fprintf(diag, "input %d bytes, output %d bytes\n", len(b), len(result))
		}
	}
	var file *os.File
	if *output != "-" {
		flags := os.O_WRONLY | os.O_CREATE | os.O_EXCL
		if *force {
			flags = os.O_WRONLY | os.O_CREATE | os.O_TRUNC
		}
		file, e = os.OpenFile(*output, flags, 0666)
		if e != nil {
			return bad(e)
		}
		out = file
	}
	n, e := out.Write(result)
	if n != len(result) && e == nil {
		e = io.ErrShortWrite
	}
	if file != nil {
		e = errors.Join(e, file.Close())
	}
	if e != nil {
		return bad(e)
	}
	return 0
}
func compress(b []byte) []byte {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	z.Write(b)
	z.Close()
	return buf.Bytes()
}
func counts(b []byte, opts []flat.Option) (int, int, error) {
	info, e := flat.Inspect(b, opts...)
	return info.Records, len(info.Columns), e
}
func inspect(b []byte, opts []flat.Option, machine bool) ([]byte, error) {
	n, w, e := counts(b, opts)
	if e != nil {
		return nil, e
	}
	var h map[string]json.RawMessage
	json.Unmarshal(b, &h)
	delete(h, "lines")
	delete(h, "presence")
	h["records"], _ = json.Marshal(n)
	h["column_count"], _ = json.Marshal(w)
	if machine {
		return json.Marshal(h)
	}
	return json.MarshalIndent(h, "", "  ")
}
func measure(cmd string, b []byte, opts []flat.Option, machine bool) ([]byte, error) {
	values := map[string]any{}
	var buf bytes.Buffer
	add := func(k string, v any) { values[k] = v; fmt.Fprintf(&buf, "%-25s %v\n", k, v) }
	add("Standard JSON bytes", len(b))
	add("Standard JSON + GZIP", len(compress(b)))
	for i, m := range []flat.Mode{flat.ModeFlat, flat.ModeRow, flat.ModeColumn} {
		label := []string{"FlatJSON", "RowJSON", "ColumnJSON"}[i]
		o := append(opts, flat.WithMode(m))
		start := time.Now()
		p, e := flat.Pack(b, o...)
		elapsed := time.Since(start)
		if e != nil {
			return nil, e
		}
		add(label+" bytes", len(p))
		add(label+" + GZIP", len(compress(p)))
		if cmd == "benchmark" {
			add(label+" pack ns", elapsed.Nanoseconds())
			start = time.Now()
			_, e = flat.Unpack(p, o...)
			if e != nil {
				return nil, e
			}
			add(label+" unpack ns", time.Since(start).Nanoseconds())
		}
		if i == 0 {
			n, w, e := counts(p, o)
			if e != nil {
				return nil, e
			}
			add("Record count", n)
			add("Column count", w)
			add("FlatJSON savings %", 100*float64(len(b)-len(p))/float64(len(b)))
		}
	}
	if machine {
		return json.Marshal(values)
	}
	return buf.Bytes(), nil
}
