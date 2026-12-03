// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package entrt

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"iter"
	"math"
	"reflect"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqlgraph"
	"github.com/google/uuid"
)

type (
	// AggregateFunc applies an aggregation step on the group-by traversal/selector.
	AggregateFunc func(*sql.Selector) string
	// queryHook describes an internal hook for the query spec.
	queryHook func(context.Context, *sqlgraph.QuerySpec)
	// Querier is implemented by every generated query builder.
	Querier interface{ queryState() *qstate }
	// qstate is the type-erased state of a query builder. Everything that does
	// not appear in a method signature of the generated builder lives here.
	qstate struct {
		cfg        *Config
		node       *Node
		ctx        *ent.QueryContext
		order      []func(*sql.Selector)
		predicates []func(*sql.Selector)
		inters     []ent.Interceptor
		with       []*qstate // indexed like node.Edges.
		withFKs    bool
		sql        *sql.Selector
		path       func(context.Context) (*sql.Selector, error)
		self       ent.Query
		// run executes the query through the interceptors of the builder and
		// returns the nodes type-erased. It is installed by the typed builder.
		run func(context.Context, ...queryHook) ([]any, error)
		// runEager retains the typed slice and erases only elements at the join boundary.
		runEager func(context.Context, *qstate, ...queryHook) (rowSet, error)
	}
)

type rowSet struct {
	len int
	all iter.Seq2[int, any]
}

func rowsOf[N any](nodes []N) rowSet {
	return rowSet{len(nodes), func(yield func(int, any) bool) {
		for i, n := range nodes {
			if !yield(i, n) {
				return
			}
		}
	}}
}

func (q *qstate) eagerRows(ctx context.Context, hooks ...queryHook) (rowSet, error) {
	if q.runEager != nil {
		return q.runEager(ctx, q, hooks...)
	}
	nodes, err := q.run(ctx, hooks...)
	return rowsOf(nodes), err
}

func (q *qstate) queryState() *qstate { return q }

func setContextOp(ctx context.Context, qc *ent.QueryContext, op string) context.Context {
	if ent.QueryFromContext(ctx) == nil {
		qc.Op = op
		ctx = ent.NewQueryContext(ctx, qc)
	}
	return ctx
}

func (q *qstate) prepare(ctx context.Context) error {
	for _, inter := range q.inters {
		if inter == nil {
			return errors.New("ent: uninitialized interceptor (forgotten import ent/runtime?)")
		}
		if trv, ok := inter.(ent.Traverser); ok {
			if err := trv.Traverse(ctx, q.self); err != nil {
				return err
			}
		}
	}
	for _, f := range q.ctx.Fields {
		if _, ok := q.node.byName[f]; !ok {
			return &ValidationError{Name: f, err: fmt.Errorf("ent: invalid field %q for query", f)}
		}
	}
	if q.path != nil {
		prev, err := q.path(ctx)
		if err != nil {
			return err
		}
		q.sql = prev
	}
	return nil
}

func apply(fns []func(*sql.Selector)) func(*sql.Selector) {
	if len(fns) == 0 {
		return nil
	}
	return func(s *sql.Selector) {
		for _, fn := range fns {
			fn(s)
		}
	}
}

func (q *qstate) spec() *sqlgraph.QuerySpec {
	spec := sqlgraph.NewQuerySpec(q.node.Table, q.node.Columns, q.node.idSpec())
	spec.From = q.sql
	if unique := q.ctx.Unique; unique != nil {
		spec.Unique = *unique
	} else if q.path != nil {
		spec.Unique = true
	}
	if fields := q.ctx.Fields; len(fields) > 0 {
		spec.Node.Columns = append(make([]string, 0, len(fields)+1), q.node.ID.Name)
		for _, f := range fields {
			if f != q.node.ID.Name {
				spec.Node.Columns = append(spec.Node.Columns, f)
			}
		}
	}
	spec.Predicate, spec.Order = apply(q.predicates), apply(q.order)
	if limit := q.ctx.Limit; limit != nil {
		spec.Limit = *limit
	}
	if offset := q.ctx.Offset; offset != nil {
		spec.Offset = *offset
	}
	return spec
}

func (q *qstate) selector(context.Context) *sql.Selector {
	builder := sql.Dialect(q.cfg.driver.Dialect())
	t1 := builder.Table(q.node.Table)
	columns := q.ctx.Fields
	if len(columns) == 0 {
		columns = q.node.Columns
	}
	selector := builder.Select(t1.Columns(columns...)...).From(t1)
	if q.sql != nil {
		selector = q.sql
		selector.Select(selector.Columns(columns...)...)
	}
	if q.ctx.Unique != nil && *q.ctx.Unique {
		selector.Distinct()
	}
	for _, p := range q.predicates {
		p(selector)
	}
	for _, p := range q.order {
		p(selector)
	}
	if offset := q.ctx.Offset; offset != nil {
		selector.Offset(*offset).Limit(math.MaxInt32)
	}
	if limit := q.ctx.Limit; limit != nil {
		selector.Limit(*limit)
	}
	return selector
}

// nodes queries the nodes and eager-loads their edges.
func (q *qstate) nodes(ctx context.Context, hooks ...queryHook) ([]any, error) {
	return queryRows(ctx, q, q.node.New, hooks...)
}

func queryRows[N any](ctx context.Context, q *qstate, newNode func(*Config) N, hooks ...queryHook) ([]N, error) {
	var (
		nodes   = []N{}
		spec    = q.spec()
		withFKs = q.withFKs
		loaded  = make([]bool, len(q.node.Edges))
	)
	for i, e := range q.node.Edges {
		if i < len(q.with) && q.with[i] != nil {
			loaded[i] = true
			withFKs = withFKs || e.FK != nil && e.ownFK() && isFK(q.node, e.FK)
		}
	}
	if withFKs {
		for _, fk := range q.node.FKs {
			spec.Node.Columns = append(spec.Node.Columns, fk.Name)
		}
	}
	spec.ScanValues = q.node.scanValues
	spec.Assign = func(columns []string, values []any) error {
		n := newNode(q.cfg)
		nodes = append(nodes, n)
		copy(q.node.Loaded(n), loaded)
		return q.node.assignValues(n, columns, values)
	}
	for _, h := range hooks {
		h(ctx, spec)
	}
	if err := sqlgraph.QueryNodes(ctx, q.cfg.driver, spec); err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nodes, nil
	}
	var owners rowSet
	for i, e := range q.node.Edges {
		if i < len(q.with) && q.with[i] != nil {
			if owners.all == nil {
				owners = rowsOf(nodes)
			}
			if err := q.load(ctx, e, q.with[i], owners); err != nil {
				return nil, err
			}
		}
	}
	return nodes, nil
}

// AllNodes runs a typed node query without copying rows out of an erased slice.
func AllNodes[N any](ctx context.Context, q Querier, alloc func(*Config) N) ([]N, error) {
	return allNodes(ctx, q, alloc, ent.OpQueryAll)
}

// OnlyNode returns one typed node or a cardinality error.
func OnlyNode[N any](ctx context.Context, q Querier, alloc func(*Config) N) (N, error) {
	st := q.queryState()
	limit := 2
	st.ctx.Limit = &limit
	nodes, err := allNodes(ctx, q, alloc, ent.OpQueryOnly)
	if err != nil {
		return zero[N](), err
	}
	switch len(nodes) {
	case 1:
		return nodes[0], nil
	case 0:
		return zero[N](), &NotFoundError{st.node.Label}
	default:
		return zero[N](), &NotSingularError{st.node.Label}
	}
}

func allNodes[N any](ctx context.Context, q Querier, alloc func(*Config) N, op string) ([]N, error) {
	st := q.queryState()
	ctx = setContextOp(ctx, st.ctx, op)
	if err := st.prepare(ctx); err != nil {
		return nil, err
	}
	return runRows(ctx, st, func(ctx context.Context, root *qstate) ([]N, error) {
		return queryRows(ctx, root, alloc)
	})
}

func isFK(n *Node, f *Field) bool {
	for _, fk := range n.FKs {
		if fk == f {
			return true
		}
	}
	return false
}

// ownFK reports if the foreign-key of the edge resides in the table of the edge owner.
func (e *Edge) ownFK() bool {
	return e.Rel == sqlgraph.M2O || e.Rel == sqlgraph.O2O && e.Inverse
}

// load eager-loads the given edge for the nodes. One implementation
// per relation kind replaces a generated function per edge.
func (q *qstate) load(ctx context.Context, e *Edge, tq *qstate, nodes rowSet) error {
	if e.init != nil {
		for _, n := range nodes.all {
			e.init(n)
		}
	}
	switch {
	case e.Rel == sqlgraph.M2M:
		return q.loadM2M(ctx, e, tq, nodes)
	case e.ownFK():
		byFK := make(map[any][]any)
		ids := make([]any, 0, nodes.len)
		for _, n := range nodes.all {
			fk, ok := e.FK.get(n)
			if !ok {
				continue
			}
			if _, seen := byFK[fk]; !seen {
				ids = append(ids, fk)
			}
			byFK[fk] = append(byFK[fk], n)
		}
		if len(ids) == 0 {
			return nil
		}
		tq.predicates = append(tq.predicates, sql.FieldIn(e.Target.ID.Name, ids...))
		neighbors, err := tq.eagerRows(ctx)
		if err != nil {
			return err
		}
		for _, nb := range neighbors.all {
			id, _ := e.Target.ID.get(nb)
			owners, ok := byFK[id]
			if !ok {
				return fmt.Errorf(`unexpected foreign-key %q returned %v`, e.FK.Name, id)
			}
			for _, n := range owners {
				e.assign(n, nb)
			}
		}
		return nil
	default:
		byID := make(map[any]any, nodes.len)
		fks := make([]driver.Value, 0, nodes.len)
		for _, n := range nodes.all {
			id, _ := q.node.ID.get(n)
			fks = append(fks, id)
			byID[id] = n
		}
		tq.withFKs = tq.withFKs || isFK(e.Target, e.FK)
		column := e.Columns[0]
		tq.predicates = append(tq.predicates, func(s *sql.Selector) {
			s.Where(sql.InValues(s.C(column), fks...))
		})
		neighbors, err := tq.eagerRows(ctx)
		if err != nil {
			return err
		}
		for _, nb := range neighbors.all {
			fk, ok := e.FK.get(nb)
			if !ok {
				id, _ := e.Target.ID.get(nb)
				return fmt.Errorf(`foreign-key %q is nil for node %v`, e.FK.Name, id)
			}
			n, ok := byID[fk]
			if !ok {
				return fmt.Errorf(`unexpected referenced foreign-key %q returned %v`, e.FK.Name, fk)
			}
			e.assign(n, nb)
		}
		return nil
	}
}

func (q *qstate) loadM2M(ctx context.Context, e *Edge, tq *qstate, nodes rowSet) error {
	var (
		edgeIDs = make([]driver.Value, nodes.len)
		byID    = make(map[any]any, nodes.len)
		nids    = make(map[any]map[any]struct{})
		in, out = 1, 0 // join-table columns of the target and of this node.
	)
	if e.Inverse {
		in, out = 0, 1
	}
	for i, n := range nodes.all {
		id, _ := q.node.ID.get(n)
		edgeIDs[i], byID[id] = id, n
	}
	tq.predicates = append(tq.predicates, func(s *sql.Selector) {
		joinT := sql.Table(e.Table)
		s.Join(joinT).On(s.C(e.Target.ID.Name), joinT.C(e.Columns[in]))
		s.Where(sql.InValues(joinT.C(e.Columns[out]), edgeIDs...))
		columns := s.SelectedColumns()
		s.Select(joinT.C(e.Columns[out]))
		s.AppendSelect(columns...)
		s.SetDistinct(false)
	})
	if err := tq.prepare(ctx); err != nil {
		return err
	}
	neighbors, err := tq.eagerRows(ctx, func(_ context.Context, spec *sqlgraph.QuerySpec) {
		assign, values := spec.Assign, spec.ScanValues
		spec.ScanValues = func(columns []string) ([]any, error) {
			vs, err := values(columns[1:])
			if err != nil {
				return nil, err
			}
			return append([]any{q.node.ID.scan()}, vs...), nil
		}
		spec.Assign = func(columns []string, vs []any) error {
			outV, inV := scannedValue(vs[0]), scannedValue(vs[1])
			if nids[inV] == nil {
				nids[inV] = map[any]struct{}{byID[outV]: {}}
				return assign(columns[1:], vs[1:])
			}
			nids[inV][byID[outV]] = struct{}{}
			return nil
		}
	})
	if err != nil {
		return err
	}
	for _, nb := range neighbors.all {
		id, _ := e.Target.ID.get(nb)
		owners, ok := nids[id]
		if !ok {
			return fmt.Errorf(`unexpected %q node returned %v`, e.Name, id)
		}
		for n := range owners {
			e.assign(n, nb)
		}
	}
	return nil
}

// scannedValue returns the Go value of a scanned ID. The real implementation
// uses the ID codec of the node instead of a switch.
func scannedValue(v any) any {
	switch v := v.(type) {
	case *sql.NullInt64:
		return int(v.Int64)
	case *sql.NullString:
		return v.String
	case *uuid.NullUUID:
		return v.UUID
	default:
		return v
	}
}

func (q *qstate) count(ctx context.Context) (int, error) {
	spec := q.spec()
	spec.Node.Columns = q.ctx.Fields
	if len(q.ctx.Fields) > 0 {
		spec.Unique = q.ctx.Unique != nil && *q.ctx.Unique
	}
	return sqlgraph.CountNodes(ctx, q.cfg.driver, spec)
}

// only returns the single node of the query, type-erased.
func (q *qstate) only(ctx context.Context) (any, error) {
	limit := 2
	q.ctx.Limit = &limit
	ctx = setContextOp(ctx, q.ctx, ent.OpQueryOnly)
	if err := q.prepare(ctx); err != nil {
		return nil, err
	}
	nodes, err := q.run(ctx)
	if err != nil {
		return nil, err
	}
	switch len(nodes) {
	case 1:
		return nodes[0], nil
	case 0:
		return nil, &NotFoundError{q.node.Label}
	default:
		return nil, &NotSingularError{q.node.Label}
	}
}

// ids scans the IDs of the query to v.
func (q *qstate) ids(ctx context.Context, v any) error {
	if q.ctx.Unique == nil && q.path != nil {
		unique := true
		q.ctx.Unique = &unique
	}
	q.ctx.Fields = append(q.ctx.Fields, q.node.ID.Name)
	ctx = setContextOp(ctx, q.ctx, ent.OpQueryIDs)
	if err := q.prepare(ctx); err != nil {
		return err
	}
	return scanWithInterceptors(ctx, q, v, func(ctx context.Context, root *qstate, v any) error {
		return scanSelector(ctx, root, root.selector(ctx), v)
	})
}

// ScanIDs scans the identifiers of a query into a slice of the schema's ID type.
func ScanIDs(ctx context.Context, q Querier, v any) error { return q.queryState().ids(ctx, v) }

func scanSelector(ctx context.Context, q *qstate, selector *sql.Selector, v any) error {
	if err := selector.Err(); err != nil {
		return err
	}
	rows := &sql.Rows{}
	query, args := selector.Query()
	if err := q.cfg.driver.Query(ctx, query, args, rows); err != nil {
		return err
	}
	defer rows.Close()
	return sql.ScanSlice(rows, v)
}

func withInterceptors[V any](ctx context.Context, q ent.Query, qr ent.Querier, inters []ent.Interceptor) (v V, err error) {
	for i := len(inters) - 1; i >= 0; i-- {
		qr = inters[i].Intercept(qr)
	}
	rv, err := qr.Query(ctx, q)
	if err != nil {
		return v, err
	}
	vt, ok := rv.(V)
	if !ok {
		return v, fmt.Errorf("unexpected type %T returned from %T. expected type: %T", rv, q, v)
	}
	return vt, nil
}

// scanWithInterceptors runs a scan (Select, GroupBy, IDs) through the interceptors.
func scanWithInterceptors(ctx context.Context, root *qstate, v any, scan func(context.Context, *qstate, any) error) error {
	rv := reflect.ValueOf(v)
	var qr ent.Querier = ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
		query, ok := q.(Querier)
		if !ok {
			return nil, fmt.Errorf("unexpected query type %T", q)
		}
		if err := scan(ctx, query.queryState(), v); err != nil {
			return nil, err
		}
		if k := rv.Kind(); k == reflect.Pointer && rv.Elem().CanInterface() {
			return rv.Elem().Interface(), nil
		}
		return v, nil
	})
	for i := len(root.inters) - 1; i >= 0; i-- {
		qr = root.inters[i].Intercept(qr)
	}
	vv, err := qr.Query(ctx, root.self)
	if err != nil {
		return err
	}
	switch rv2 := reflect.ValueOf(vv); {
	case rv.IsNil(), rv2.IsNil(), rv.Kind() != reflect.Pointer:
	case rv.Type() == rv2.Type():
		rv.Elem().Set(rv2.Elem())
	case rv.Elem().Type() == rv2.Type():
		rv.Elem().Set(rv2)
	}
	return nil
}

// Query is the builder for querying T entities. The generated builder embeds it
// and adds the methods that are named after schema edges.
type Query[N any, ID any, P, O ~func(*sql.Selector), Q ent.Query] struct {
	qstate
	this Q
}

// InitQuery initializes the builder.
func InitQuery[N any, ID any, P, O ~func(*sql.Selector), Q ent.Query](q *Query[N, ID, P, O, Q], self Q, cfg *Config, node *Node) {
	q.qstate = qstate{
		cfg: cfg, node: node, self: self,
		ctx:    &ent.QueryContext{Type: node.Type},
		inters: Interceptors(cfg, node),
	}
	q.this = self
	q.bind()
}

// bind installs the typed runner, so that interceptors observe []N values.
func (q *Query[N, ID, P, O, Q]) bind() {
	st := &q.qstate
	st.run = func(ctx context.Context, hooks ...queryHook) ([]any, error) {
		var erased []any
		qr := ent.QuerierFunc(func(ctx context.Context, qq ent.Query) (ent.Value, error) {
			query, ok := qq.(Querier)
			if !ok {
				return nil, fmt.Errorf("unexpected query type %T", qq)
			}
			nodes, err := query.queryState().nodes(ctx, hooks...)
			if err != nil {
				return nil, err
			}
			erased = nodes
			typed := make([]N, len(nodes))
			for i := range nodes {
				typed[i] = nodes[i].(N)
			}
			return typed, nil
		})
		typed, err := withInterceptors[[]N](ctx, st.self, qr, st.inters)
		if err != nil {
			return nil, err
		}
		// An interceptor may replace the nodes.
		if len(typed) != len(erased) {
			erased = make([]any, len(typed))
		}
		for i := range typed {
			erased[i] = typed[i]
		}
		return erased, nil
	}
}

// InitSharedQuery initializes the function API's shared query state.
func InitSharedQuery[N any, ID any, P, O ~func(*sql.Selector), Q ent.Query](q *Query[N, ID, P, O, Q], self Q, cfg *Config, node *Node) {
	q.qstate = qstate{
		cfg: cfg, node: node, self: self,
		ctx: &ent.QueryContext{Type: node.Type}, inters: Interceptors(cfg, node),
	}
	q.this = self
}

// BindEager installs a node type's eager query runner without a typed builder.
func BindEager[N any](q Querier, alloc func(*Config) N) {
	q.queryState().runEager = func(ctx context.Context, st *qstate, hooks ...queryHook) (rowSet, error) {
		nodes, err := runRows(ctx, st, func(ctx context.Context, root *qstate) ([]N, error) {
			return queryRows(ctx, root, alloc, hooks...)
		})
		return rowsOf(nodes), err
	}
}

// QueryConfig returns the config of the query.
func QueryConfig(q Querier) *Config { return q.queryState().cfg }

// Traverse returns a query on the given edge of the "from" query.
func Traverse[Q Querier](from Querier, edge string) Q {
	fs, e := from.queryState(), from.queryState().node.edge(edge)
	to := e.Target.Query(fs.cfg)
	to.queryState().path = func(ctx context.Context) (*sql.Selector, error) {
		if err := fs.prepare(ctx); err != nil {
			return nil, err
		}
		selector := fs.selector(ctx)
		if err := selector.Err(); err != nil {
			return nil, err
		}
		return sqlgraph.SetNeighbors(fs.cfg.driver.Dialect(), e.step(fs.node, selector)), nil
	}
	return to.(Q)
}

// Neighbors returns a query for the neighbors of the node with the given id.
func Neighbors[Q Querier](cfg *Config, node *Node, edge string, id any) Q {
	e := node.edge(edge)
	to := e.Target.Query(cfg)
	to.queryState().path = func(context.Context) (*sql.Selector, error) {
		return sqlgraph.Neighbors(cfg.driver.Dialect(), e.step(node, id)), nil
	}
	return to.(Q)
}

// With tells the "from" query to eager-load the given edge.
// The options configure the query builder of the edge.
func With[Q Querier](from Querier, edge string, opts ...func(Q)) {
	fs := from.queryState()
	e := fs.node.edge(edge)
	to := e.Target.Query(fs.cfg)
	for _, opt := range opts {
		opt(to.(Q))
	}
	if fs.with == nil {
		fs.with = make([]*qstate, len(fs.node.Edges))
	}
	fs.with[e.index] = to.queryState()
}

// CloneQuery returns a duplicate of the query builder, including all associated steps.
func CloneQuery[Q Querier](q Q) Q { return q.queryState().clone().self.(Q) }

func (q *qstate) clone() *qstate {
	c := q.node.Query(q.cfg).queryState()
	c.ctx = q.ctx.Clone()
	c.order = append([]func(*sql.Selector){}, q.order...)
	c.predicates = append([]func(*sql.Selector){}, q.predicates...)
	c.inters = append([]ent.Interceptor{}, q.inters...)
	c.withFKs, c.sql, c.path = q.withFKs, q.sql.Clone(), q.path
	for i, w := range q.with {
		if w != nil {
			if c.with == nil {
				c.with = make([]*qstate, len(q.with))
			}
			c.with[i] = w.clone()
		}
	}
	return c
}

// Where adds a new predicate for the builder.
func (q *Query[N, ID, P, O, Q]) Where(ps ...P) Q {
	for _, p := range ps {
		q.predicates = append(q.predicates, p)
	}
	return q.this
}

// Limit the number of records to be returned by this query.
func (q *Query[N, ID, P, O, Q]) Limit(limit int) Q { q.ctx.Limit = &limit; return q.this }

// Offset to start from.
func (q *Query[N, ID, P, O, Q]) Offset(offset int) Q { q.ctx.Offset = &offset; return q.this }

// Unique configures the query builder to filter duplicate records on query.
// By default, unique is set to true, and can be disabled using this method.
func (q *Query[N, ID, P, O, Q]) Unique(unique bool) Q { q.ctx.Unique = &unique; return q.this }

// Order specifies how the records should be ordered.
func (q *Query[N, ID, P, O, Q]) Order(o ...O) Q {
	for _, fn := range o {
		q.order = append(q.order, fn)
	}
	return q.this
}

// First returns the first entity from the query.
// Returns a *NotFoundError when no entity was found.
func (q *Query[N, ID, P, O, Q]) First(ctx context.Context) (_ N, _ error) {
	q.Limit(1)
	nodes, err := q.All(setContextOp(ctx, q.ctx, ent.OpQueryFirst))
	if err != nil {
		return zero[N](), err
	}
	if len(nodes) == 0 {
		return zero[N](), &NotFoundError{q.node.Label}
	}
	return nodes[0], nil
}

// FirstX is like First, but panics if an error occurs.
func (q *Query[N, ID, P, O, Q]) FirstX(ctx context.Context) N {
	node, err := q.First(ctx)
	if err != nil && !IsNotFound(err) {
		panic(err)
	}
	return node
}

// FirstID returns the first entity ID from the query.
// Returns a *NotFoundError when no ID was found.
func (q *Query[N, ID, P, O, Q]) FirstID(ctx context.Context) (id ID, err error) {
	q.Limit(1)
	ids, err := q.IDs(setContextOp(ctx, q.ctx, ent.OpQueryFirstID))
	if err != nil {
		return id, err
	}
	if len(ids) == 0 {
		return id, &NotFoundError{q.node.Label}
	}
	return ids[0], nil
}

// FirstIDX is like FirstID, but panics if an error occurs.
func (q *Query[N, ID, P, O, Q]) FirstIDX(ctx context.Context) ID {
	id, err := q.FirstID(ctx)
	if err != nil && !IsNotFound(err) {
		panic(err)
	}
	return id
}

// Only returns a single entity found by the query, ensuring it only returns one.
// Returns a *NotSingularError when more than one entity is found.
// Returns a *NotFoundError when no entities are found.
func (q *Query[N, ID, P, O, Q]) Only(ctx context.Context) (_ N, _ error) {
	q.Limit(2)
	nodes, err := q.All(setContextOp(ctx, q.ctx, ent.OpQueryOnly))
	if err != nil {
		return zero[N](), err
	}
	switch len(nodes) {
	case 1:
		return nodes[0], nil
	case 0:
		return zero[N](), &NotFoundError{q.node.Label}
	default:
		return zero[N](), &NotSingularError{q.node.Label}
	}
}

// OnlyX is like Only, but panics if an error occurs.
func (q *Query[N, ID, P, O, Q]) OnlyX(ctx context.Context) N { return must(q.Only(ctx)) }

// OnlyID is like Only, but returns the only entity ID in the query.
// Returns a *NotSingularError when more than one ID is found.
// Returns a *NotFoundError when no entities are found.
func (q *Query[N, ID, P, O, Q]) OnlyID(ctx context.Context) (id ID, err error) {
	q.Limit(2)
	ids, err := q.IDs(setContextOp(ctx, q.ctx, ent.OpQueryOnlyID))
	if err != nil {
		return id, err
	}
	switch len(ids) {
	case 1:
		return ids[0], nil
	case 0:
		return id, &NotFoundError{q.node.Label}
	default:
		return id, &NotSingularError{q.node.Label}
	}
}

// OnlyIDX is like OnlyID, but panics if an error occurs.
func (q *Query[N, ID, P, O, Q]) OnlyIDX(ctx context.Context) ID { return must(q.OnlyID(ctx)) }

// All executes the query and returns a list of entities.
func (q *Query[N, ID, P, O, Q]) All(ctx context.Context) ([]N, error) {
	ctx = setContextOp(ctx, q.ctx, ent.OpQueryAll)
	if err := q.prepare(ctx); err != nil {
		return nil, err
	}
	nodes, err := q.run(ctx)
	if err != nil {
		return nil, err
	}
	typed := make([]N, len(nodes))
	for i := range nodes {
		typed[i] = nodes[i].(N)
	}
	return typed, nil
}

// AllX is like All, but panics if an error occurs.
func (q *Query[N, ID, P, O, Q]) AllX(ctx context.Context) []N { return must(q.All(ctx)) }

// IDs executes the query and returns a list of entity IDs.
func (q *Query[N, ID, P, O, Q]) IDs(ctx context.Context) (ids []ID, err error) {
	if err := q.ids(ctx, &ids); err != nil {
		return nil, err
	}
	return ids, nil
}

// IDsX is like IDs, but panics if an error occurs.
func (q *Query[N, ID, P, O, Q]) IDsX(ctx context.Context) []ID { return must(q.IDs(ctx)) }

// Count returns the count of the given query.
func (q *Query[N, ID, P, O, Q]) Count(ctx context.Context) (int, error) {
	ctx = setContextOp(ctx, q.ctx, ent.OpQueryCount)
	if err := q.prepare(ctx); err != nil {
		return 0, err
	}
	qr := ent.QuerierFunc(func(ctx context.Context, qq ent.Query) (ent.Value, error) {
		query, ok := qq.(Querier)
		if !ok {
			return nil, fmt.Errorf("unexpected query type %T", qq)
		}
		return query.queryState().count(ctx)
	})
	return withInterceptors[int](ctx, q.self, qr, q.inters)
}

// CountX is like Count, but panics if an error occurs.
func (q *Query[N, ID, P, O, Q]) CountX(ctx context.Context) int { return must(q.Count(ctx)) }

// Exist returns true if the query has elements in the graph.
func (q *Query[N, ID, P, O, Q]) Exist(ctx context.Context) (bool, error) {
	ctx = setContextOp(ctx, q.ctx, ent.OpQueryExist)
	switch _, err := q.FirstID(ctx); {
	case IsNotFound(err):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("ent: check existence: %w", err)
	default:
		return true, nil
	}
}

// ExistX is like Exist, but panics if an error occurs.
func (q *Query[N, ID, P, O, Q]) ExistX(ctx context.Context) bool { return must(q.Exist(ctx)) }

// selector is embedded by the Select and GroupBy builders.
type selector struct {
	label string
	flds  *[]string
	fns   []AggregateFunc
	scan  func(context.Context, any) error
}

// ScanX is like Scan, but panics if an error occurs.
func (s *selector) ScanX(ctx context.Context, v any) { must(0, s.scan(ctx, v)) }

func scanOne[V any](ctx context.Context, s *selector, name string) ([]V, error) {
	if len(*s.flds) > 1 {
		return nil, fmt.Errorf("ent: %s is not achievable when selecting more than 1 field", name)
	}
	var v []V
	if err := s.scan(ctx, &v); err != nil {
		return nil, err
	}
	return v, nil
}

func one[V any](s *selector, name string, v []V, err error) (_ V, _ error) {
	var zero V
	switch {
	case err != nil:
		return zero, err
	case len(v) == 1:
		return v[0], nil
	case len(v) == 0:
		return zero, &NotFoundError{s.label}
	default:
		return zero, fmt.Errorf("ent: %s returned %d results when one was expected", name, len(v))
	}
}

// Strings returns list of strings from a selector. It is only allowed when selecting one field.
func (s *selector) Strings(ctx context.Context) ([]string, error) {
	return scanOne[string](ctx, s, "Strings")
}
func (s *selector) StringsX(ctx context.Context) []string { return must(s.Strings(ctx)) }
func (s *selector) String(ctx context.Context) (string, error) {
	v, err := s.Strings(ctx)
	return one(s, "Strings", v, err)
}
func (s *selector) StringX(ctx context.Context) string { return must(s.String(ctx)) }

// Ints returns list of ints from a selector. It is only allowed when selecting one field.
func (s *selector) Ints(ctx context.Context) ([]int, error) { return scanOne[int](ctx, s, "Ints") }
func (s *selector) IntsX(ctx context.Context) []int         { return must(s.Ints(ctx)) }
func (s *selector) Int(ctx context.Context) (int, error) {
	v, err := s.Ints(ctx)
	return one(s, "Ints", v, err)
}
func (s *selector) IntX(ctx context.Context) int { return must(s.Int(ctx)) }

// Float64s returns list of float64s from a selector. It is only allowed when selecting one field.
func (s *selector) Float64s(ctx context.Context) ([]float64, error) {
	return scanOne[float64](ctx, s, "Float64s")
}
func (s *selector) Float64sX(ctx context.Context) []float64 { return must(s.Float64s(ctx)) }
func (s *selector) Float64(ctx context.Context) (float64, error) {
	v, err := s.Float64s(ctx)
	return one(s, "Float64s", v, err)
}
func (s *selector) Float64X(ctx context.Context) float64 { return must(s.Float64(ctx)) }

// Bools returns list of bools from a selector. It is only allowed when selecting one field.
func (s *selector) Bools(ctx context.Context) ([]bool, error) { return scanOne[bool](ctx, s, "Bools") }
func (s *selector) BoolsX(ctx context.Context) []bool         { return must(s.Bools(ctx)) }
func (s *selector) Bool(ctx context.Context) (bool, error) {
	v, err := s.Bools(ctx)
	return one(s, "Bools", v, err)
}
func (s *selector) BoolX(ctx context.Context) bool { return must(s.Bool(ctx)) }

// Select is the builder for selecting fields of entities.
type Select[S any] struct {
	selector
	root *qstate
	this S
}

// InitSelect initializes the Select builder of the given query with the given fields.
func InitSelect[S any](s *Select[S], self S, q Querier, fields ...string) S {
	root := q.queryState()
	root.ctx.Fields = append(root.ctx.Fields, fields...)
	s.root, s.this = root, self
	s.label, s.flds, s.scan = root.node.Label, &root.ctx.Fields, s.Scan
	return self
}

// Aggregate adds the given aggregation functions to the selector query.
func (s *Select[S]) Aggregate(fns ...AggregateFunc) S { s.fns = append(s.fns, fns...); return s.this }

// Scan applies the selector query and scans the result into the given value.
func (s *Select[S]) Scan(ctx context.Context, v any) error {
	ctx = setContextOp(ctx, s.root.ctx, ent.OpQuerySelect)
	if err := s.root.prepare(ctx); err != nil {
		return err
	}
	return scanWithInterceptors(ctx, s.root, v, func(ctx context.Context, root *qstate, v any) error {
		selector := root.selector(ctx)
		aggregation := make([]string, 0, len(s.fns))
		for _, fn := range s.fns {
			aggregation = append(aggregation, fn(selector))
		}
		switch n := len(*s.flds); {
		case n == 0 && len(aggregation) > 0:
			selector.Select(aggregation...)
		case n != 0 && len(aggregation) > 0:
			selector.AppendSelect(aggregation...)
		}
		return scanSelector(ctx, root, selector, v)
	})
}

// GroupBy is the group-by builder for entities.
type GroupBy[G any] struct {
	selector
	root *qstate
	this G
}

// InitGroupBy initializes the GroupBy builder of the given query with the given fields.
func InitGroupBy[G any](g *GroupBy[G], self G, q Querier, fields ...string) G {
	root := q.queryState()
	root.ctx.Fields = fields
	g.root, g.this = root, self
	g.label, g.flds, g.scan = root.node.Label, &root.ctx.Fields, g.Scan
	return self
}

// Aggregate adds the given aggregation functions to the group-by query.
func (g *GroupBy[G]) Aggregate(fns ...AggregateFunc) G { g.fns = append(g.fns, fns...); return g.this }

// Scan applies the selector query and scans the result into the given value.
func (g *GroupBy[G]) Scan(ctx context.Context, v any) error {
	ctx = setContextOp(ctx, g.root.ctx, ent.OpQueryGroupBy)
	if err := g.root.prepare(ctx); err != nil {
		return err
	}
	return scanWithInterceptors(ctx, g.root, v, func(ctx context.Context, root *qstate, v any) error {
		selector := root.selector(ctx).Select()
		aggregation := make([]string, 0, len(g.fns))
		for _, fn := range g.fns {
			aggregation = append(aggregation, fn(selector))
		}
		if len(selector.SelectedColumns()) == 0 {
			columns := make([]string, 0, len(*g.flds)+len(g.fns))
			for _, f := range *g.flds {
				columns = append(columns, selector.C(f))
			}
			selector.Select(append(columns, aggregation...)...)
		}
		selector.GroupBy(selector.Columns(*g.flds...)...)
		return scanSelector(ctx, root, selector, v)
	})
}

// IDsOf returns the IDs of the given nodes.
func IDsOf[ID, N any](n *Node, nodes []N) []ID {
	ids := make([]ID, len(nodes))
	for i := range nodes {
		id, _ := n.ID.get(nodes[i])
		ids[i] = id.(ID)
	}
	return ids
}

func zero[V any]() (v V) { return v }
