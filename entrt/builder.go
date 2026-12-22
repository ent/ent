// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package entrt

import (
	"context"
	"errors"
	"fmt"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqlgraph"
	"entgo.io/ent/schema/field"
)

// mutate runs exec with the hooks of the builder. The terminal mutator
// executes with the mutation it receives from the chain.
func mutate(ctx context.Context, m NodeMut, hooks []ent.Hook, exec func(context.Context, NodeMut) (ent.Value, error)) (ent.Value, error) {
	if len(hooks) == 0 {
		return exec(ctx, m)
	}
	var mut ent.Mutator = ent.MutateFunc(func(ctx context.Context, mm ent.Mutation) (ent.Value, error) {
		nm, ok := mm.(NodeMut)
		if !ok {
			return nil, fmt.Errorf("unexpected mutation type %T", mm)
		}
		return exec(ctx, nm)
	})
	for i := len(hooks) - 1; i >= 0; i-- {
		if hooks[i] == nil {
			return nil, errors.New("ent: uninitialized hook (forgotten import ent/runtime?)")
		}
		mut = hooks[i](mut)
	}
	return mut.Mutate(ctx, m)
}

func typed[V any](v ent.Value, err error, m ent.Mutation) (V, error) {
	var zero V
	if err != nil {
		return zero, err
	}
	nv, ok := v.(V)
	if !ok {
		return zero, fmt.Errorf("unexpected node type %T returned from %T", v, m)
	}
	return nv, nil
}

func must[V any](v V, err error) V {
	if err != nil {
		panic(err)
	}
	return v
}

// check runs the required-field checks and the validators on the mutation.
func check(node *Node, m ent.Mutation, create bool) error {
	if create && node.ID.Type == field.TypeUUID {
		if _, ok := m.Field(node.ID.Name); !ok {
			return &ValidationError{Name: node.ID.Name, err: fmt.Errorf(`ent: missing required ID for %s`, node.Type)}
		}
	}
	for _, f := range node.Fields {
		v, ok := m.Field(f.Name)
		if !ok {
			if create && !f.Optional {
				return &ValidationError{Name: f.Name, err: fmt.Errorf(`ent: missing required field "%s.%s"`, node.Type, f.Name)}
			}
			continue
		}
		if f.Validator != nil {
			if err := f.Validator(v); err != nil {
				return &ValidationError{Name: f.Name, err: fmt.Errorf(`ent: validator failed for field "%s.%s": %w`, node.Type, f.Name, err)}
			}
		}
	}
	return nil
}

func defaults(node *Node, m ent.Mutation) {
	if node.ID.Default != nil {
		if _, ok := m.Field(node.ID.Name); !ok {
			_ = m.SetField(node.ID.Name, node.ID.Default())
		}
	}
	for _, f := range node.Fields {
		if _, ok := m.Field(f.Name); !ok && f.Default != nil {
			_ = m.SetField(f.Name, f.Default())
		}
	}
}

// createSpec returns the new node and its creation spec.
func createSpec(m NodeMut) (any, *sqlgraph.CreateSpec) {
	ns := m.nodeState()
	n := ns.node.New(ns.cfg)
	return n, createSpecFor(m, n)
}

func createSpecFor(m NodeMut, n any) *sqlgraph.CreateSpec {
	var (
		ns   = m.nodeState()
		node = ns.node
		spec = sqlgraph.NewCreateSpec(node.Table, node.idSpec())
	)
	if node.ID.Type == field.TypeUUID {
		spec.ID.Value, _ = m.Field(node.ID.Name)
	}
	for _, f := range node.Fields {
		if v, ok := m.Field(f.Name); ok {
			spec.SetField(f.Name, f.Type, v)
			f.set(n, v)
		}
	}
	for _, e := range node.Edges {
		if ids := m.AddedIDs(e.Name); len(ids) > 0 {
			spec.Edges = append(spec.Edges, e.spec(ids))
		}
	}
	return spec
}

// created records the database ID on the node and its mutation.
func created(m NodeMut, n any, spec *sqlgraph.CreateSpec) error {
	ns := m.nodeState()
	if ns.node.ID.Type == field.TypeUUID {
		ns.node.ID.set(n, spec.ID.Value)
	} else if spec.ID.Value != nil {
		if err := ns.node.ID.assign(n, &sql.NullInt64{Int64: spec.ID.Value.(int64), Valid: true}); err != nil {
			return err
		}
	}
	ns.id, _ = ns.node.ID.get(n)
	ns.done = true
	return nil
}

func createNode(ctx context.Context, m NodeMut) (ent.Value, error) {
	ns := m.nodeState()
	if err := check(ns.node, m, true); err != nil {
		return nil, err
	}
	n, spec := createSpec(m)
	if err := sqlgraph.CreateNode(ctx, ns.cfg.driver, spec); err != nil {
		return nil, constraintError(err)
	}
	return n, created(m, n, spec)
}

// Create is the builder for creating a T entity.
type Create[N any, M NodeMut, B any] struct {
	mutation M
	hooks    []ent.Hook
}

// InitCreate initializes the builder.
func InitCreate[N any, M NodeMut, B any](c *Create[N, M, B], m M, hooks []ent.Hook) {
	c.mutation, c.hooks = m, hooks
}

// Mutation returns the mutation object of the builder.
func (c *Create[N, M, B]) Mutation() M { return c.mutation }

// Save creates the entity in the database.
func (c *Create[N, M, B]) Save(ctx context.Context) (N, error) {
	defaults(c.mutation.nodeState().node, c.mutation)
	v, err := mutate(ctx, c.mutation, c.hooks, createNode)
	return typed[N](v, err, c.mutation)
}

// SaveX calls Save and panics if Save returns an error.
func (c *Create[N, M, B]) SaveX(ctx context.Context) N { return must(c.Save(ctx)) }

// Exec executes the query.
func (c *Create[N, M, B]) Exec(ctx context.Context) error { _, err := c.Save(ctx); return err }

// ExecX is like Exec, but panics if an error occurs.
func (c *Create[N, M, B]) ExecX(ctx context.Context) { must(0, c.Exec(ctx)) }

// CreateBuilder is implemented by the generated create builders.
type CreateBuilder interface {
	createState() (NodeMut, []ent.Hook)
}

// DeleteBuilder is implemented by the generated delete builders.
type DeleteBuilder[P ~func(*sql.Selector), D any, M NodeMut] interface {
	Where(...P) D
	Exec(context.Context) (int, error)
	deleteState() M
}

// CreateBulk is the builder for creating many T entities in bulk.
type CreateBulk[N any, M NodeMut, C CreateBuilder] struct {
	cfg      *Config
	err      error
	builders []C
}

func (c *Create[N, M, B]) createState() (NodeMut, []ent.Hook) { return c.mutation, c.hooks }

// InitCreateBulk initializes the builder.
func InitCreateBulk[N any, M NodeMut, C CreateBuilder](c *CreateBulk[N, M, C], cfg *Config, err error, builders []C) {
	c.cfg, c.err, c.builders = cfg, err, builders
}

// Save creates the entities in the database.
func (c *CreateBulk[N, M, C]) Save(ctx context.Context) ([]N, error) {
	if c.err != nil {
		return nil, c.err
	}
	var (
		specs    = make([]*sqlgraph.CreateSpec, len(c.builders))
		nodes    = make([]N, len(c.builders))
		mutators = make([]ent.Mutator, len(c.builders))
		muts     = make([]NodeMut, len(c.builders))
	)
	for i := range c.builders {
		m, hooks := c.builders[i].createState()
		muts[i] = m
		defaults(m.nodeState().node, m)
		var mut ent.Mutator = ent.MutateFunc(func(ctx context.Context, mm ent.Mutation) (ent.Value, error) {
			nm, ok := mm.(NodeMut)
			if !ok {
				return nil, fmt.Errorf("unexpected mutation type %T", mm)
			}
			if err := check(nm.nodeState().node, nm, true); err != nil {
				return nil, err
			}
			n, spec := createSpec(nm)
			nodes[i], specs[i] = n.(N), spec
			var err error
			if i < len(mutators)-1 {
				_, err = mutators[i+1].Mutate(ctx, muts[i+1])
			} else {
				err = constraintError(sqlgraph.BatchCreate(ctx, c.cfg.driver, &sqlgraph.BatchCreateSpec{Nodes: specs}))
			}
			if err != nil {
				return nil, err
			}
			return nodes[i], created(nm, n, spec)
		})
		for j := len(hooks) - 1; j >= 0; j-- {
			mut = hooks[j](mut)
		}
		mutators[i] = mut
	}
	if len(mutators) > 0 {
		if _, err := mutators[0].Mutate(ctx, muts[0]); err != nil {
			return nil, err
		}
	}
	return nodes, nil
}

// SaveX is like Save, but panics if an error occurs.
func (c *CreateBulk[N, M, C]) SaveX(ctx context.Context) []N { return must(c.Save(ctx)) }

// Exec executes the query.
func (c *CreateBulk[N, M, C]) Exec(ctx context.Context) error { _, err := c.Save(ctx); return err }

// ExecX is like Exec, but panics if an error occurs.
func (c *CreateBulk[N, M, C]) ExecX(ctx context.Context) { must(0, c.Exec(ctx)) }

// updateSpec returns the update spec of the mutation.
func updateSpec(m NodeMut) (*sqlgraph.UpdateSpec, error) {
	node := m.nodeState().node
	if err := check(node, m, false); err != nil {
		return nil, err
	}
	spec := sqlgraph.NewUpdateSpec(node.Table, node.Columns, node.idSpec())
	spec.Predicate = m.predicate()
	for _, f := range node.Fields {
		if v, ok := m.Field(f.Name); ok {
			spec.SetField(f.Name, f.Type, v)
		}
		if v, ok := m.AddedField(f.Name); ok {
			spec.AddField(f.Name, f.Type, v)
		}
		if m.FieldCleared(f.Name) {
			spec.ClearField(f.Name, f.Type)
		}
	}
	for _, e := range node.Edges {
		cleared := m.EdgeCleared(e.Name)
		if cleared {
			spec.Edges.Clear = append(spec.Edges.Clear, e.spec(nil))
		}
		if ids := m.RemovedIDs(e.Name); len(ids) > 0 && !cleared {
			spec.Edges.Clear = append(spec.Edges.Clear, e.spec(ids))
		}
		if ids := m.AddedIDs(e.Name); len(ids) > 0 {
			spec.Edges.Add = append(spec.Edges.Add, e.spec(ids))
		}
	}
	return spec, nil
}

func updateError(node *Node, err error) error {
	var nf *sqlgraph.NotFoundError
	if errors.As(err, &nf) {
		return &NotFoundError{node.Label}
	}
	return constraintError(err)
}

func updateNodes(ctx context.Context, m NodeMut) (ent.Value, error) {
	ns := m.nodeState()
	spec, err := updateSpec(m)
	if err != nil {
		return 0, err
	}
	n, err := sqlgraph.UpdateNodes(ctx, ns.cfg.driver, spec)
	if err != nil {
		return 0, updateError(ns.node, err)
	}
	ns.done = true
	return n, nil
}

func updateNode(fields []string) func(context.Context, NodeMut) (ent.Value, error) {
	return func(ctx context.Context, m NodeMut) (ent.Value, error) {
		ns := m.nodeState()
		n := ns.node.New(ns.cfg)
		if err := updateNodeInto(ctx, m, fields, n); err != nil {
			return nil, err
		}
		return n, nil
	}
}

func updateNodeInto(ctx context.Context, m NodeMut, fields []string, n any) error {
	ns := m.nodeState()
	spec, err := updateSpec(m)
	if err != nil {
		return err
	}
	if ns.id == nil {
		return &ValidationError{Name: "id", err: fmt.Errorf(`ent: missing "%s.id" for update`, ns.node.Type)}
	}
	spec.Node.ID.Value = ns.id
	if len(fields) > 0 {
		spec.Node.Columns = []string{ns.node.ID.Name}
		for _, f := range fields {
			if _, ok := ns.node.byName[f]; !ok {
				return &ValidationError{Name: f, err: fmt.Errorf("ent: invalid field %q for query", f)}
			}
			if f != ns.node.ID.Name {
				spec.Node.Columns = append(spec.Node.Columns, f)
			}
		}
	}
	spec.ScanValues = ns.node.scanValues
	spec.Assign = func(columns []string, values []any) error { return ns.node.assignValues(n, columns, values) }
	if err := sqlgraph.UpdateNode(ctx, ns.cfg.driver, spec); err != nil {
		return updateError(ns.node, err)
	}
	ns.done = true
	return nil
}

// Update is the builder for updating T entities.
type Update[M NodeMut, P ~func(*sql.Selector), B any] struct {
	mutation M
	hooks    []ent.Hook
	self     B
}

// InitUpdate initializes the builder.
func InitUpdate[M NodeMut, P ~func(*sql.Selector), B any](u *Update[M, P, B], self B, m M, hooks []ent.Hook) {
	u.mutation, u.hooks, u.self = m, hooks, self
}

func where[P ~func(*sql.Selector)](m ent.Mutation, ps []P) {
	w := m.(interface{ WhereP(...func(*sql.Selector)) })
	for _, p := range ps {
		w.WhereP(p)
	}
}

// Where appends a list predicates to the builder.
func (u *Update[M, P, B]) Where(ps ...P) B { where(u.mutation, ps); return u.self }

// Mutation returns the mutation object of the builder.
func (u *Update[M, P, B]) Mutation() M { return u.mutation }

// Save executes the query and returns the number of nodes affected by the update operation.
func (u *Update[M, P, B]) Save(ctx context.Context) (int, error) {
	v, err := mutate(ctx, u.mutation, u.hooks, updateNodes)
	return typed[int](v, err, u.mutation)
}

// SaveX is like Save, but panics if an error occurs.
func (u *Update[M, P, B]) SaveX(ctx context.Context) int { return must(u.Save(ctx)) }

// Exec executes the query.
func (u *Update[M, P, B]) Exec(ctx context.Context) error { _, err := u.Save(ctx); return err }

// ExecX is like Exec, but panics if an error occurs.
func (u *Update[M, P, B]) ExecX(ctx context.Context) { must(0, u.Exec(ctx)) }

// UpdateOne is the builder for updating a single T entity.
type UpdateOne[N any, M NodeMut, P ~func(*sql.Selector), B any] struct {
	mutation M
	hooks    []ent.Hook
	fields   []string
	self     B
}

// InitUpdateOne initializes the builder.
func InitUpdateOne[N any, M NodeMut, P ~func(*sql.Selector), B any](u *UpdateOne[N, M, P, B], self B, m M, hooks []ent.Hook) {
	u.mutation, u.hooks, u.self = m, hooks, self
}

// Where appends a list predicates to the builder.
func (u *UpdateOne[N, M, P, B]) Where(ps ...P) B { where(u.mutation, ps); return u.self }

// Select allows selecting one or more fields (columns) of the returned entity.
// The default is selecting all fields defined in the entity schema.
func (u *UpdateOne[N, M, P, B]) Select(field string, fields ...string) B {
	u.fields = append([]string{field}, fields...)
	return u.self
}

// Mutation returns the mutation object of the builder.
func (u *UpdateOne[N, M, P, B]) Mutation() M { return u.mutation }

// Save executes the query and returns the updated entity.
func (u *UpdateOne[N, M, P, B]) Save(ctx context.Context) (N, error) {
	v, err := mutate(ctx, u.mutation, u.hooks, updateNode(u.fields))
	return typed[N](v, err, u.mutation)
}

// SaveX is like Save, but panics if an error occurs.
func (u *UpdateOne[N, M, P, B]) SaveX(ctx context.Context) N { return must(u.Save(ctx)) }

// Exec executes the query on the entity.
func (u *UpdateOne[N, M, P, B]) Exec(ctx context.Context) error { _, err := u.Save(ctx); return err }

// ExecX is like Exec, but panics if an error occurs.
func (u *UpdateOne[N, M, P, B]) ExecX(ctx context.Context) { must(0, u.Exec(ctx)) }

func deleteNodes(ctx context.Context, m NodeMut) (ent.Value, error) {
	ns := m.nodeState()
	spec := sqlgraph.NewDeleteSpec(ns.node.Table, ns.node.idSpec())
	spec.Predicate = m.predicate()
	affected, err := sqlgraph.DeleteNodes(ctx, ns.cfg.driver, spec)
	ns.done = true
	return affected, constraintError(err)
}

// Delete is the builder for deleting T entities.
type Delete[M NodeMut, P ~func(*sql.Selector), B any] struct {
	mutation M
	hooks    []ent.Hook
	self     B
}

// InitDelete initializes the builder.
func InitDelete[M NodeMut, P ~func(*sql.Selector), B any](d *Delete[M, P, B], self B, m M, hooks []ent.Hook) {
	d.mutation, d.hooks, d.self = m, hooks, self
}

// Where appends a list predicates to the builder.
func (d *Delete[M, P, B]) Where(ps ...P) B { where(d.mutation, ps); return d.self }

func (d *Delete[M, P, B]) deleteState() M { return d.mutation }

// Exec executes the deletion query and returns how many vertices were deleted.
func (d *Delete[M, P, B]) Exec(ctx context.Context) (int, error) {
	v, err := mutate(ctx, d.mutation, d.hooks, deleteNodes)
	return typed[int](v, err, d.mutation)
}

// ExecX is like Exec, but panics if an error occurs.
func (d *Delete[M, P, B]) ExecX(ctx context.Context) int { return must(d.Exec(ctx)) }

// DeleteOne is the builder for deleting a single T entity.
type DeleteOne[P ~func(*sql.Selector), D DeleteBuilder[P, D, M], M NodeMut, B any] struct {
	d    D
	self B
}

// InitDeleteOne initializes the builder.
func InitDeleteOne[P ~func(*sql.Selector), D DeleteBuilder[P, D, M], M NodeMut, B any](o *DeleteOne[P, D, M, B], self B, d D) {
	o.d, o.self = d, self
}

// Where appends a list predicates to the builder.
func (o *DeleteOne[P, D, M, B]) Where(ps ...P) B { o.d.Where(ps...); return o.self }

// Exec executes the deletion query.
func (o *DeleteOne[P, D, M, B]) Exec(ctx context.Context) error {
	n, err := o.d.Exec(ctx)
	switch {
	case err != nil:
		return err
	case n == 0:
		return &NotFoundError{o.d.deleteState().nodeState().node.Label}
	default:
		return nil
	}
}

// ExecX is like Exec, but panics if an error occurs.
func (o *DeleteOne[P, D, M, B]) ExecX(ctx context.Context) { must(0, o.Exec(ctx)) }
