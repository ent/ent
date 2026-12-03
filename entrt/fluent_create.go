// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package entrt

import (
	"context"
	"fmt"

	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql/sqlgraph"
	"entgo.io/ent/schema/field"
)

// FluentCreate holds the hook state for a concrete SQL create builder.
type FluentCreate[V, M any, PM interface {
	*M
	ent.Mutation
}] struct {
	Hooks []ent.Hook
}

// Save runs the concrete builder through its hooks, including mutation replacement.
func (c FluentCreate[V, M, PM]) Save(ctx context.Context, exec func(context.Context) (V, error), mutation PM) (zero V, err error) {
	if len(c.Hooks) == 0 {
		return exec(ctx)
	}
	var mut ent.Mutator = ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
		replacement, ok := any(m).(PM)
		if !ok {
			return nil, fmt.Errorf("unexpected mutation type %T", m)
		}
		*mutation = *replacement
		return exec(ctx)
	})
	v, err := fluentCreateHooks(ctx, mut, mutation, c.Hooks)
	if err != nil {
		return zero, err
	}
	node, ok := v.(V)
	if !ok {
		return zero, fmt.Errorf("unexpected node type %T returned from %T", v, mutation)
	}
	return node, nil
}

func fluentCreateHooks(ctx context.Context, mut ent.Mutator, mutation ent.Mutation, hooks []ent.Hook) (ent.Value, error) {
	for i := len(hooks) - 1; i >= 0; i-- {
		if hooks[i] == nil {
			return nil, fmt.Errorf("ent: uninitialized hook (forgotten import ent/runtime?)")
		}
		mut = hooks[i](mut)
	}
	return mut.Mutate(ctx, mutation)
}

// SQLCreateNode checks a concrete builder, inserts its spec, and finishes the node.
func SQLCreateNode[V any](ctx context.Context, driver dialect.Driver, check func() error,
	prepare func() (V, *sqlgraph.CreateSpec, error), finish func(V, *sqlgraph.CreateSpec) (V, error),
	constraint func(error) error,
) (zero V, err error) {
	if err := check(); err != nil {
		return zero, err
	}
	node, spec, err := prepare()
	if err != nil {
		return zero, err
	}
	if err := sqlgraph.CreateNode(ctx, driver, spec); err != nil {
		if sqlgraph.IsConstraintError(err) {
			err = constraint(err)
		}
		return zero, err
	}
	return finish(node, spec)
}

// SQLCreateField adds a present mutation field to the insert and the new node.
func SQLCreateField[V any](spec *sqlgraph.CreateSpec, column string, kind field.Type, dst *V, get func() (V, bool)) {
	if value, ok := get(); ok {
		spec.SetField(column, kind, value)
		*dst = value
	}
}

// SQLCreateNillableField sets a pointer on the node but inserts the field value.
func SQLCreateNillableField[V any](spec *sqlgraph.CreateSpec, column string, kind field.Type, dst **V, get func() (V, bool)) {
	if value, ok := get(); ok {
		spec.SetField(column, kind, value)
		*dst = &value
	}
}

// SQLCreateEdgeSpec constructs the edge metadata before schema-specific options
// and target IDs are applied.
func SQLCreateEdgeSpec(rel sqlgraph.Rel, inverse, bidi bool, table string, columns []string, idColumn string, idKind field.Type) *sqlgraph.EdgeSpec {
	return &sqlgraph.EdgeSpec{
		Rel: rel, Inverse: inverse, Bidi: bidi, Table: table, Columns: columns,
		Target: &sqlgraph.EdgeTarget{IDSpec: sqlgraph.NewFieldSpec(idColumn, idKind)},
	}
}

// SQLCreateBulk runs a batch of concrete Ent builders through their hooks.
// Each row enters with the original context; the last row's hooks supply the
// context for the SQL batch. Rows complete as the hook chains unwind.
func SQLCreateBulk[B, N any, M ent.Mutation](ctx context.Context, builders []B,
	setup func(B) []ent.Hook, mutation func(B) M,
	prepare func(B, M) (N, *sqlgraph.CreateSpec, error), finish func(M, N, *sqlgraph.CreateSpec) error,
	batch func(context.Context, []*sqlgraph.CreateSpec) error,
) ([]N, error) {
	specs := make([]*sqlgraph.CreateSpec, len(builders))
	nodes := make([]N, len(builders))
	mutators := make([]ent.Mutator, len(builders))
	for i, builder := range builders {
		hooks := setup(builder)
		var mut ent.Mutator = ent.MutateFunc(func(rowCtx context.Context, m ent.Mutation) (ent.Value, error) {
			row, ok := m.(M)
			if !ok {
				return nil, fmt.Errorf("unexpected mutation type %T", m)
			}
			var err error
			if nodes[i], specs[i], err = prepare(builder, row); err != nil {
				return nil, err
			}
			if i+1 < len(mutators) {
				_, err = mutators[i+1].Mutate(ctx, mutation(builders[i+1]))
			} else {
				err = batch(rowCtx, specs)
			}
			if err != nil {
				return nil, err
			}
			if err := finish(row, nodes[i], specs[i]); err != nil {
				return nil, err
			}
			return nodes[i], nil
		})
		for j := len(hooks) - 1; j >= 0; j-- {
			mut = hooks[j](mut)
		}
		mutators[i] = mut
	}
	if len(mutators) > 0 {
		if _, err := mutators[0].Mutate(ctx, mutation(builders[0])); err != nil {
			return nil, err
		}
	}
	return nodes, nil
}
