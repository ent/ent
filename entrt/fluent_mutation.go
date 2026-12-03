// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package entrt

import (
	"context"
	"fmt"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
)

// FluentSlot stores one field or edge's mutation state. Generated mutations
// keep slots inline: copying a mutation copies its current scalar slots, but
// still shares previously allocated edge maps and numeric deltas.
type FluentSlot struct {
	value, added, appended any
	ids, removed           map[any]struct{}
	present, cleared       bool
}

func FluentSet[V any](s *FluentSlot, value V) {
	s.value, s.present, s.added, s.appended = value, true, nil, nil
}

func FluentGet[V any](s *FluentSlot) (v V, ok bool) {
	if s.value != nil {
		v = s.value.(V)
	}
	return v, s.present
}

func FluentAdded[V any](s *FluentSlot) (v V, ok bool) {
	if p, ok := s.added.(*V); ok {
		return *p, true
	}
	return v, false
}

func FluentAppend[S ~[]V, V any](s *FluentSlot, values S) {
	current, _ := s.appended.(S)
	current = append(current, values...)
	s.appended = current
}

func FluentAppended[S ~[]V, V any](s *FluentSlot) (S, bool) {
	v, _ := s.appended.(S)
	return v, len(v) != 0
}

func FluentEdgeSet[V any](s *FluentSlot, v V) { s.value, s.present = v, true }

func FluentEdgeAdd[V any](s *FluentSlot, ids ...V) {
	if s.ids == nil {
		s.ids = make(map[any]struct{})
	}
	for _, id := range ids {
		s.ids[id] = struct{}{}
	}
}

func FluentEdgeRemove[V any](s *FluentSlot, ids ...V) {
	if s.removed == nil {
		s.removed = make(map[any]struct{})
	}
	for _, id := range ids {
		delete(s.ids, id)
		s.removed[id] = struct{}{}
	}
}

func FluentEdgeIDs[V any](s *FluentSlot, unique, removed bool) (ids []V) {
	if unique {
		if id, ok := FluentGet[V](s); ok {
			return []V{id}
		}
		return nil
	}
	set := s.ids
	if removed {
		set = s.removed
	}
	for id := range set {
		ids = append(ids, id.(V))
	}
	return
}

// FluentField describes a named field in a concrete mutation.
type FluentField struct {
	Name      string
	Slot      int
	Clearable bool
	get       func(*FluentSlot) (ent.Value, bool)
	set       func(*FluentSlot, ent.Value) bool
	added     func(*FluentSlot) (ent.Value, bool)
	add       func(*FluentSlot, ent.Value) bool
}

func NewFluentField[V any](name string, slot int, clearable bool) FluentField {
	return FluentField{
		Name: name, Slot: slot, Clearable: clearable,
		get: func(s *FluentSlot) (ent.Value, bool) { return FluentGet[V](s) },
		set: func(s *FluentSlot, value ent.Value) bool {
			v, ok := value.(V)
			if ok {
				FluentSet(s, v)
			}
			return ok
		},
	}
}

// NewFluentNumericField declares a numeric field whose delta can have a
// different type from the value, such as int64 for a uint64 field.
func NewFluentNumericField[V, A any](name string, slot int, clearable bool, sum func(*A, A)) FluentField {
	f := NewFluentField[V](name, slot, clearable)
	f.added = func(s *FluentSlot) (ent.Value, bool) { return FluentAdded[A](s) }
	f.add = func(s *FluentSlot, value ent.Value) bool {
		v, ok := value.(A)
		if ok {
			if p, ok := s.added.(*A); ok {
				sum(p, v)
			} else {
				s.added = &v
			}
		}
		return ok
	}
	return f
}

// FluentAdd applies a typed numeric delta using the field descriptor.
func FluentAdd[A any](s *FluentSlot, f FluentField, delta A) { f.add(s, delta) }

// FluentEdge describes an edge and its optional foreign-key field alias.
type FluentEdge struct {
	Name, Field string
	Slot        int
	Unique      bool
}

// FluentMutationSchema is the schema-specific mutation descriptor.
type FluentMutationSchema struct {
	Type        string
	CompositeID bool
	Fields      []FluentField
	Edges       []FluentEdge
}

type fluentStorage[S any] interface {
	*S
	MutationSchema() *FluentMutationSchema
	MutationSlots() []FluentSlot
}

// FluentMutation is the shared base of a generated SQL mutation. S is the
// generated fixed-size slot array; assigning the base preserves slot values.
type FluentMutation[P ~func(*sql.Selector), S any, SP fluentStorage[S]] struct {
	op         ent.Op
	typ        string
	slots      S
	cleared    map[string]struct{}
	predicates []P
}

func NewFluentMutation[P ~func(*sql.Selector), S any, SP fluentStorage[S]](op ent.Op) FluentMutation[P, S, SP] {
	var s SP
	return FluentMutation[P, S, SP]{op: op, typ: s.MutationSchema().Type, cleared: make(map[string]struct{})}
}

func (m *FluentMutation[P, S, SP]) schema() *FluentMutationSchema {
	return SP(&m.slots).MutationSchema()
}

func FluentMutationSlot[P ~func(*sql.Selector), S any, SP fluentStorage[S]](m *FluentMutation[P, S, SP], i int) *FluentSlot {
	return &SP(&m.slots).MutationSlots()[i]
}

func (m *FluentMutation[P, S, SP]) Op() ent.Op      { return m.op }
func (m *FluentMutation[P, S, SP]) SetOp(op ent.Op) { m.op = op }
func (m *FluentMutation[P, S, SP]) Type() string    { return m.typ }
func (m *FluentMutation[P, S, SP]) Predicates() []P { return m.predicates }
func (m *FluentMutation[P, S, SP]) Where(ps ...P)   { m.predicates = append(m.predicates, ps...) }

func (m *FluentMutation[P, S, SP]) WhereP(ps ...func(*sql.Selector)) {
	p := make([]P, len(ps))
	for i := range ps {
		p[i] = ps[i]
	}
	m.Where(p...)
}

func (m *FluentMutation[P, S, SP]) Fields() []string {
	fields := make([]string, 0, len(m.schema().Fields))
	for _, f := range m.schema().Fields {
		if FluentMutationSlot(m, f.Slot).present {
			fields = append(fields, f.Name)
		}
	}
	return fields
}

func (m *FluentMutation[P, S, SP]) field(name string) (f FluentField, ok bool) {
	for _, f := range m.schema().Fields {
		if f.Name == name {
			return f, true
		}
	}
	return f, false
}

func (m *FluentMutation[P, S, SP]) Field(name string) (ent.Value, bool) {
	if f, ok := m.field(name); ok {
		return f.get(FluentMutationSlot(m, f.Slot))
	}
	return nil, false
}

func (m *FluentMutation[P, S, SP]) SetField(name string, value ent.Value) error {
	if f, ok := m.field(name); ok {
		if f.set(FluentMutationSlot(m, f.Slot), value) {
			return nil
		}
		return fmt.Errorf("unexpected type %T for field %s", value, name)
	}
	return fmt.Errorf("unknown %s field %s", m.schema().Type, name)
}

func (m *FluentMutation[P, S, SP]) OldField(_ context.Context, name string) (ent.Value, error) {
	if s := m.schema(); s.CompositeID {
		return nil, fmt.Errorf("edge schema %s does not support getting old values", s.Type)
	}
	return nil, fmt.Errorf("unknown %s field %s", m.schema().Type, name)
}

func (m *FluentMutation[P, S, SP]) AddedFields() (names []string) {
	for _, f := range m.schema().Fields {
		if f.add != nil && FluentMutationSlot(m, f.Slot).added != nil {
			names = append(names, f.Name)
		}
	}
	return
}

func (m *FluentMutation[P, S, SP]) AddedField(name string) (ent.Value, bool) {
	if f, ok := m.field(name); ok && f.added != nil {
		return f.added(FluentMutationSlot(m, f.Slot))
	}
	return nil, false
}

func (m *FluentMutation[P, S, SP]) AddField(name string, value ent.Value) error {
	if f, ok := m.field(name); ok && f.add != nil {
		if f.add(FluentMutationSlot(m, f.Slot), value) {
			return nil
		}
		return fmt.Errorf("unexpected type %T for field %s", value, name)
	}
	return fmt.Errorf("unknown %s numeric field %s", m.schema().Type, name)
}

func (m *FluentMutation[P, S, SP]) FieldCleared(name string) bool {
	_, ok := m.cleared[name]
	return ok
}

func (m *FluentMutation[P, S, SP]) ClearedFields() (names []string) {
	for _, f := range m.schema().Fields {
		if f.Clearable && m.FieldCleared(f.Name) {
			names = append(names, f.Name)
		}
	}
	return
}

func (m *FluentMutation[P, S, SP]) ClearField(name string) error {
	if f, ok := m.field(name); ok && f.Clearable {
		m.resetField(f)
		m.cleared[name] = struct{}{}
		return nil
	}
	return fmt.Errorf("unknown %s nullable field %s", m.schema().Type, name)
}

func (m *FluentMutation[P, S, SP]) ResetField(name string) error {
	if f, ok := m.field(name); ok {
		m.resetField(f)
		if f.Clearable {
			delete(m.cleared, name)
		}
		return nil
	}
	return fmt.Errorf("unknown %s field %s", m.schema().Type, name)
}

func (m *FluentMutation[P, S, SP]) resetField(f FluentField) {
	s := FluentMutationSlot(m, f.Slot)
	s.value, s.present, s.added, s.appended = nil, false, nil, nil
}

func (m *FluentMutation[P, S, SP]) edge(name string) (e FluentEdge, ok bool) {
	for _, e := range m.schema().Edges {
		if e.Name == name {
			return e, true
		}
	}
	return e, false
}

func FluentClearEdge[P ~func(*sql.Selector), S any, SP fluentStorage[S]](m *FluentMutation[P, S, SP], e FluentEdge) {
	FluentMutationSlot(m, e.Slot).cleared = true
	if e.Field != "" {
		m.cleared[e.Field] = struct{}{}
	}
}

func (m *FluentMutation[P, S, SP]) ClearEdge(name string) error {
	if e, ok := m.edge(name); ok && e.Unique {
		FluentClearEdge(m, e)
		return nil
	}
	return fmt.Errorf("unknown %s unique edge %s", m.schema().Type, name)
}

func (m *FluentMutation[P, S, SP]) ResetEdge(name string) error {
	if e, ok := m.edge(name); ok {
		*FluentMutationSlot(m, e.Slot) = FluentSlot{}
		return nil
	}
	return fmt.Errorf("unknown %s edge %s", m.schema().Type, name)
}

func (m *FluentMutation[P, S, SP]) EdgeCleared(name string) bool {
	e, ok := m.edge(name)
	return ok && FluentMutationSlot(m, e.Slot).cleared
}

func (m *FluentMutation[P, S, SP]) edgeNames(include func(*FluentSlot) bool) []string {
	names := make([]string, 0, len(m.schema().Edges))
	for _, e := range m.schema().Edges {
		if include(FluentMutationSlot(m, e.Slot)) {
			names = append(names, e.Name)
		}
	}
	return names
}

func (m *FluentMutation[P, S, SP]) AddedEdges() []string {
	return m.edgeNames(func(s *FluentSlot) bool { return s.present || s.ids != nil })
}

func (m *FluentMutation[P, S, SP]) RemovedEdges() []string {
	return m.edgeNames(func(s *FluentSlot) bool { return s.removed != nil })
}

func (m *FluentMutation[P, S, SP]) ClearedEdges() []string {
	return m.edgeNames(func(s *FluentSlot) bool { return s.cleared })
}

func (m *FluentMutation[P, S, SP]) AddedIDs(name string) []ent.Value {
	if e, ok := m.edge(name); ok {
		s := FluentMutationSlot(m, e.Slot)
		if !e.Unique {
			return values(s.ids)
		}
		if s.present {
			return []ent.Value{s.value}
		}
	}
	return nil
}

func (m *FluentMutation[P, S, SP]) RemovedIDs(name string) []ent.Value {
	if e, ok := m.edge(name); ok && !e.Unique {
		return values(FluentMutationSlot(m, e.Slot).removed)
	}
	return nil
}
