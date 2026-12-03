// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package entrt

import (
	"context"
	"fmt"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql/sqlgraph"
)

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
