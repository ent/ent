// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

// Package entrt is a spike of a shared, descriptor-driven runtime that replaces
// most of the per-type code ent generates today. It is SQL-only and covers the
// subset of features that examples/start uses plus eager-loading, update, delete,
// hooks and interceptors.
package entrt

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqlgraph"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

// Config is the configuration shared by the client and its builders. Its state is
// reachable only through package-level functions: generated types embed it, and
// exported fields or methods would be promoted to the public API of those types.
type Config struct {
	driver dialect.Driver
	debug  bool
	log    func(...any)
	reg    *registry
}

// registry holds the hooks and interceptors per node type. It is shared
// by pointer between a client and the transactional clients derived from it.
type registry struct {
	hooks     map[*Node][]ent.Hook
	inters    map[*Node][]ent.Interceptor
	observers map[*Node][]nodeObserver
}

// NewConfig returns a new config that logs with the given function.
func NewConfig(log func(...any)) Config {
	return Config{log: log, reg: &registry{hooks: make(map[*Node][]ent.Hook), inters: make(map[*Node][]ent.Interceptor)}}
}

// SetDriver sets the driver of the config.
func SetDriver(c *Config, drv dialect.Driver) { c.driver = drv }

// SetDebug enables the debug mode. It takes effect on Debugged.
func SetDebug(c *Config) { c.debug = true }

// SetLog sets the logging function for debug mode.
func SetLog(c *Config, fn func(...any)) { c.log = fn }

// Debugged returns the config with a debug driver, if the debug mode is enabled.
func Debugged(c Config) Config {
	if c.debug {
		c.driver = dialect.Debug(c.driver, c.log)
	}
	return c
}

// Driver returns the driver of the config.
func Driver(c *Config) dialect.Driver { return c.driver }

// Use adds mutation hooks for the given node type.
func Use(c *Config, n *Node, hooks ...ent.Hook) { c.reg.hooks[n] = append(c.reg.hooks[n], hooks...) }

// Intercept adds query interceptors for the given node type.
func Intercept(c *Config, n *Node, inters ...ent.Interceptor) {
	c.reg.inters[n] = append(c.reg.inters[n], inters...)
}

// Hooks returns the mutation hooks of the given node type.
func Hooks(c *Config, n *Node) []ent.Hook {
	if h := c.reg.hooks[nil]; len(h) > 0 {
		return append(append([]ent.Hook(nil), h...), c.reg.hooks[n]...)
	}
	return c.reg.hooks[n]
}

// Interceptors returns the query interceptors of the given node type.
func Interceptors(c *Config, n *Node) []ent.Interceptor {
	if in := c.reg.inters[nil]; len(in) > 0 {
		return append(append([]ent.Interceptor(nil), in...), c.reg.inters[n]...)
	}
	return c.reg.inters[n]
}

type (
	// Node is the runtime descriptor of a schema type. It is plain
	// data plus typed accessors that bind it to the generated struct.
	Node struct {
		Type, Label, Table string
		ID                 *Field
		Fields             []*Field // without the ID.
		FKs                []*Field // foreign-keys that are not standalone schema fields.
		Edges              []*Edge
		New                func(*Config) any
		Query              func(*Config) Querier
		Loaded             func(node any) []bool
		Selected           func(node any) *sql.SelectValues
		Columns            []string
		byName             map[string]*Field
	}
	// Field is the runtime descriptor of a schema field.
	Field struct {
		Name      string
		Type      field.Type
		Optional  bool
		Default   func() any
		Validator func(any) error
		scan      func() any
		assign    func(node, scanned any) error
		get       func(node any) (any, bool)
		set       func(node, v any)
	}
	// Edge is the runtime descriptor of a schema edge.
	Edge struct {
		Name    string
		Rel     sqlgraph.Rel
		Inverse bool
		Bidi    bool
		Table   string
		Columns []string
		Unique  bool
		Target  *Node
		// FK is the foreign-key field. It is defined on this node for edges that
		// own the foreign-key (M2O and inverse O2O), and on the target otherwise.
		FK     *Field
		index  int
		init   func(node any)
		assign func(node, neighbor any)
	}
	// FieldOption configures a field descriptor.
	FieldOption func(*Field)
)

// Bind completes the node descriptor. It is called once at package initialization.
func (n *Node) Bind(edges ...*Edge) *Node {
	n.byName = make(map[string]*Field, len(n.Fields)+len(n.FKs)+1)
	n.byName[n.ID.Name] = n.ID
	n.Columns = []string{n.ID.Name}
	for _, f := range n.Fields {
		n.byName[f.Name] = f
		n.Columns = append(n.Columns, f.Name)
	}
	for _, f := range n.FKs {
		n.byName[f.Name] = f
	}
	for i, e := range edges {
		e.index = i
	}
	n.Edges = edges
	return n
}

func (n *Node) edge(name string) *Edge {
	for _, e := range n.Edges {
		if e.Name == name {
			return e
		}
	}
	return nil
}

func (n *Node) idSpec() *sqlgraph.FieldSpec { return sqlgraph.NewFieldSpec(n.ID.Name, n.ID.Type) }

// scanValues returns the destinations for scanning the given columns.
func (n *Node) scanValues(columns []string) ([]any, error) {
	values := make([]any, len(columns))
	for i, c := range columns {
		if f, ok := n.byName[c]; ok {
			values[i] = f.scan()
		} else {
			values[i] = new(sql.UnknownType)
		}
	}
	return values, nil
}

// assignValues assigns the scanned values to the given node.
func (n *Node) assignValues(node any, columns []string, values []any) error {
	if m, k := len(values), len(columns); m < k {
		return fmt.Errorf("mismatch number of scan values: %d != %d", m, k)
	}
	for i, c := range columns {
		if f, ok := n.byName[c]; ok {
			if err := f.assign(node, values[i]); err != nil {
				return err
			}
		} else {
			n.Selected(node).Set(c, values[i])
		}
	}
	return nil
}

// String returns the string representation of the node.
func (n *Node) String(node any) string {
	var b strings.Builder
	id, _ := n.ID.get(node)
	fmt.Fprintf(&b, "%s(id=%v", n.Type, id)
	for _, f := range n.Fields {
		b.WriteString(", " + f.Name + "=")
		switch v, ok := f.get(node); {
		case !ok:
		default:
			if t, isTime := v.(time.Time); isTime {
				b.WriteString(t.Format(time.ANSIC))
			} else {
				fmt.Fprintf(&b, "%v", v)
			}
		}
	}
	b.WriteByte(')')
	return b.String()
}

// Default sets the default value of the field from the given variable.
func Default[V any](v *V) FieldOption {
	return func(f *Field) { f.Default = func() any { return *v } }
}

// Validator sets the field validator from the given variable.
func Validator[V any](fn *func(V) error) FieldOption {
	return func(f *Field) { f.Validator = func(v any) error { return (*fn)(v.(V)) } }
}

// Optional marks the field as optional on creation.
func Optional() FieldOption { return func(f *Field) { f.Optional = true } }

// F binds a non-nillable schema field to its struct field.
func F[N, V any](name string, typ field.Type, ptr func(N) *V, opts ...FieldOption) *Field {
	f := &Field{
		Name: name, Type: typ,
		scan:   scanType[V](),
		get:    func(n any) (any, bool) { return *ptr(n.(N)), true },
		set:    func(n, v any) { *ptr(n.(N)) = v.(V) },
		assign: func(n, s any) error { _, err := assignScanned(s, ptr(n.(N)), name); return err },
	}
	for _, opt := range opts {
		opt(f)
	}
	return f
}

// FN binds a nillable schema field (or a foreign-key) to its struct field.
func FN[N, V any](name string, typ field.Type, ptr func(N) **V, opts ...FieldOption) *Field {
	f := &Field{
		Name: name, Type: typ,
		scan: scanType[V](),
		get: func(n any) (any, bool) {
			if p := *ptr(n.(N)); p != nil {
				return *p, true
			}
			return nil, false
		},
		set: func(n, v any) { vv := v.(V); *ptr(n.(N)) = &vv },
		assign: func(n, s any) error {
			v := new(V)
			switch ok, err := assignScanned(s, v, name); {
			case err != nil:
				return err
			case ok:
				*ptr(n.(N)) = v
			}
			return nil
		},
	}
	for _, opt := range opts {
		opt(f)
	}
	return f
}

// scanType returns a function that allocates the scan destination for V.
// The real implementation selects the codec at generation time (one typed
// constructor per ent field type), so named Go types need no reflection.
func scanType[V any]() func() any {
	switch any((*V)(nil)).(type) {
	case *int, *int64:
		return func() any { return new(sql.NullInt64) }
	case *string:
		return func() any { return new(sql.NullString) }
	case *time.Time:
		return func() any { return new(sql.NullTime) }
	case *bool:
		return func() any { return new(sql.NullBool) }
	case *float64:
		return func() any { return new(sql.NullFloat64) }
	case *uuid.UUID:
		return func() any { return new(uuid.NullUUID) }
	default:
		panic(fmt.Sprintf("entrt: unsupported field type %T", (*V)(nil)))
	}
}

// assignScanned copies a scanned value to dst and reports if it was not NULL.
func assignScanned(scanned, dst any, name string) (bool, error) {
	switch s := scanned.(type) {
	case *sql.NullInt64:
		switch d := dst.(type) {
		case *int:
			*d = int(s.Int64)
			return s.Valid, nil
		case *int64:
			*d = s.Int64
			return s.Valid, nil
		}
	case *sql.NullString:
		if d, ok := dst.(*string); ok {
			*d = s.String
			return s.Valid, nil
		}
	case *sql.NullTime:
		if d, ok := dst.(*time.Time); ok {
			*d = s.Time
			return s.Valid, nil
		}
	case *sql.NullBool:
		if d, ok := dst.(*bool); ok {
			*d = s.Bool
			return s.Valid, nil
		}
	case *sql.NullFloat64:
		if d, ok := dst.(*float64); ok {
			*d = s.Float64
			return s.Valid, nil
		}
	case *uuid.NullUUID:
		if d, ok := dst.(*uuid.UUID); ok {
			*d = s.UUID
			return s.Valid, nil
		}
	}
	return false, fmt.Errorf("unexpected type %T for field %s", scanned, name)
}

// Many binds a non-unique edge to its field in the Edges struct.
func Many[N, E any](e Edge, ptr func(N) *[]E) *Edge {
	e.init = func(n any) { *ptr(n.(N)) = []E{} }
	e.assign = func(n, v any) { p := ptr(n.(N)); *p = append(*p, v.(E)) }
	return &e
}

// One binds a unique edge to its field in the Edges struct.
func One[N, E any](e Edge, ptr func(N) *E) *Edge {
	e.Unique = true
	e.assign = func(n, v any) { *ptr(n.(N)) = v.(E) }
	return &e
}

// spec returns the sqlgraph.EdgeSpec of the edge with the given target nodes.
func (e *Edge) spec(ids []ent.Value) *sqlgraph.EdgeSpec {
	columns := e.Columns
	spec := &sqlgraph.EdgeSpec{
		Rel: e.Rel, Inverse: e.Inverse, Table: e.Table, Columns: columns, Bidi: e.Bidi,
		Target: &sqlgraph.EdgeTarget{IDSpec: e.Target.idSpec()},
	}
	for _, id := range ids {
		spec.Target.Nodes = append(spec.Target.Nodes, driver.Value(id))
	}
	return spec
}

func (e *Edge) step(from *Node, v ...any) *sqlgraph.Step {
	return sqlgraph.NewStep(
		sqlgraph.From(from.Table, from.ID.Name, v...),
		sqlgraph.To(e.Target.Table, e.Target.ID.Name),
		sqlgraph.Edge(e.Rel, e.Inverse, e.Table, e.Columns...),
	)
}

// The errors below are shared by all generated packages. The generated
// package aliases them, so `ent.IsNotFound` and `*ent.NotFoundError` keep working.
type (
	NotFoundError    struct{ label string }
	NotSingularError struct{ label string }
	NotLoadedError   struct{ edge string }
	ValidationError  struct {
		Name string
		err  error
	}
	ConstraintError struct {
		msg  string
		wrap error
	}
)

func (e *NotFoundError) Error() string    { return "ent: " + e.label + " not found" }
func (e *NotSingularError) Error() string { return "ent: " + e.label + " not singular" }
func (e *NotLoadedError) Error() string   { return "ent: " + e.edge + " edge was not loaded" }
func (e *ValidationError) Error() string  { return e.err.Error() }
func (e *ValidationError) Unwrap() error  { return e.err }
func (e ConstraintError) Error() string   { return "ent: constraint failed: " + e.msg }
func (e *ConstraintError) Unwrap() error  { return e.wrap }

func NewNotLoadedError(edge string) error { return &NotLoadedError{edge: edge} }
func NewNotFoundError(label string) error { return &NotFoundError{label: label} }

func IsNotFound(err error) bool {
	var e *NotFoundError
	return errors.As(err, &e)
}

func constraintError(err error) error {
	if err != nil && sqlgraph.IsConstraintError(err) {
		return &ConstraintError{msg: err.Error(), wrap: err}
	}
	return err
}

// NewValidationError returns a validation error for the given field or edge.
func NewValidationError(name string, err error) error { return &ValidationError{Name: name, err: err} }
