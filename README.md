# go-flatjson

**English** · [Português (Brasil)](README.pt-BR.md)

FlatJSON stores property names once per collection of JSON objects. Each record contributes its values in column order. The result is valid JSON that any JSON parser can read.

**Go 1.27** · Standard library only · [Protocol](docs/protocol.md) · [Examples](examples/)

## How it works

Given two records in standard JSON

```json
[{"name":"Amy","age":33},{"name":"Jo","age":21}]
```

The default format stores two values per record because the schema has two columns.

```json
{"columns":["name","age"],"lines":["Amy",33,"Jo",21]}
```

| Mode | Contents of `lines` | Incremental processing |
| --- | --- | --- |
| `ModeFlat` (default) | `["Amy",33,"Jo",21]` | Yes |
| `ModeRow` | `[["Amy",33],["Jo",21]]` | Yes |
| `ModeColumn` | `[["Amy","Jo"],[33,21]]` | No |

Row and column envelopes include `"mode":"row"` or `"mode":"column"`. Nested arrays remain ordinary cell values. Small collections can grow because of the envelope.

## Installation

```sh
go get github.com/thiagozs/go-flatjson
go install github.com/thiagozs/go-flatjson/cmd/flatjson@latest
```

From a local checkout, install the CLI with `go install ./cmd/flatjson`.

## Quick start

```go
package main

import (
    "fmt"
    "log"

    "github.com/thiagozs/go-flatjson"
)

type Person struct {
    Name string `json:"name"`
    Age  int    `json:"age"`
}

func main() {
    people := []Person{{"Amy", 33}, {"Jo", 21}}
    data, err := flatjson.Marshal(people)
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(string(data))

    restored, err := flatjson.Decode[Person](data)
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(restored)
}
```

| Task | API |
| --- | --- |
| Encode and decode Go collections | `Marshal`, `MarshalIndent`, `Unmarshal`, `Encode[T]`, `Decode[T]` |
| Configure conversion | `MarshalWithOptions`, `UnmarshalWithOptions` |
| Convert JSON without structs | `Pack`, `Unpack` |
| Check messages and inspect metadata | `Valid`, `Validate`, `ValidateWithOptions`, `Inspect` |

## Missing fields and JSON conversion

Dynamic records require identical keys by default. Enable `WithUnion(true)` to include every key found in the collection.

```go
packed, err := flatjson.Pack(input,
    flatjson.WithMode(flatjson.ModeRow),
    flatjson.WithUnion(true),
    flatjson.WithMissing(flatjson.MissingPresence))
if err != nil { return err }
original, err := flatjson.Unpack(packed)
```

| Policy | Effect |
| --- | --- |
| `MissingNull` (default) | **Missing and explicit null become indistinguishable.** |
| `MissingError` | Reject records with missing fields. |
| `MissingPresence` | Preserve omissions with a bitmap per record. Requires batch processing. |

For supported homogeneous inputs, conversion preserves JSON semantics. Whitespace, escaping and key order may change. Use unique keys and valid Unicode. Selecting columns discards unselected properties.

## Types and configuration

Pass a slice or array of objects. A typed nil slice produces an empty collection. Individual records must encode as objects. Cells support scalars, arrays, slices, pointers, interfaces, nested objects and null.

Struct columns follow declaration order and JSON tag rules for promoted and conflicting fields. Fields omitted by `omitempty` or `omitzero` retain their column positions. Go's `encoding/json` handles custom JSON and text methods, timestamps, durations, base64 bytes, `RawMessage` and numeric range checks. It rejects cycles and nonfinite numbers.

- **Ordering.** String-keyed maps follow Go JSON ordering. `Pack` uses first appearance. `WithSortedColumns(true)` sorts inferred names.
- **Selection.** `WithColumns` and `WithSchema` set the output order and require matching input columns on decode. `WithRejectUnknownFields(true)` rejects extra fields during projection and unknown struct fields on decode.
- **Defaults.** `WithStrictValidation`, `WithEscapeHTML` and `WithUseNumber` default to true. Interface values receive numbers as `json.Number`. `WithRejectNull(true)` rejects null cells, including placeholders. `WithVersion(1)` emits protocol metadata. `WithMode` controls encoding only.
- **Limits.** `WithMaxPayloadSize`, `WithMaxRecords`, `WithMaxColumns` and `WithMaxDepth` default to zero (unlimited). Set all four for untrusted data. Size covers batch input and output. Depth includes the envelope. Limit transport bytes before reading because batch operations may allocate before reporting a limit. Avoid unbounded unions for sparse data.

## Schema reuse

```go
r := flatjson.NewRegistry(128)
s := flatjson.Schema{ID:"person.v1", Columns:[]string{"name","age"}}
if err := r.Register(s); err != nil { return err }
b, err := flatjson.MarshalWithOptions(people,
    flatjson.WithRegistry(r), flatjson.WithSchemaReference(s.ID))
if err != nil { return err }
return flatjson.UnmarshalWithOptions(b, &out, flatjson.WithRegistry(r))
```

Use `SchemaFor[T]`, `SchemaFromType` or `SchemaFromJSON` (one object) to infer columns. The synchronized type cache stores up to 512 entries. `Schema.Validate` checks names. `Equal` includes ID and version. `Compatible` checks only the column prefix, without checking cell types. `Fingerprint` returns the lowercase SHA-256 digest of the schema encoded by Go as JSON.

## Streaming

`NewEncoder(w).Encode` and `NewDecoder(r).Decode` buffer a complete message. Configure limits with `NewEncoderWithOptions` and `NewDecoderWithOptions`. Reuse the decoder because it reads ahead.

For large collections, follow [Stream and Consume](examples/examples.go).

1. Call `Begin`, then `WriteRecord` for each record and `End` to close the message with a newline.
2. Read the schema with `Decoder.Begin`. Call `ReadRecord` until `io.EOF` to validate the closing delimiters.

Memory use depends on the schema and largest record. Discard failed streams. Use one owner per encoder or decoder. Context methods check cancellation between operations. Use deadlines or close the connection to interrupt blocked I/O.

## HTTP and compression

Use the alias `flathttp` to distinguish the integration package from `net/http`. See the [server and client examples](examples/examples.go).

```go
import (
    "net/http"

    flathttp "github.com/thiagozs/go-flatjson/http"
)
```

- `Write` defaults to standard JSON. It selects the project-defined media type `application/vnd.flatjson+json` when explicitly accepted with sufficient preference. The project makes no claim of official registration. Responses vary on `Accept` and `Accept-Encoding`.
- `Decode` checks `Content-Type` and `Content-Encoding`. `Options.MaxBytes` defaults to 8 MiB for both compressed and decompressed bodies. `Options.Codec` configures FlatJSON. Return on error because the helpers send generic error responses.

### Gin

```go
router.GET("/people", func(c *gin.Context) {
    if err := flathttp.Write(c.Writer, c.Request, http.StatusOK, people); err != nil {
        _ = c.Error(err)
    }
})
```

### GZIP, DEFLATE, ZLIB

Use `gzip.NewWriter`, `flate.NewWriter` or `zlib.NewWriter` and close the compressor after `End`. On input, pass the corresponding reader to `NewDecoder` and drain to EOF to verify trailers. See [Compress](examples/examples.go).

For optional Brotli or Zstandard support, use `brotli.NewWriter(w)` or `zstd.NewWriter(w)` in your application with `andybalholm/brotli` or `klauspost/compress/zstd`. Negotiate these encodings in middleware and disable built-in gzip to avoid double compression.

## Command line

```sh
flatjson pack input.json --mode row -o rows.json
flatjson unpack rows.json --pretty
flatjson validate rows.json
flatjson inspect rows.json
flatjson stats input.json --json
flatjson compare input.json
flatjson benchmark input.json
flatjson version
cat input.json | flatjson pack --gzip | flatjson unpack --gzip
```

Use `-i` and `-o` for files or pipe data through stdin and stdout. Existing files require `--force`.

- `--max-size` defaults to 64 MiB, including decompressed input and unpacked JSON.
- `--schema` reads a JSON schema file. An ID enables references.
- `--strict=false` permits unions and relaxed parsing. Add `--presence` to preserve omissions.
- `--stats` sends diagnostics to stderr. `--json` formats statistics as JSON.

Exit codes are 0 for success, 1 for processing errors and 2 for usage errors. `compare` counts all input bytes including whitespace. Savings equal 100 × (input − encoded) / input. CLI benchmark timings are single observations.

## Examples and tests

- [Standard JSON and FlatJSON](examples/json_test.go)
- [Nested orders, partial updates, schema reuse and 1,000 sensor readings](examples/advanced_test.go)
- [Compression tests](examples/examples_test.go)

```sh
go test -v ./examples
go test -race ./...
go vet ./...
go test -fuzz FuzzEnvelope -fuzztime=30s
go test -fuzz FuzzStructEncoding -fuzztime=30s
```

## Payload savings

The [two-person example](examples/json_test.go) and the [sensor test](examples/advanced_test.go) encode the same records with each format and verify the decoded values. Run both comparisons without the Go test cache.

```sh
go test -count=1 -v ./examples -run 'Test(StandardJSON|FlatJSON|CompareSensorPayloads)$'
```

| Dataset | Mode | Standard JSON (bytes) | FlatJSON (bytes) | Savings |
| --- | --- | ---: | ---: | ---: |
| 2 people | Flat | 92 | 85 | 7.61% |
| 1,000 sensor readings | Flat | 121,878 | 32,987 | 72.93% |
| 1,000 sensor readings | Row | 121,878 | 35,000 | 71.28% |
| 1,000 sensor readings | Column | 121,878 | 33,011 | 72.91% |

Savings measure uncompressed bytes relative to compact standard JSON. The sensor dataset repeats longer field names across more records, so sharing those names saves more bytes per record. The benchmarks below use a separate dataset.

## Benchmarks

```sh
go test -run '^$' -bench . -benchmem -benchtime=1x
go test -run '^$' -bench 'BenchmarkCodec/small/1000$' -benchmem -count=5
```

The [suite](benchmark_test.go) covers 1, 2, 10, 100, 1,000, 10,000 and 100,000 records with three short fields or twenty long fields. Set `FLATJSON_MILLION=1` for one million on machines with enough memory. GZIP uses default compression. Decode benchmarks use 1,000 small records.

Measured sizes for 1,000 small records on Go 1.27.0, Linux amd64, Intel Core Ultra 7 355, one iteration per case.

| Format | Bytes | Bytes with GZIP |
| --- | ---: | ---: |
| Standard JSON | 34391 | 2388 |
| Flat | 15430 | 2298 |
| Row | 17443 | 2294 |
| Column | 15452 | 1920 |

Batch decoding rebuilds standard JSON before decoding it, and encoding maps or converting with `Pack` builds a map per record. Encoding structs does neither. A single iteration cannot establish throughput. Measure your own data with your transport compression settings.

## FlatJSON vs JSON with GZIP

[`BenchmarkGZIP`](benchmark_gzip_test.go) measures both sides of a transfer. Encode is serialization plus compression. Decode is decompression plus deserialization. Records are sensor readings with four fields and seeded pseudorandom values. GZIP uses default compression, and the writer and reader are reused.

```sh
go test -run '^$' -bench '^BenchmarkGZIP$' -benchmem -count=8 -benchtime=200ms
```

Medians of 8 runs on Go 1.27.0, Linux amd64, Intel Core Ultra 7 355, pinned to performance cores with `taskset -c 0-3`. This was a laptop with other programs open and timings varied between runs, so read them as orders of magnitude. Sizes and allocation counts are far more stable.

### 1,000 records

| Format | Wire bytes | Encode (µs) | Encode B/op | Encode allocs/op | Decode (µs) | Decode B/op | Decode allocs/op |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| JSON | 124,710 | 264 | 131,544 | 3 | 409 | 104,187 | 911 |
| JSON + GZIP | 9,951 | 679 | 150,580 | 4 | 563 | 104,894 | 921 |
| Flat | 35,819 | 465 | 394,490 | 22 | 1,083 | 598,272 | 962 |
| Flat + GZIP | 8,609 | 753 | 438,207 | 25 | 1,233 | 599,318 | 970 |
| Row | 37,832 | 507 | 396,104 | 23 | 1,093 | 598,448 | 965 |
| Row + GZIP | 8,632 | 815 | 442,204 | 25 | 1,404 | 599,526 | 974 |
| Column | 35,843 | 549 | 395,336 | 22 | 1,071 | 696,904 | 970 |
| Column + GZIP | 8,067 | 724 | 435,659 | 25 | 1,439 | 698,277 | 981 |

### By collection size

CPU is encode plus decode time. Break-even is the bandwidth below which the bytes saved against JSON + GZIP repay the extra CPU time.

| Records | Format | Wire bytes | CPU (µs) | Break-even against JSON + GZIP |
| ---: | --- | ---: | ---: | ---: |
| 10 | JSON + GZIP | 241 | 18 | |
| 10 | Flat + GZIP | 233 | 39 | 3.0 Mbit/s |
| 10 | Column + GZIP | 248 | 39 | never (larger) |
| 100 | JSON + GZIP | 1,174 | 121 | |
| 100 | Flat + GZIP | 1,010 | 222 | 13.0 Mbit/s |
| 100 | Column + GZIP | 998 | 236 | 12.3 Mbit/s |
| 1,000 | JSON + GZIP | 9,951 | 1,242 | |
| 1,000 | Flat + GZIP | 8,609 | 1,986 | 14.4 Mbit/s |
| 1,000 | Column + GZIP | 8,067 | 2,163 | 16.4 Mbit/s |
| 10,000 | JSON + GZIP | 98,006 | 10,779 | |
| 10,000 | Flat + GZIP | 84,178 | 16,213 | 20.4 Mbit/s |
| 10,000 | Column + GZIP | 74,526 | 18,136 | 25.5 Mbit/s |

Break-even is `8 × bytes saved / extra CPU seconds`. It assumes one transfer at a time, with encode, transmission and decode in sequence, and ignores latency, TCP behavior and GC pressure under concurrency.

### When the smaller payload pays off

- **GZIP is available on both ends.** Prefer JSON + GZIP on service networks. FlatJSON + GZIP removes up to 24% more bytes here (Column, 10,000 records) but costs 1.5 to 2.1 times the CPU from 10 to 10,000 records, and allocates more. It helps only on links slower than about 25 Mbit/s, or when a byte costs much more than CPU time. For 1,000 records, a million transfers save 1.3 GB (Flat) for about 750 extra CPU seconds.
- **Compression is not an option.** Flat is 71% smaller than JSON at 1,000 records and repays its CPU cost below about 800 Mbit/s.
- **JSON + GZIP against plain JSON.** At 1,000 records, compression pays off below about 1.6 Gbit/s.

Struct encoding calls `encoding/json` once and copies the cells from its output. Most of the extra cost is in decoding, which rebuilds standard JSON and then runs `encoding/json` on it. Maps and `Pack` still build a map per record when encoding. The [`http`](http/http.go) package creates a new GZIP writer per response, so it allocates more than these figures show. Results depend on your data, so change `sensorReadings` to match it before deciding.

## License

[MIT](LICENSE)

## Author

Thiago Zilli Sarmento
