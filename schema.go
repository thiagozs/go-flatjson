// Package flatjson represents collections of JSON objects as a shared schema and positional values.
package flatjson

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

type Mode string

const (
	ModeFlat   Mode = "flat"
	ModeRow    Mode = "row"
	ModeColumn Mode = "column"
)

type MissingPolicy int

const (
	MissingNull MissingPolicy = iota
	MissingError
	MissingPresence
)

type config struct {
	mode                                                   Mode
	strict, union, unknown, sorted, noHTML, floats, noNull bool
	version                                                uint32
	missing                                                MissingPolicy
	size, records, cols, depth                             int
	columns                                                []string
	schema                                                 *Schema
	registry                                               *Registry
	ref                                                    string
}

// Option configures a codec. Options can be shared between callers.
type Option func(*config)

func WithMode(m Mode) Option             { return func(c *config) { c.mode = m } }
func WithStrictValidation(b bool) Option { return func(c *config) { c.strict = b } }
func WithVersion(v uint32) Option        { return func(c *config) { c.version = v } }
func WithSortedColumns(b bool) Option    { return func(c *config) { c.sorted = b } }
func WithColumns(names ...string) Option {
	names = slices.Clone(names)
	return func(c *config) { c.columns = names }
}
func WithUnion(b bool) Option               { return func(c *config) { c.union = b } }
func WithRejectUnknownFields(b bool) Option { return func(c *config) { c.unknown = b } }
func WithMissing(p MissingPolicy) Option    { return func(c *config) { c.missing = p } }
func WithMaxPayloadSize(n int) Option       { return func(c *config) { c.size = n } }
func WithMaxRecords(n int) Option           { return func(c *config) { c.records = n } }
func WithMaxColumns(n int) Option           { return func(c *config) { c.cols = n } }
func WithMaxDepth(n int) Option             { return func(c *config) { c.depth = n } }
func WithEscapeHTML(b bool) Option          { return func(c *config) { c.noHTML = !b } }
func WithUseNumber(b bool) Option           { return func(c *config) { c.floats = !b } }
func WithRejectNull(b bool) Option          { return func(c *config) { c.noNull = b } }
func WithSchema(s Schema) Option            { s = s.clone(); return func(c *config) { c.schema = &s } }
func WithRegistry(r *Registry) Option       { return func(c *config) { c.registry = r } }
func WithSchemaReference(id string) Option  { return func(c *config) { c.ref = id } }
func fail(s string, a ...any) error         { return fmt.Errorf("flatjson: "+s, a...) }
func settings(opts []Option) (config, error) {
	c := config{mode: ModeFlat, strict: true}
	for _, o := range opts {
		if o == nil {
			return c, fail("nil option")
		}
		o(&c)
	}
	if !validMode(c.mode) || c.version > 1 || c.missing < 0 || c.missing > MissingPresence || min(c.size, c.records, c.cols, c.depth) < 0 {
		return c, fail("invalid mode, version, policy or limit")
	}
	if c.ref != "" {
		if c.registry == nil {
			return c, fail("registry required")
		}
		s, ok := c.registry.Lookup(c.ref)
		if !ok || c.schema != nil && !c.schema.Equal(s) {
			return c, fail("unknown or conflicting schema %q", c.ref)
		}
		c.schema = &s
	}
	if c.schema != nil {
		if c.columns != nil && !slices.Equal(c.columns, c.schema.Columns) {
			return c, fail("conflicting columns")
		}
		c.columns = c.schema.Columns
		if err := c.schema.Validate(); err != nil {
			return c, err
		}
	}
	if c.columns != nil {
		return c, checkCols(c.columns, c.cols)
	}
	return c, nil
}
func validMode(m Mode) bool  { return m == ModeFlat || m == ModeRow || m == ModeColumn }
func over(n, limit int) bool { return limit > 0 && n > limit }
func checkCols(cols []string, limit int) error {
	if over(len(cols), limit) {
		return fail("too many columns")
	}
	seen := make(map[string]bool, len(cols))
	for _, k := range cols {
		if seen[k] || !utf8.ValidString(k) {
			return fail("duplicate or invalid column %q", k)
		}
		seen[k] = true
	}
	return nil
}

// Schema identifies an ordered list of JSON properties. Version is independent of protocol version.
type Schema struct {
	ID      string   `json:"schema,omitempty"`
	Version uint32   `json:"schemaVersion,omitempty"`
	Columns []string `json:"columns"`
}

func (s Schema) clone() Schema { s.Columns = slices.Clone(s.Columns); return s }
func (s Schema) Validate() error {
	if s.Columns == nil || !utf8.ValidString(s.ID) {
		return fail("invalid schema")
	}
	return checkCols(s.Columns, 0)
}
func (s Schema) Fingerprint() string {
	b, _ := json.Marshal(s)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func (s Schema) Equal(t Schema) bool {
	return s.ID == t.ID && s.Version == t.Version && slices.Equal(s.Columns, t.Columns)
}

// Compatible reports whether t preserves all positional columns of s as a prefix.
func (s Schema) Compatible(t Schema) bool {
	return len(t.Columns) >= len(s.Columns) && slices.Equal(s.Columns, t.Columns[:len(s.Columns)])
}

// Registry stores immutable snapshots. A full registry refuses new IDs.
type Registry struct {
	mu      sync.RWMutex
	entries map[string]Schema
	limit   int
}

func NewRegistry(limit int) *Registry {
	return &Registry{limit: limit, entries: make(map[string]Schema)}
}
func (r *Registry) Register(s Schema) error {
	if err := s.Validate(); err != nil {
		return err
	}
	if s.ID == "" {
		return fail("empty schema ID")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if old, ok := r.entries[s.ID]; ok {
		if old.Equal(s) {
			return nil
		}
		return fail("schema conflict for %q", s.ID)
	}
	if len(r.entries) >= r.limit {
		return fail("registry full")
	}
	r.entries[s.ID] = s.clone()
	return nil
}
func (r *Registry) Lookup(id string) (Schema, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	s, ok := r.entries[id]
	return s.clone(), ok
}
func (r *Registry) Remove(id string) { r.mu.Lock(); defer r.mu.Unlock(); delete(r.entries, id) }
func SchemaFromJSON(data []byte) (Schema, error) {
	_, keys, err := object(data, true)
	return Schema{Columns: keys}, err
}
func SchemaFor[T any]() (Schema, error) { return SchemaFromType(reflect.TypeFor[T]()) }

var metadata = struct {
	sync.RWMutex
	m map[reflect.Type][]string
}{m: make(map[reflect.Type][]string)}

// SchemaFromType resolves promoted fields by depth and explicit tag priority.
func SchemaFromType(t reflect.Type) (Schema, error) {
	for seen := map[reflect.Type]bool{}; t != nil && t.Kind() == reflect.Pointer; {
		if seen[t] {
			return Schema{}, fail("recursive pointer")
		}
		seen[t] = true
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return Schema{}, fail("struct type required")
	}
	metadata.RLock()
	keys, ok := metadata.m[t]
	metadata.RUnlock()
	if ok {
		return Schema{Columns: slices.Clone(keys)}, nil
	}
	type field struct {
		name  string
		depth int
		tag   bool
	}
	var fields []field
	path := map[reflect.Type]bool{}
	var visit func(reflect.Type, int)
	visit = func(t reflect.Type, d int) {
		if path[t] {
			return
		}
		path[t] = true
		defer delete(path, t)
		for f := range t.Fields() {
			typ := f.Type
			if typ.Kind() == reflect.Pointer {
				typ = typ.Elem()
			}
			embedded := f.Anonymous && typ.Kind() == reflect.Struct
			if !f.IsExported() && !embedded {
				continue
			}
			tag := f.Tag.Get("json")
			if tag == "-" {
				continue
			}
			n, _, _ := strings.Cut(tag, ",")
			for _, r := range n {
				if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("!#$%&()*+-./:;<=>?@[]^_{|}~ ", r) {
					n = ""
					break
				}
			}
			if embedded && n == "" {
				visit(typ, d+1)
				continue
			}
			tagged := n != ""
			if !tagged {
				n = f.Name
			}
			fields = append(fields, field{n, d, tagged})
		}
	}
	visit(t, 0)
	best := map[string]field{}
	count := map[field]int{}
	for _, f := range fields {
		b, ok := best[f.name]
		if !ok || f.depth < b.depth || f.depth == b.depth && f.tag && !b.tag {
			best[f.name] = f
		}
		count[f]++
	}
	keys = []string{}
	for _, f := range fields {
		if best[f.name] == f && count[f] == 1 {
			keys = append(keys, f.name)
		}
	}
	metadata.Lock()
	if len(metadata.m) < 512 {
		metadata.m[t] = keys
	}
	metadata.Unlock()
	return Schema{Columns: slices.Clone(keys)}, nil
}
