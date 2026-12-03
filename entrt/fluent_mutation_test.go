// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package entrt

import (
	"testing"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
	"github.com/stretchr/testify/require"
)

type testMutationSlots [3]FluentSlot

func (s *testMutationSlots) MutationSlots() []FluentSlot         { return s[:] }
func (*testMutationSlots) MutationSchema() *FluentMutationSchema { return &testMutationSchema }

var testMutationSchema = FluentMutationSchema{
	Type: "Test",
	Fields: []FluentField{
		NewFluentNumericField[uint64]("count", 0, true, func(p *int64, v int64) { *p += v }),
		NewFluentField[any]("data", 1, true),
	},
	Edges: []FluentEdge{{Name: "peers", Slot: 2}},
}

func TestFluentMutationCopyAndClear(t *testing.T) {
	m := NewFluentMutation[func(*sql.Selector), testMutationSlots](ent.OpUpdateOne)
	require.NoError(t, m.ClearField("count"))
	require.NoError(t, m.SetField("count", uint64(8)))
	require.Equal(t, []string{"count"}, m.ClearedFields())
	require.Error(t, m.AddField("count", uint64(4)))
	require.NoError(t, m.AddField("count", int64(-3)))
	FluentSet[any](FluentMutationSlot(&m, 1), nil)
	v, ok := m.Field("data")
	require.True(t, ok)
	require.Nil(t, v)
	require.NotNil(t, m.AddedIDs("peers"))
	require.Nil(t, m.AddedIDs("missing"))
	FluentEdgeAdd(FluentMutationSlot(&m, 2), 7)

	copy := m
	require.NoError(t, copy.AddField("count", int64(2)))
	v, ok = m.AddedField("count")
	require.True(t, ok)
	require.Equal(t, int64(-1), v, "an existing stock numeric delta is shared by a shallow copy")
	require.NoError(t, copy.SetField("count", uint64(9)))
	v, ok = m.Field("count")
	require.True(t, ok)
	require.Equal(t, uint64(8), v, "replacing a field on a shallow copy does not replace the original")
	FluentEdgeAdd(FluentMutationSlot(&copy, 2), 13)
	require.ElementsMatch(t, []ent.Value{7, 13}, m.AddedIDs("peers"))
}
