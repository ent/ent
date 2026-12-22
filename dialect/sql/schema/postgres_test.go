// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package schema

import (
	"testing"

	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema/field"

	"ariga.io/atlas/sql/postgres"
	"ariga.io/atlas/sql/schema"
	"github.com/stretchr/testify/require"
)

func TestPostgres_atIndexNullsNotDistinct(t *testing.T) {
	c1 := &Column{Name: "a", Type: field.TypeString}
	c2 := &Column{Name: "b", Type: field.TypeString, Nullable: true}
	t2 := schema.NewTable("users").AddColumns(
		schema.NewStringColumn("a", "character varying"),
		schema.NewNullStringColumn("b", "character varying"),
	)
	tests := []struct {
		name    string
		version string
		idx     *Index
		attrs   []schema.Attr
		wantErr string
	}{
		{
			name:    "unique",
			version: "15.0.0",
			idx:     &Index{Name: "users_a_b", Unique: true, Columns: []*Column{c1, c2}, Annotation: entsql.NullsNotDistinct()},
			attrs:   []schema.Attr{&postgres.IndexNullsDistinct{V: false}},
		},
		{
			name:    "without annotation",
			version: "15.0.0",
			idx:     &Index{Name: "users_a_b", Unique: true, Columns: []*Column{c1, c2}},
		},
		{
			name:    "not unique",
			version: "15.0.0",
			idx:     &Index{Name: "users_a_b", Columns: []*Column{c1, c2}, Annotation: entsql.NullsNotDistinct()},
			wantErr: `NULLS NOT DISTINCT is allowed only on unique indexes, but index "users_a_b" is not unique`,
		},
		{
			name:    "old version",
			version: "14.9.0",
			idx:     &Index{Name: "users_a_b", Unique: true, Columns: []*Column{c1, c2}, Annotation: entsql.NullsNotDistinct()},
			wantErr: `NULLS NOT DISTINCT of index "users_a_b" requires PostgreSQL 15 or above, got 14.9.0`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := &Postgres{version: tt.version}
			idx2 := schema.NewIndex(tt.idx.Name).SetUnique(tt.idx.Unique)
			err := d.atIndex(tt.idx, t2, idx2)
			if tt.wantErr != "" {
				require.EqualError(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.attrs, idx2.Attrs)
		})
	}
}

func TestIndexAnnotation_MergeNullsNotDistinct(t *testing.T) {
	ant := entsql.IndexAnnotation{Where: "active"}
	merged := ant.Merge(entsql.NullsNotDistinct()).(entsql.IndexAnnotation)
	require.True(t, merged.NullsNotDistinct)
	require.Equal(t, "active", merged.Where)
	merged = merged.Merge(entsql.IndexWhere("deleted_at IS NULL")).(entsql.IndexAnnotation)
	require.True(t, merged.NullsNotDistinct, "merging another annotation keeps the option")
}
