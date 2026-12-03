// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

// Package fn is a SQL-only spike for typed functions over shared builder state.
package fn

import (
	"context"
	"fmt"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/entrt"
)

type selectorFunc = func(*sql.Selector)

// Client exposes the runtime config of a database client.
type Client interface{ RuntimeConfig() *entrt.Config }

type (
	Schema[N any, ID comparable] struct {
		node *entrt.Node
		mut  *entrt.MutationSchema
		new  func(*entrt.Config) N
		_    [0]func(N, ID)
	}
	Field[N, V any] struct {
		node *entrt.Node
		name string
		h    entrt.FieldHandle[V]
		_    [0]func(N)
	}
	Edge[N, M any, MID comparable] struct {
		name           string
		source, target *entrt.Node
		unique         bool
		h              entrt.EdgeHandle[MID]
		new            func(*entrt.Config) M
		_              [0]func(N, M)
	}
	Predicate[N any] struct {
		apply selectorFunc
		_     [0]func(N)
	}
	Order[N any] struct {
		apply selectorFunc
		_     [0]func(N)
	}
	Option[N any] struct {
		option
		_ [0]func(N)
	}
	Change[N any] struct {
		change
		_ [0]func(N)
	}
	Increment[N any]    Change[N]
	UpdateChange[N any] interface{ updateChange() Change[N] }
	// Source carries a typed query result without exposing builder methods.
	Source[N any, ID comparable] struct {
		q   *query
		new func(*entrt.Config) N
		_   [0]func(ID)
	}
)

type option struct {
	selector selectorFunc
	edge     string
	children []option
	limit    int
	kind     byte
}

type change struct {
	name  string
	value any
	apply func(*mutationState)
	add   bool
}

func (c Change[N]) updateChange() Change[N]    { return c }
func (c Increment[N]) updateChange() Change[N] { return Change[N](c) }

func NewSchema[N any, ID comparable](node *entrt.Node, alloc func(*entrt.Config) N, regs ...entrt.Registrar) Schema[N, ID] {
	node.Query = func(c *entrt.Config) entrt.Querier {
		q := newQuery(c, node)
		entrt.BindEager(q, alloc)
		return q
	}
	return Schema[N, ID]{node: node, new: alloc, mut: entrt.NewMutationSchema(node.Type, regs...)}
}

func FieldOf[N, V any](node *entrt.Node, name string) Field[N, V] {
	return Field[N, V]{node: node, name: name, h: entrt.MField[V](name)}
}

func NumOf[N any, V entrt.Number](node *entrt.Node, name string) Field[N, V] {
	return Field[N, V]{node: node, name: name, h: entrt.MNum[V](name).FieldHandle}
}

func EdgeOf[N, M any, MID comparable](source, target *entrt.Node, alloc func(*entrt.Config) M, name string, unique bool) Edge[N, M, MID] {
	h := entrt.MEdge[MID](name)
	if unique {
		h = entrt.MUniqueEdge[MID](name)
	}
	return Edge[N, M, MID]{name: name, source: source, target: target, new: alloc, unique: unique, h: h}
}

func RegisterField[N, V any](f Field[N, V]) entrt.Registrar { return f.h }
func RegisterEdge[N, M any, MID comparable](e Edge[N, M, MID]) entrt.Registrar {
	return e.h
}

func EQ[N, V any](f Field[N, V], v V) Predicate[N] {
	return Predicate[N]{apply: sql.FieldEQ(f.name, v)}
}

func In[N, V any](f Field[N, V], vs ...V) Predicate[N] {
	return Predicate[N]{apply: sql.FieldIn(f.name, vs...)}
}

func Asc[N, V any](f Field[N, V]) Order[N] {
	return Order[N]{apply: sql.OrderByField(f.name).ToFunc()}
}

func Desc[N, V any](f Field[N, V]) Order[N] {
	return Order[N]{apply: sql.OrderByField(f.name, sql.OrderDesc()).ToFunc()}
}

func Where[N any](p Predicate[N]) Option[N] {
	return Option[N]{option: option{kind: 'p', selector: p.apply}}
}

func OrderBy[N any](o Order[N]) Option[N] {
	return Option[N]{option: option{kind: 'o', selector: o.apply}}
}

func Limit[N any, ID comparable](_ Schema[N, ID], n int) Option[N] {
	return Option[N]{option: option{kind: 'l', limit: n}}
}

type query struct {
	entrt.Query[any, any, selectorFunc, selectorFunc, *query]
}

func newQuery(cfg *entrt.Config, node *entrt.Node) *query {
	q := &query{}
	entrt.InitSharedQuery(&q.Query, q, cfg, node)
	return q
}

func source[N any, ID comparable](q *query, alloc func(*entrt.Config) N, opts []Option[N]) Source[N, ID] {
	for _, opt := range opts {
		applyOption(q, opt.option)
	}
	return Source[N, ID]{q: q, new: alloc}
}

func options[N any](opts []Option[N]) []option {
	if len(opts) == 0 {
		return nil
	}
	r := make([]option, len(opts))
	for i, opt := range opts {
		r[i] = opt.option
	}
	return r
}

func applyOption(q *query, opt option) {
	switch opt.kind {
	case 'p':
		q.Where(opt.selector)
	case 'o':
		q.Order(opt.selector)
	case 'l':
		q.Limit(opt.limit)
	case 'e':
		entrt.With(q, opt.edge, func(target *query) {
			for _, child := range opt.children {
				applyOption(target, child)
			}
		})
	}
}

func From[N any, ID comparable](c Client, s Schema[N, ID], opts ...Option[N]) Source[N, ID] {
	return source[N, ID](newQuery(c.RuntimeConfig(), s.node), s.new, opts)
}

func Neighbors[N, M any, MID comparable](c Client, n N, e Edge[N, M, MID], opts ...Option[M]) Source[M, MID] {
	id := entrt.IDsOf[any](e.source, []N{n})[0]
	return source[M, MID](entrt.Neighbors[*query](c.RuntimeConfig(), e.source, e.name, id), e.new, opts)
}

func Traverse[N, M any, ID, MID comparable](from Source[N, ID], e Edge[N, M, MID], opts ...Option[M]) Source[M, MID] {
	return source[M, MID](entrt.Traverse[*query](from.q, e.name), e.new, opts)
}

func With[N, M any, MID comparable](e Edge[N, M, MID], opts ...Option[M]) Option[N] {
	return Option[N]{option: option{kind: 'e', edge: e.name, children: options(opts)}}
}

func All[N any, ID comparable](ctx context.Context, from Source[N, ID]) ([]N, error) {
	return entrt.AllNodes(ctx, from.q, from.new)
}

func Only[N any, ID comparable](ctx context.Context, from Source[N, ID]) (N, error) {
	return entrt.OnlyNode(ctx, from.q, from.new)
}

func GetID[N any, ID comparable](ctx context.Context, c Client, s Schema[N, ID], id ID) (N, error) {
	return Only(ctx, From(c, s, Where(Predicate[N]{apply: sql.FieldEQ(s.node.ID.Name, id)})))
}

func IDs[N any, ID comparable](ctx context.Context, from Source[N, ID]) ([]ID, error) {
	var ids []ID
	err := entrt.ScanIDs(ctx, from.q, &ids)
	return ids, err
}

func Count[N any, ID comparable](ctx context.Context, from Source[N, ID]) (int, error) {
	return from.q.Count(ctx)
}

func Pluck[N, V any, ID comparable](ctx context.Context, from Source[N, ID], f Field[N, V]) ([]V, error) {
	var (
		vs []V
		s  entrt.Select[struct{}]
	)
	entrt.InitSelect(&s, struct{}{}, from.q, f.name)
	err := s.Scan(ctx, &vs)
	return vs, err
}

type mutationState struct {
	entrt.Mutation[selectorFunc]
	entrt.NodeMutation[any, any]
	node *entrt.Node
}

type (
	// Mutation is the typed view passed to hooks registered on one schema.
	Mutation[N any, ID comparable] struct {
		raw *mutationState
		_   [0]func(N, ID)
	}
	Mutator[N any, ID comparable] func(context.Context, Mutation[N, ID]) (ent.Value, error)
	Hook[N any, ID comparable]    func(Mutator[N, ID]) Mutator[N, ID]
)

func Use[N any, ID comparable](c Client, s Schema[N, ID], hook Hook[N, ID]) {
	entrt.Use(c.RuntimeConfig(), s.node, func(next ent.Mutator) ent.Mutator {
		mutate := hook(func(ctx context.Context, m Mutation[N, ID]) (ent.Value, error) {
			return next.Mutate(ctx, m.raw)
		})
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			return mutate(ctx, Mutation[N, ID]{raw: m.(*mutationState)})
		})
	})
}

func UseAll(c Client, hooks ...ent.Hook) { entrt.Use(c.RuntimeConfig(), nil, hooks...) }

func InterceptAll(c Client, interceptors ...ent.Interceptor) {
	entrt.Intercept(c.RuntimeConfig(), nil, interceptors...)
}

// Intercept registers typed callbacks for node queries. Scalar queries bypass them.
func Intercept[N any, ID comparable](c Client, s Schema[N, ID], before func(context.Context, Source[N, ID]) error, after func(context.Context, []N) error) {
	var prepare func(context.Context, entrt.Querier) error
	if before != nil {
		prepare = func(ctx context.Context, q entrt.Querier) error {
			return before(ctx, Source[N, ID]{q: q.(*query), new: s.new})
		}
	}
	entrt.ObserveNodes(c.RuntimeConfig(), s.node, prepare, after)
}

// Apply adds options to a query, for example before an interceptor runs it.
func Apply[N any, ID comparable](s Source[N, ID], opts ...Option[N]) {
	for _, opt := range opts {
		applyOption(s.q, opt.option)
	}
}

func Op[N any, ID comparable](m Mutation[N, ID]) ent.Op { return m.raw.Op() }

func MutationID[N any, ID comparable](m Mutation[N, ID]) (id ID, ok bool) {
	v, ok := m.raw.ID()
	if ok {
		id = v.(ID)
	}
	return id, ok
}

func Get[N, V any, ID comparable](m Mutation[N, ID], f Field[N, V]) (V, bool) {
	return f.h.Get(m.raw)
}

func SetField[N, V any, ID comparable](m Mutation[N, ID], f Field[N, V], value V) error {
	return applyChange(m.raw, change{name: f.name, value: value})
}

func Set[N, V any](f Field[N, V], v V) Change[N] {
	return Change[N]{change: change{name: f.name, value: v}}
}

func Add[N any, V entrt.Number](f Field[N, V], v V) Increment[N] {
	return Increment[N]{change: change{name: f.name, value: v, add: true}}
}

func Link[N, M any, MID comparable](e Edge[N, M, MID], nodes ...M) Change[N] {
	return Change[N]{change: change{apply: func(m *mutationState) {
		ids := entrt.IDsOf[MID](e.target, nodes)
		if !e.unique {
			e.h.Add(m, ids...)
		} else {
			for _, id := range ids {
				e.h.Set(m, id)
			}
		}
	}}}
}

func mutation[N any, ID comparable](c Client, s Schema[N, ID], op ent.Op) *mutationState {
	m := &mutationState{Mutation: entrt.NewMutation[selectorFunc](op, s.mut), node: s.node}
	entrt.InitMutation(&m.NodeMutation, m, c.RuntimeConfig(), s.node)
	return m
}

func applyChange(m *mutationState, c change) error {
	switch {
	case c.apply != nil:
		c.apply(m)
		return nil
	case c.name == m.node.ID.Name && m.Op() != ent.OpCreate:
		return fmt.Errorf("cannot change ID field %s after creation", c.name)
	case c.add:
		return m.AddField(c.name, c.value)
	default:
		if err := m.ResetField(c.name); err != nil {
			return err
		}
		return m.SetField(c.name, c.value)
	}
}

func Create[N any, ID comparable](ctx context.Context, c Client, s Schema[N, ID], changes ...Change[N]) (n N, err error) {
	m := mutation(c, s, ent.OpCreate)
	for _, change := range changes {
		if err := applyChange(m, change.change); err != nil {
			return n, err
		}
	}
	return entrt.CreateTyped(ctx, m, s.new)
}

func Update[N any, ID comparable](ctx context.Context, c Client, s Schema[N, ID], p Predicate[N], changes ...UpdateChange[N]) (int, error) {
	m := mutation(c, s, ent.OpUpdate)
	for _, change := range changes {
		if err := applyChange(m, change.updateChange().change); err != nil {
			return 0, err
		}
	}
	var b entrt.Update[*mutationState, selectorFunc, struct{}]
	entrt.InitUpdate(&b, struct{}{}, m, entrt.Hooks(c.RuntimeConfig(), s.node))
	b.Where(p.apply)
	return b.Save(ctx)
}

func UpdateOne[N any, ID comparable](ctx context.Context, c Client, s Schema[N, ID], n N, changes ...UpdateChange[N]) (N, error) {
	m := mutation(c, s, ent.OpUpdateOne)
	for _, change := range changes {
		if err := applyChange(m, change.updateChange().change); err != nil {
			var zero N
			return zero, err
		}
	}
	entrt.SetMutationNode(&m.NodeMutation, any(n), entrt.IDsOf[any](s.node, []N{n})[0])
	return entrt.UpdateOneTyped(ctx, m, s.new)
}

func Delete[N any, ID comparable](ctx context.Context, c Client, s Schema[N, ID], p Predicate[N]) (int, error) {
	m := mutation(c, s, ent.OpDelete)
	var b entrt.Delete[*mutationState, selectorFunc, struct{}]
	entrt.InitDelete(&b, struct{}{}, m, entrt.Hooks(c.RuntimeConfig(), s.node))
	b.Where(p.apply)
	return b.Exec(ctx)
}
