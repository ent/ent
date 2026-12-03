// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package entrt

import (
	"context"
	"fmt"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqlgraph"
)

// SQLQuerySpec builds the common part of an Ent SQL query from its shared
// query context. The concrete builder adds predicates and eager-load columns.
func SQLQuerySpec(qc *ent.QueryContext, from *sql.Selector, traversal bool, table string, columns []string, id *sqlgraph.FieldSpec) *sqlgraph.QuerySpec {
	spec := sqlgraph.NewQuerySpec(table, columns, id)
	spec.From = from
	spec.Unique = traversal
	if qc.Unique != nil {
		spec.Unique = *qc.Unique
	}
	if len(qc.Fields) > 0 {
		spec.Node.Columns = make([]string, 0, len(qc.Fields))
		if id != nil {
			spec.Node.Columns = append(spec.Node.Columns, id.Column)
		}
		for _, f := range qc.Fields {
			if id == nil || f != id.Column {
				spec.Node.Columns = append(spec.Node.Columns, f)
			}
		}
	}
	if qc.Limit != nil {
		spec.Limit = *qc.Limit
	}
	if qc.Offset != nil {
		spec.Offset = *qc.Offset
	}
	return spec
}

// SQLQueryResult runs the concrete query through its interceptors and checks
// the typed result. Preparation may change the builder's interceptor slice.
func SQLQueryResult[R any](ctx context.Context, query ent.Query, prepare func(context.Context) error, inters *[]ent.Interceptor, terminal ent.QuerierFunc) (v R, err error) {
	if err := prepare(ctx); err != nil {
		return v, err
	}
	var qr ent.Querier = terminal
	for is, i := *inters, len(*inters)-1; i >= 0; i-- {
		qr = is[i].Intercept(qr)
	}
	rv, err := qr.Query(ctx, query)
	if err != nil {
		return v, err
	}
	result, ok := rv.(R)
	if !ok {
		return v, fmt.Errorf("unexpected type %T returned from %T. expected type: %T", result, query, v)
	}
	return result, nil
}
