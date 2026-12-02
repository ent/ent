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
	Schema[N any] struct {
		node *entrt.Node
		mut  *entrt.MutationSchema
		_    [0]func(N)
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
		apply func(*query)
		_     [0]func(N)
	}
	Change[N any] struct {
		apply func(*Mutation) error
		_     [0]func(N)
	}
	// Source carries a typed query result without exposing builder methods.
	Source[N any] struct {
		q *query
		_ [0]func(N)
	}
)

func NewSchema[N any](node *entrt.Node, regs ...entrt.Registrar) Schema[N] {
	bindQuery(node)
	return Schema[N]{node: node, mut: entrt.NewMutationSchema(node.Type, regs...)}
}

func bindQuery(node *entrt.Node) {
	node.Query = func(c *entrt.Config) entrt.Querier { return newQuery(c, node) }
}

func FieldOf[N, V any](node *entrt.Node, name string) Field[N, V] {
	return Field[N, V]{node: node, name: name, h: entrt.MField[V](name)}
}

func NumOf[N any, V entrt.Number](node *entrt.Node, name string) Field[N, V] {
	return Field[N, V]{node: node, name: name, h: entrt.MNum[V](name).FieldHandle}
}

func EdgeOf[N, M any, MID comparable](source, target *entrt.Node, name string, unique bool) Edge[N, M, MID] {
	h := entrt.MEdge[MID](name)
	if unique {
		h = entrt.MUniqueEdge[MID](name)
	}
	return Edge[N, M, MID]{name: name, source: source, target: target, unique: unique, h: h}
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
	return Option[N]{apply: func(q *query) { q.Where(p.apply) }}
}

func OrderBy[N any](o Order[N]) Option[N] {
	return Option[N]{apply: func(q *query) { q.Order(o.apply) }}
}

func Limit[N any](_ Schema[N], n int) Option[N] {
	return Option[N]{apply: func(q *query) { q.Limit(n) }}
}

type query struct {
	entrt.Query[any, int, selectorFunc, selectorFunc, *query]
}

func newQuery(cfg *entrt.Config, node *entrt.Node) *query {
	q := &query{}
	entrt.InitQuery(&q.Query, q, cfg, node)
	return q
}

func source[N any](q *query, opts []Option[N]) Source[N] {
	for _, opt := range opts {
		opt.apply(q)
	}
	return Source[N]{q: q}
}

func From[N any](c Client, s Schema[N], opts ...Option[N]) Source[N] {
	return source(newQuery(c.RuntimeConfig(), s.node), opts)
}

func Neighbors[N, M any, MID comparable](c Client, n N, e Edge[N, M, MID], opts ...Option[M]) Source[M] {
	id := entrt.IDsOf[any](e.source, []N{n})[0]
	return source(entrt.Neighbors[*query](c.RuntimeConfig(), e.source, e.name, id), opts)
}

func Traverse[N, M any, MID comparable](from Source[N], e Edge[N, M, MID], opts ...Option[M]) Source[M] {
	return source(entrt.Traverse[*query](from.q, e.name), opts)
}

func With[N, M any, MID comparable](e Edge[N, M, MID], opts ...Option[M]) Option[N] {
	return Option[N]{apply: func(q *query) {
		entrt.With(q, e.name, func(target *query) { source(target, opts) })
	}}
}

func All[N any](ctx context.Context, from Source[N]) ([]N, error) {
	nodes, err := from.q.All(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]N, len(nodes))
	for i, n := range nodes {
		result[i] = n.(N)
	}
	return result, nil
}

func Only[N any](ctx context.Context, from Source[N]) (N, error) {
	n, err := from.q.Only(ctx)
	return result[N](n, err)
}

func Count[N any](ctx context.Context, from Source[N]) (int, error) { return from.q.Count(ctx) }

func Pluck[N, V any](ctx context.Context, from Source[N], f Field[N, V]) ([]V, error) {
	var (
		vs []V
		s  entrt.Select[struct{}]
	)
	entrt.InitSelect(&s, struct{}{}, from.q, f.name)
	err := s.Scan(ctx, &vs)
	return vs, err
}

// Mutation is the one mutation type received by hooks for every schema.
type Mutation struct {
	entrt.Mutation[selectorFunc]
	entrt.NodeMutation[any, any]
	node *entrt.Node
}

type (
	Mutator func(context.Context, *Mutation) (ent.Value, error)
	Hook    func(Mutator) Mutator
)

func Use[N any](c Client, s Schema[N], hook Hook) {
	entrt.Use(c.RuntimeConfig(), s.node, func(next ent.Mutator) ent.Mutator {
		mutate := hook(func(ctx context.Context, m *Mutation) (ent.Value, error) {
			return next.Mutate(ctx, m)
		})
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			return mutate(ctx, m.(*Mutation))
		})
	})
}

func Get[N, V any](m *Mutation, f Field[N, V]) (v V, ok bool) {
	if m.node != f.node {
		return v, false
	}
	return f.h.Get(m)
}

func Set[N, V any](f Field[N, V], v V) Change[N] {
	return Change[N]{apply: func(m *Mutation) error {
		if f.name == f.node.ID.Name && m.Op() != ent.OpCreate {
			return fmt.Errorf("cannot change ID field %s after creation", f.name)
		}
		f.h.Reset(m)
		f.h.Set(m, v)
		return nil
	}}
}

func Add[N any, V entrt.Number](f Field[N, V], v V) Change[N] {
	return Change[N]{apply: func(m *Mutation) error {
		if m.Op() == ent.OpCreate {
			return fmt.Errorf("cannot add to field %s during creation", f.name)
		}
		return m.AddField(f.name, v)
	}}
}

func Link[N, M any, MID comparable](e Edge[N, M, MID], nodes ...M) Change[N] {
	return Change[N]{apply: func(m *Mutation) error {
		ids := entrt.IDsOf[MID](e.target, nodes)
		if !e.unique {
			e.h.Add(m, ids...)
		} else {
			for _, id := range ids {
				e.h.Set(m, id)
			}
		}
		return nil
	}}
}

func mutation[N any](c Client, s Schema[N], op ent.Op, changes []Change[N]) (*Mutation, error) {
	m := &Mutation{Mutation: entrt.NewMutation[selectorFunc](op, s.mut), node: s.node}
	entrt.InitMutation(&m.NodeMutation, m, c.RuntimeConfig(), s.node)
	for _, change := range changes {
		if err := change.apply(m); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func Create[N any](ctx context.Context, c Client, s Schema[N], changes ...Change[N]) (N, error) {
	m, err := mutation(c, s, ent.OpCreate, changes)
	if err != nil {
		return result[N](nil, err)
	}
	var b entrt.Create[any, *Mutation, struct{}]
	entrt.InitCreate(&b, m, entrt.Hooks(c.RuntimeConfig(), s.node))
	n, err := b.Save(ctx)
	return result[N](n, err)
}

func Update[N any](ctx context.Context, c Client, s Schema[N], p Predicate[N], changes ...Change[N]) (int, error) {
	m, err := mutation(c, s, ent.OpUpdate, changes)
	if err != nil {
		return 0, err
	}
	var b entrt.Update[*Mutation, selectorFunc, struct{}]
	entrt.InitUpdate(&b, struct{}{}, m, entrt.Hooks(c.RuntimeConfig(), s.node))
	b.Where(p.apply)
	return b.Save(ctx)
}

func UpdateOne[N any](ctx context.Context, c Client, s Schema[N], n N, changes ...Change[N]) (N, error) {
	m, err := mutation(c, s, ent.OpUpdateOne, changes)
	if err != nil {
		return result[N](nil, err)
	}
	entrt.SetMutationNode(&m.NodeMutation, any(n), entrt.IDsOf[any](s.node, []N{n})[0])
	var b entrt.UpdateOne[any, *Mutation, selectorFunc, struct{}]
	entrt.InitUpdateOne(&b, struct{}{}, m, entrt.Hooks(c.RuntimeConfig(), s.node))
	v, err := b.Save(ctx)
	return result[N](v, err)
}

func Delete[N any](ctx context.Context, c Client, s Schema[N], p Predicate[N]) (int, error) {
	m, err := mutation(c, s, ent.OpDelete, nil)
	if err != nil {
		return 0, err
	}
	var b entrt.Delete[*Mutation, selectorFunc, struct{}]
	entrt.InitDelete(&b, struct{}{}, m, entrt.Hooks(c.RuntimeConfig(), s.node))
	b.Where(p.apply)
	return b.Exec(ctx)
}

func result[N any](n any, err error) (v N, _ error) {
	if err != nil {
		return v, err
	}
	if typed, ok := n.(N); ok {
		return typed, nil
	}
	return v, fmt.Errorf("unexpected result type %T; want %T", n, v)
}
