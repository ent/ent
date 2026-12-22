// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package entrt

import (
	"context"
	"errors"
	"testing"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqlgraph"
	"entgo.io/ent/schema/field"
	"github.com/stretchr/testify/require"
)

func TestSQLQuerySpec(t *testing.T) {
	unique := false
	limit, offset := 3, 7
	qc := &ent.QueryContext{Unique: &unique, Limit: &limit, Offset: &offset, Fields: []string{"name", "pk", "age"}}
	from := sql.Select().From(sql.Table("users"))
	id := sqlgraph.NewFieldSpec("pk", field.TypeInt)
	spec := SQLQuerySpec(qc, from, true, "users", []string{"pk", "name", "age"}, id)
	require.Equal(t, []string{"pk", "name", "age"}, spec.Node.Columns)
	require.Equal(t, []string{"name", "pk", "age"}, qc.Fields)
	require.Same(t, from, spec.From)
	require.False(t, spec.Unique, "explicit false overrides traversal uniqueness")
	require.Equal(t, 3, spec.Limit)
	require.Equal(t, 7, spec.Offset)
	qc.Unique = nil
	require.True(t, SQLQuerySpec(qc, from, true, "users", nil, id).Unique)
	require.False(t, SQLQuerySpec(qc, from, false, "users", nil, id).Unique)
}

func TestSQLQueryResult(t *testing.T) {
	ctx := context.Background()
	q := new(int)
	errPrepare := errors.New("invalid query")
	prepareErr := errPrepare
	var inters []ent.Interceptor
	prepare := func(context.Context) error {
		inters = []ent.Interceptor{ent.InterceptFunc(func(next ent.Querier) ent.Querier {
			require.NoError(t, prepareErr, "interceptors should run only after preparation succeeds")
			return ent.QuerierFunc(func(ctx context.Context, query ent.Query) (ent.Value, error) {
				require.Same(t, q, query)
				return next.Query(ctx, 7)
			})
		})}
		return prepareErr
	}
	terminal := ent.QuerierFunc(func(_ context.Context, query ent.Query) (ent.Value, error) {
		require.Equal(t, 7, query, "the terminal sees an interceptor's replacement query")
		return []string{"result"}, nil
	})
	_, err := SQLQueryResult[[]string](ctx, q, prepare, &inters, terminal)
	require.ErrorIs(t, err, errPrepare)
	prepareErr = nil
	got, err := SQLQueryResult[[]string](ctx, q, prepare, &inters, terminal)
	require.NoError(t, err)
	require.Equal(t, []string{"result"}, got)
}
