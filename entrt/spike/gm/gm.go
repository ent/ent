// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

//go:build go1.27

// Package gm explores what Go 1.27 generic methods allow on top of entrt.
//
// A method can now declare its own type parameters. So one Set method can
// take a typed field handle and a value of the field's type, and one With
// method can take a typed edge handle and options for the query of the edge's
// target. The generated code then needs no builder types, and no method per
// field or per edge: it keeps the entity structs, the descriptors and the
// handles.
//
// The package is a spike. It covers create, query, eager loading, traversal,
// update, delete and hooks, on SQL only.
package gm

import (
	"context"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/entrt"
)

type (
	// Pred is a predicate on nodes of type N.
	Pred[N any] func(*sql.Selector)
	// Order is an ordering of nodes of type N.
	Order[N any] func(*sql.Selector)
)

// Field is the typed handle of a field of type V on nodes of type N.
type Field[N, V any] struct {
	Name string
	h    entrt.FieldHandle[V]
}

// FieldOf returns the handle of the field with the given column name.
func FieldOf[N, V any](name string) Field[N, V] {
	return Field[N, V]{Name: name, h: entrt.MField[V](name)}
}

// Registrar returns the mutation handle of the field.
func (f Field[N, V]) Registrar() entrt.Registrar { return f.h }

// EQ, NEQ, GT, LT and In return predicates on the field.
func (f Field[N, V]) EQ(v V) Pred[N]  { return Pred[N](sql.FieldEQ(f.Name, v)) }
func (f Field[N, V]) NEQ(v V) Pred[N] { return Pred[N](sql.FieldNEQ(f.Name, v)) }
func (f Field[N, V]) GT(v V) Pred[N]  { return Pred[N](sql.FieldGT(f.Name, v)) }
func (f Field[N, V]) LT(v V) Pred[N]  { return Pred[N](sql.FieldLT(f.Name, v)) }
func (f Field[N, V]) In(vs ...V) Pred[N] {
	return Pred[N](sql.FieldIn(f.Name, vs...))
}

// Asc and Desc return orderings by the field.
func (f Field[N, V]) Asc() Order[N] { return Order[N](sql.OrderByField(f.Name).ToFunc()) }
func (f Field[N, V]) Desc() Order[N] {
	return Order[N](sql.OrderByField(f.Name, sql.OrderDesc()).ToFunc())
}

// NumOf returns the handle of the numeric field with the given column name.
// Only handles made by NumOf support the Add operation of the update builders.
func NumOf[N any, V entrt.Number](name string) Field[N, V] {
	return Field[N, V]{Name: name, h: entrt.MNum[V](name).FieldHandle}
}

// Edge is the typed handle of an edge from nodes of type N to nodes of type M,
// whose identifiers have type MID.
type Edge[N, M any, MID comparable] struct {
	Name   string
	unique bool
	h      entrt.EdgeHandle[MID]
	target func() *entrt.Node
}

// EdgeOf returns the handle of the edge with the given name. The target is a
// function because the schemas of two types can refer to each other.
func EdgeOf[N, M any, MID comparable](name string, unique bool, target func() *entrt.Node) Edge[N, M, MID] {
	h := entrt.MEdge[MID](name)
	if unique {
		h = entrt.MUniqueEdge[MID](name)
	}
	return Edge[N, M, MID]{Name: name, unique: unique, h: h, target: target}
}

// Registrar returns the mutation handle of the edge.
func (e Edge[N, M, MID]) Registrar() entrt.Registrar { return e.h }

func (e Edge[N, M, MID]) link(m *entrt.Mutation[Pred[N]], ids ...MID) {
	if !e.unique {
		e.h.Add(m, ids...)
		return
	}
	for _, id := range ids {
		e.h.Set(m, id)
	}
}

// Schema binds the descriptor of a schema type to its Go types.
type Schema[N any, ID comparable] struct {
	node *entrt.Node
	mut  *entrt.MutationSchema
	id   Field[N, ID]
}

// NewSchema returns the schema of the given descriptor. It registers the
// query constructor of the descriptor, which traversals and eager loading use.
func NewSchema[N any, ID comparable](node *entrt.Node, handles ...interface{ Registrar() entrt.Registrar }) *Schema[N, ID] {
	rs := make([]entrt.Registrar, len(handles))
	for i, h := range handles {
		rs[i] = h.Registrar()
	}
	node.Query = func(c *entrt.Config) entrt.Querier { return newQuery[N, ID](c, node) }
	return &Schema[N, ID]{node: node, mut: entrt.NewMutationSchema(node.Type, rs...), id: FieldOf[N, ID](node.ID.Name)}
}

// Node returns the descriptor of the schema.
func (s *Schema[N, ID]) Node() *entrt.Node { return s.node }

// Mutation is the mutation of nodes of type N. Hooks receive it.
type Mutation[N any, ID comparable] struct {
	entrt.Mutation[Pred[N]]
	entrt.NodeMutation[N, ID]
}

func newMutation[N any, ID comparable](s *Schema[N, ID], cfg *entrt.Config, op ent.Op) *Mutation[N, ID] {
	m := &Mutation[N, ID]{Mutation: entrt.NewMutation[Pred[N]](op, s.mut)}
	entrt.InitMutation(&m.NodeMutation, m, cfg, s.node)
	return m
}

// Get returns the value the mutation sets for the field.
func (m *Mutation[N, ID]) Get[V any](f Field[N, V]) (V, bool) { return f.h.Get(m) }

// Set sets the value of the field.
func (m *Mutation[N, ID]) Set[V any](f Field[N, V], v V) { f.h.Set(m, v) }

// Client creates the builders of one schema type.
type Client[N any, ID comparable] struct {
	cfg entrt.Config
	s   *Schema[N, ID]
}

// NewClient returns the client of the given schema.
func NewClient[N any, ID comparable](cfg entrt.Config, s *Schema[N, ID]) *Client[N, ID] {
	return &Client[N, ID]{cfg: cfg, s: s}
}

// Use adds mutation hooks for the schema type.
func (c *Client[N, ID]) Use(hooks ...ent.Hook) { entrt.Use(&c.cfg, c.s.node, hooks...) }

// Intercept adds query interceptors for the schema type.
func (c *Client[N, ID]) Intercept(inters ...ent.Interceptor) {
	entrt.Intercept(&c.cfg, c.s.node, inters...)
}

func (c *Client[N, ID]) hooks() []ent.Hook { return entrt.Hooks(&c.cfg, c.s.node) }

// Query returns a query builder.
func (c *Client[N, ID]) Query() *Query[N, ID] { return newQuery[N, ID](&c.cfg, c.s.node) }

// Get returns the node with the given identifier.
func (c *Client[N, ID]) Get(ctx context.Context, id ID) (N, error) {
	return c.Query().Where(c.s.id.EQ(id)).Only(ctx)
}

// QueryEdge returns a query for the neighbors of the node over the edge.
func (c *Client[N, ID]) QueryEdge[M any, MID comparable](n N, e Edge[N, M, MID]) *Query[M, MID] {
	id := entrt.IDsOf[ID](c.s.node, []N{n})[0]
	return entrt.Neighbors[*Query[M, MID]](&c.cfg, c.s.node, e.Name, id)
}

// Create returns a create builder.
func (c *Client[N, ID]) Create() *Create[N, ID] {
	b := &Create[N, ID]{}
	entrt.InitCreate(&b.Create, newMutation(c.s, &c.cfg, ent.OpCreate), c.hooks())
	return b
}

// Update returns an update builder for the nodes that match its predicates.
func (c *Client[N, ID]) Update() *Update[N, ID] {
	b := &Update[N, ID]{}
	entrt.InitUpdate(&b.Update, b, newMutation(c.s, &c.cfg, ent.OpUpdate), c.hooks())
	return b
}

// UpdateOne returns an update builder for the given node.
func (c *Client[N, ID]) UpdateOne(n N) *UpdateOne[N, ID] {
	m := newMutation(c.s, &c.cfg, ent.OpUpdateOne)
	entrt.SetMutationNode(&m.NodeMutation, n, entrt.IDsOf[ID](c.s.node, []N{n})[0])
	b := &UpdateOne[N, ID]{}
	entrt.InitUpdateOne(&b.UpdateOne, b, m, c.hooks())
	return b
}

// Delete returns a delete builder for the nodes that match its predicates.
func (c *Client[N, ID]) Delete() *Delete[N, ID] {
	b := &Delete[N, ID]{}
	entrt.InitDelete(&b.Delete, b, newMutation(c.s, &c.cfg, ent.OpDelete), c.hooks())
	return b
}

// Query is the query builder of nodes of type N. Where, Order, Limit, All,
// Only, Count and the other untyped methods are promoted from entrt.Query.
type Query[N any, ID comparable] struct {
	entrt.Query[N, ID, Pred[N], Order[N], *Query[N, ID]]
}

func newQuery[N any, ID comparable](cfg *entrt.Config, node *entrt.Node) *Query[N, ID] {
	q := &Query[N, ID]{}
	entrt.InitQuery(&q.Query, q, cfg, node)
	return q
}

// With eager-loads the edge. The options configure the query of its target.
func (q *Query[N, ID]) With[M any, MID comparable](e Edge[N, M, MID], opts ...func(*Query[M, MID])) *Query[N, ID] {
	entrt.With(q, e.Name, opts...)
	return q
}

// QueryEdge chains the query on the edge.
func (q *Query[N, ID]) QueryEdge[M any, MID comparable](e Edge[N, M, MID]) *Query[M, MID] {
	return entrt.Traverse[*Query[M, MID]](q, e.Name)
}

// Pluck returns the values of one field of the nodes that match the query.
func (q *Query[N, ID]) Pluck[V any](ctx context.Context, f Field[N, V]) ([]V, error) {
	var (
		vs []V
		s  = &selection{}
	)
	err := entrt.InitSelect(&s.Select, s, q, f.Name).Scan(ctx, &vs)
	return vs, err
}

type selection struct{ entrt.Select[*selection] }

// Create is the create builder of nodes of type N. Save and Exec are promoted.
type Create[N any, ID comparable] struct {
	entrt.Create[N, *Mutation[N, ID], *Create[N, ID]]
}

// Set sets the value of the field.
func (c *Create[N, ID]) Set[V any](f Field[N, V], v V) *Create[N, ID] {
	f.h.Set(c.Mutation(), v)
	return c
}

// Link connects the new node to the given nodes over the edge.
func (c *Create[N, ID]) Link[M any, MID comparable](e Edge[N, M, MID], nodes ...M) *Create[N, ID] {
	e.link(&c.Mutation().Mutation, entrt.IDsOf[MID](e.target(), nodes)...)
	return c
}

// Update is the update builder of nodes of type N. Where and Save are promoted.
type Update[N any, ID comparable] struct {
	entrt.Update[*Mutation[N, ID], Pred[N], *Update[N, ID]]
}

// Set sets the value of the field.
func (u *Update[N, ID]) Set[V any](f Field[N, V], v V) *Update[N, ID] {
	f.h.Reset(u.Mutation())
	f.h.Set(u.Mutation(), v)
	return u
}

// Add adds the value to the numeric field.
func (u *Update[N, ID]) Add[V entrt.Number](f Field[N, V], v V) *Update[N, ID] {
	if err := u.Mutation().AddField(f.Name, v); err != nil {
		panic(err)
	}
	return u
}

// UpdateOne is the update builder of one node of type N. Save is promoted.
type UpdateOne[N any, ID comparable] struct {
	entrt.UpdateOne[N, *Mutation[N, ID], Pred[N], *UpdateOne[N, ID]]
}

// Set sets the value of the field.
func (u *UpdateOne[N, ID]) Set[V any](f Field[N, V], v V) *UpdateOne[N, ID] {
	f.h.Reset(u.Mutation())
	f.h.Set(u.Mutation(), v)
	return u
}

// Add adds the value to the numeric field.
func (u *UpdateOne[N, ID]) Add[V entrt.Number](f Field[N, V], v V) *UpdateOne[N, ID] {
	if err := u.Mutation().AddField(f.Name, v); err != nil {
		panic(err)
	}
	return u
}

// Link connects the node to the given nodes over the edge.
func (u *UpdateOne[N, ID]) Link[M any, MID comparable](e Edge[N, M, MID], nodes ...M) *UpdateOne[N, ID] {
	e.link(&u.Mutation().Mutation, entrt.IDsOf[MID](e.target(), nodes)...)
	return u
}

// Delete is the delete builder of nodes of type N. Where and Exec are promoted.
type Delete[N any, ID comparable] struct {
	entrt.Delete[*Mutation[N, ID], Pred[N], *Delete[N, ID]]
}
