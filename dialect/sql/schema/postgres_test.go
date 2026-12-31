// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package schema

import (
	"context"
	"testing"

	"ariga.io/atlas/sql/postgres"
	"ariga.io/atlas/sql/schema"
	"entgo.io/ent/dialect/entsql"

	"github.com/stretchr/testify/require"
)

func TestPostgres_AtIndexNullsNotDistinct(t *testing.T) {
	a, b := &Column{Name: "a"}, &Column{Name: "b"}
	t2 := schema.NewTable("users").AddColumns(
		schema.NewNullStringColumn("a", "text"),
		schema.NewNullStringColumn("b", "text"),
	)
	d := &Postgres{version: "15.0.0"}

	idx2 := schema.NewIndex("users_a_b").SetUnique(true)
	err := d.atIndex(&Index{
		Name:       "users_a_b",
		Unique:     true,
		Columns:    []*Column{a, b},
		Annotation: entsql.IndexNullsNotDistinct(),
	}, t2, idx2)
	require.NoError(t, err)
	require.Contains(t, idx2.Attrs, &postgres.IndexNullsDistinct{V: false})
	t2.AddIndexes(idx2)
	plan, err := postgres.DefaultPlan.PlanChanges(context.Background(), "", []schema.Change{&schema.ModifyTable{T: t2, Changes: []schema.Change{&schema.AddIndex{I: idx2}}}})
	require.NoError(t, err)
	require.Len(t, plan.Changes, 1)
	require.Equal(t, `CREATE UNIQUE INDEX "users_a_b" ON "users" ("a", "b") NULLS NOT DISTINCT`, plan.Changes[0].Cmd)

	// Without the annotation, NULL values stay distinct (the PostgreSQL default).
	idx2 = schema.NewIndex("users_a").SetUnique(true)
	err = d.atIndex(&Index{Name: "users_a", Unique: true, Columns: []*Column{a}}, t2, idx2)
	require.NoError(t, err)
	require.Empty(t, idx2.Attrs)

	// NULLS NOT DISTINCT applies only to unique indexes.
	idx2 = schema.NewIndex("users_b")
	err = d.atIndex(&Index{
		Name:       "users_b",
		Columns:    []*Column{b},
		Annotation: entsql.IndexNullsNotDistinct(),
	}, t2, idx2)
	require.EqualError(t, err, `NULLS NOT DISTINCT is set on index "users_b", which is not unique`)
}

func TestIndexAnnotation_MergeNullsNotDistinct(t *testing.T) {
	ant := entsql.IndexWhere("a IS NOT NULL").Merge(entsql.IndexNullsNotDistinct()).(entsql.IndexAnnotation)
	require.True(t, ant.NullsNotDistinct)
	require.Equal(t, "a IS NOT NULL", ant.Where)
}
