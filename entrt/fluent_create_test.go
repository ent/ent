// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package entrt

import (
	"context"
	"fmt"
	"testing"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql/sqlgraph"
	"entgo.io/ent/schema/field"
	"github.com/stretchr/testify/require"
)

func TestFluentCreateReplacesMutationInPlace(t *testing.T) {
	type mutation struct {
		ent.Mutation
		value string
	}
	original := &mutation{value: "original"}
	replacement := &mutation{value: "replacement"}
	state := FluentCreate[string, mutation, *mutation]{Hooks: []ent.Hook{
		func(next ent.Mutator) ent.Mutator {
			return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
				require.Same(t, original, m)
				return next.Mutate(ctx, replacement)
			})
		},
	}}
	got, err := state.Save(context.Background(), func(context.Context) (string, error) {
		return original.value, nil
	}, original)
	require.NoError(t, err)
	require.Equal(t, "replacement", got)
}

func TestSQLCreateNillableFieldPresence(t *testing.T) {
	type rank int
	spec := sqlgraph.NewCreateSpec("tasks", nil)
	var dst *rank
	SQLCreateNillableField(spec, "rank_value", field.TypeInt, &dst, func() (rank, bool) { return 0, false })
	require.Nil(t, dst)
	require.Empty(t, spec.Fields)
	SQLCreateNillableField(spec, "rank_value", field.TypeInt, &dst, func() (rank, bool) { return 0, true })
	require.NotNil(t, dst)
	require.Equal(t, rank(0), *dst)
	require.Equal(t, []*sqlgraph.FieldSpec{{Column: "rank_value", Type: field.TypeInt, Value: rank(0)}}, spec.Fields)
}

func TestSQLCreateBulkHookOrder(t *testing.T) {
	type key struct{}
	type row struct {
		ent.Mutation
		id   int
		done bool
	}
	var events []string
	first, second, replacement := &row{id: 1}, &row{id: 2}, &row{id: 9}
	setup := func(r *row) []ent.Hook {
		events = append(events, fmt.Sprintf("setup %d", r.id))
		return []ent.Hook{func(next ent.Mutator) ent.Mutator {
			events = append(events, fmt.Sprintf("wrap %d", r.id))
			return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
				require.Nil(t, ctx.Value(key{}))
				require.Same(t, r, m)
				events = append(events, fmt.Sprintf("before %d", r.id))
				if r == first {
					m = replacement
				}
				v, err := next.Mutate(context.WithValue(ctx, key{}, r.id), m)
				require.NoError(t, err)
				require.True(t, m.(*row).done)
				events = append(events, fmt.Sprintf("after %d", r.id))
				return v, nil
			})
		}}
	}
	result, err := SQLCreateBulk(context.Background(), []*row{first, second}, setup,
		func(r *row) *row { return r },
		func(_ *row, m *row) (int, *sqlgraph.CreateSpec, error) {
			events = append(events, fmt.Sprintf("prepare %d", m.id))
			return m.id, &sqlgraph.CreateSpec{Table: fmt.Sprint(m.id)}, nil
		},
		func(m *row, _ int, _ *sqlgraph.CreateSpec) error { m.done = true; return nil },
		func(ctx context.Context, specs []*sqlgraph.CreateSpec) error {
			require.Equal(t, 2, ctx.Value(key{}))
			require.Equal(t, "9", specs[0].Table)
			require.Equal(t, "2", specs[1].Table)
			require.False(t, replacement.done)
			require.False(t, second.done)
			events = append(events, "batch")
			return nil
		},
	)
	require.NoError(t, err)
	require.Equal(t, []int{9, 2}, result)
	require.False(t, first.done)
	require.Equal(t, []string{
		"setup 1", "wrap 1", "setup 2", "wrap 2", "before 1", "prepare 9",
		"before 2", "prepare 2", "batch", "after 2", "after 1",
	}, events)
}
