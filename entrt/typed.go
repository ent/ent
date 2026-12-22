// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package entrt

import (
	"context"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql/sqlgraph"
)

type nodeObserver struct {
	before func(context.Context, Querier) error
	after  func(context.Context, any) error
}

// ObserveNodes registers callbacks for node queries only, including eager loads.
func ObserveNodes[N any](cfg *Config, node *Node, before func(context.Context, Querier) error, after func(context.Context, []N) error) {
	observer := nodeObserver{before: before}
	if after != nil {
		observer.after = func(ctx context.Context, rows any) error { return after(ctx, rows.([]N)) }
	}
	if cfg.reg.observers == nil {
		cfg.reg.observers = make(map[*Node][]nodeObserver)
	}
	cfg.reg.observers[node] = append(cfg.reg.observers[node], observer)
}

func runRows[N any](ctx context.Context, q *qstate, exec func(context.Context, *qstate) ([]N, error)) ([]N, error) {
	var (
		rows []N
		err  error
	)
	if len(q.inters) == 0 && len(q.cfg.reg.observers[q.node]) == 0 {
		return exec(ctx, q)
	}
	var next ent.Querier = ent.QuerierFunc(func(ctx context.Context, qq ent.Query) (ent.Value, error) {
		root := qq.(Querier).queryState()
		observers := root.cfg.reg.observers[root.node]
		for _, observer := range observers {
			if observer.before != nil {
				if err := observer.before(ctx, qq.(Querier)); err != nil {
					return nil, err
				}
			}
		}
		rows, err = exec(ctx, root)
		if err != nil {
			return nil, err
		}
		for i := len(observers) - 1; i >= 0; i-- {
			if after := observers[i].after; after != nil {
				if err := after(ctx, rows); err != nil {
					return nil, err
				}
			}
		}
		return rows, nil
	})
	for i := len(q.inters) - 1; i >= 0; i-- {
		next = q.inters[i].Intercept(next)
	}
	_, err = next.Query(ctx, q.self)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// CreateTyped runs the create mutation and returns the typed node it writes.
func CreateTyped[N any](ctx context.Context, m NodeMut, alloc func(*Config) N) (N, error) {
	defaults(m.nodeState().node, m)
	return mutationResult(ctx, m, alloc, createInto)
}

func createInto(ctx context.Context, m NodeMut, n any) error {
	ns := m.nodeState()
	if err := check(ns.node, m, true); err != nil {
		return err
	}
	spec := createSpecFor(m, n)
	if err := sqlgraph.CreateNode(ctx, ns.cfg.driver, spec); err != nil {
		return constraintError(err)
	}
	return created(m, n, spec)
}

// UpdateOneTyped runs a single-node update and returns the typed node it reads.
func UpdateOneTyped[N any](ctx context.Context, m NodeMut, alloc func(*Config) N) (N, error) {
	return mutationResult(ctx, m, alloc, func(ctx context.Context, m NodeMut, n any) error {
		return updateNodeInto(ctx, m, nil, n)
	})
}

func mutationResult[N any](ctx context.Context, m NodeMut, alloc func(*Config) N, exec func(context.Context, NodeMut, any) error) (N, error) {
	var result N
	ns := m.nodeState()
	_, err := mutate(ctx, m, Hooks(ns.cfg, ns.node), func(ctx context.Context, m NodeMut) (ent.Value, error) {
		result = alloc(m.nodeState().cfg)
		if err := exec(ctx, m, result); err != nil {
			return nil, err
		}
		return result, nil
	})
	if err != nil {
		return zero[N](), err
	}
	return result, nil
}
