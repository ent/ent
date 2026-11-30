// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package entrt

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
)

type (
	// MutationSchema describes the fields and edges a mutation may change.
	MutationSchema struct {
		typ    string
		fields []*fieldMeta
		edges  []*edgeMeta
	}
	fieldMeta struct {
		name      string
		check     func(any) bool
		add       func(a, b any) any // nil for non-numeric fields.
		clearable bool
	}
	edgeMeta struct {
		name   string
		unique bool
	}
	// FieldHandle is a typed accessor for a mutation field.
	FieldHandle[V any] struct{ meta *fieldMeta }
	// NumHandle is a typed accessor for a numeric mutation field.
	NumHandle[V Number] struct{ FieldHandle[V] }
	// EdgeHandle is a typed accessor for a mutation edge.
	EdgeHandle[ID comparable] struct{ meta *edgeMeta }
	// Number is the constraint for fields that support the Add operation.
	Number interface {
		~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~float32 | ~float64
	}
	registrar interface{ register(*MutationSchema) }
	// Registrar is implemented by the field and edge handles of a mutation.
	Registrar = registrar
	// stater is implemented by every type that embeds a Mutation.
	stater interface{ mutationState() *mstate }
)

// NewMutationSchema returns a new schema from the given handles.
func NewMutationSchema(typ string, hs ...registrar) *MutationSchema {
	s := &MutationSchema{typ: typ}
	for _, h := range hs {
		h.register(s)
	}
	return s
}

func (s *MutationSchema) field(name string) *fieldMeta {
	for _, f := range s.fields {
		if f.name == name {
			return f
		}
	}
	return nil
}

func (s *MutationSchema) edge(name string) *edgeMeta {
	for _, e := range s.edges {
		if e.name == name {
			return e
		}
	}
	return nil
}

// MField returns a handle for a non-numeric field.
func MField[V any](name string) FieldHandle[V] {
	return FieldHandle[V]{&fieldMeta{name: name, check: func(v any) bool { _, ok := v.(V); return ok }}}
}

// MNum returns a handle for a numeric field.
func MNum[V Number](name string) NumHandle[V] {
	h := MField[V](name)
	h.meta.add = func(a, b any) any { return a.(V) + b.(V) }
	return NumHandle[V]{h}
}

// Clearable marks the field as nullable in the database.
func (h FieldHandle[V]) Clearable() FieldHandle[V] { h.meta.clearable = true; return h }

func (h FieldHandle[V]) register(s *MutationSchema) { s.fields = append(s.fields, h.meta) }

func (h FieldHandle[V]) Set(m stater, v V) {
	s := m.mutationState()
	s.fields[h.meta.name] = v
	delete(s.added, h.meta.name)
	delete(s.cleared, h.meta.name)
}

func (h FieldHandle[V]) Get(m stater) (v V, ok bool) {
	if a, exists := m.mutationState().fields[h.meta.name]; exists {
		return a.(V), true
	}
	return v, false
}

func (h FieldHandle[V]) Reset(m stater) { _ = m.mutationState().ResetField(h.meta.name) }

func (h NumHandle[V]) Add(m stater, v V) { _ = m.mutationState().AddField(h.meta.name, v) }

func (h NumHandle[V]) Added(m stater) (v V, ok bool) {
	if a, exists := m.mutationState().added[h.meta.name]; exists {
		return a.(V), true
	}
	return v, false
}

// MEdge returns a handle for a non-unique edge.
func MEdge[ID comparable](name string) EdgeHandle[ID] { return EdgeHandle[ID]{&edgeMeta{name: name}} }

// MUniqueEdge returns a handle for a unique edge.
func MUniqueEdge[ID comparable](name string) EdgeHandle[ID] {
	return EdgeHandle[ID]{&edgeMeta{name: name, unique: true}}
}

func (h EdgeHandle[ID]) register(s *MutationSchema) { s.edges = append(s.edges, h.meta) }

func (h EdgeHandle[ID]) state(m stater) *edgeState {
	s := m.mutationState()
	es, ok := s.edges[h.meta.name]
	if !ok {
		es = &edgeState{}
		s.edges[h.meta.name] = es
	}
	return es
}

// Set sets the target of a unique edge.
func (h EdgeHandle[ID]) Set(m stater, id ID) {
	h.state(m).ids = map[any]struct{}{id: {}}
}

func (h EdgeHandle[ID]) Add(m stater, ids ...ID) {
	es := h.state(m)
	if es.ids == nil {
		es.ids = make(map[any]struct{})
	}
	for _, id := range ids {
		es.ids[id] = struct{}{}
	}
}

func (h EdgeHandle[ID]) Remove(m stater, ids ...ID) {
	es := h.state(m)
	if es.removed == nil {
		es.removed = make(map[any]struct{})
	}
	for _, id := range ids {
		delete(es.ids, id)
		es.removed[id] = struct{}{}
	}
}

func (h EdgeHandle[ID]) IDs(m stater) []ID        { return typedIDs[ID](h.state(m).ids) }
func (h EdgeHandle[ID]) RemovedIDs(m stater) []ID { return typedIDs[ID](h.state(m).removed) }
func (h EdgeHandle[ID]) Clear(m stater)           { h.state(m).cleared = true }
func (h EdgeHandle[ID]) Cleared(m stater) bool    { return h.state(m).cleared }
func (h EdgeHandle[ID]) Reset(m stater)           { delete(m.mutationState().edges, h.meta.name) }

// ID returns the target of a unique edge.
func (h EdgeHandle[ID]) ID(m stater) (id ID, ok bool) {
	for v := range h.state(m).ids {
		return v.(ID), true
	}
	return id, false
}

func typedIDs[ID any](set map[any]struct{}) (ids []ID) {
	for id := range set {
		ids = append(ids, id.(ID))
	}
	return ids
}

// mstate is the type-erased state of a mutation. All the name-based
// methods of the ent.Mutation interface are implemented once, here.
type (
	mstate struct {
		op      ent.Op
		schema  *MutationSchema
		fields  map[string]any
		added   map[string]any
		cleared map[string]struct{}
		edges   map[string]*edgeState
	}
	edgeState struct {
		ids, removed map[any]struct{}
		cleared      bool
	}
)

func (m *mstate) mutationState() *mstate { return m }

// Op returns the operation name.
func (m *mstate) Op() ent.Op { return m.op }

// SetOp allows setting the mutation operation.
func (m *mstate) SetOp(op ent.Op) { m.op = op }

// Type returns the node type of this mutation.
func (m *mstate) Type() string { return m.schema.typ }

// Fields returns all fields that were changed during this mutation.
func (m *mstate) Fields() []string {
	fields := make([]string, 0, len(m.fields))
	for _, f := range m.schema.fields {
		if _, ok := m.fields[f.name]; ok {
			fields = append(fields, f.name)
		}
	}
	return fields
}

// Field returns the value of a field with the given name.
func (m *mstate) Field(name string) (ent.Value, bool) {
	v, ok := m.fields[name]
	return v, ok
}

// SetField sets the value of a field with the given name.
func (m *mstate) SetField(name string, value ent.Value) error {
	f := m.schema.field(name)
	if f == nil {
		return fmt.Errorf("unknown %s field %s", m.schema.typ, name)
	}
	if !f.check(value) {
		return fmt.Errorf("unexpected type %T for field %s", value, name)
	}
	m.fields[name] = value
	delete(m.added, name)
	delete(m.cleared, name)
	return nil
}

// AddedFields returns all numeric fields that were incremented/decremented during this mutation.
func (m *mstate) AddedFields() (fields []string) {
	for _, f := range m.schema.fields {
		if _, ok := m.added[f.name]; ok {
			fields = append(fields, f.name)
		}
	}
	return fields
}

// AddedField returns the numeric value that was incremented/decremented on a field.
func (m *mstate) AddedField(name string) (ent.Value, bool) {
	v, ok := m.added[name]
	return v, ok
}

// AddField adds the value to the field with the given name.
func (m *mstate) AddField(name string, value ent.Value) error {
	f := m.schema.field(name)
	if f == nil || f.add == nil {
		return fmt.Errorf("unknown %s numeric field %s", m.schema.typ, name)
	}
	if !f.check(value) {
		return fmt.Errorf("unexpected type %T for field %s", value, name)
	}
	if prev, ok := m.added[name]; ok {
		value = f.add(prev, value)
	}
	m.added[name] = value
	return nil
}

// ClearedFields returns all nullable fields that were cleared during this mutation.
func (m *mstate) ClearedFields() (fields []string) {
	for _, f := range m.schema.fields {
		if _, ok := m.cleared[f.name]; ok {
			fields = append(fields, f.name)
		}
	}
	return fields
}

// FieldCleared reports if a field with the given name was cleared in this mutation.
func (m *mstate) FieldCleared(name string) bool {
	_, ok := m.cleared[name]
	return ok
}

// ClearField clears the value of the field with the given name.
func (m *mstate) ClearField(name string) error {
	if f := m.schema.field(name); f == nil || !f.clearable {
		return fmt.Errorf("unknown %s nullable field %s", m.schema.typ, name)
	}
	delete(m.fields, name)
	delete(m.added, name)
	m.cleared[name] = struct{}{}
	return nil
}

// ResetField resets all changes in the mutation for the field with the given name.
func (m *mstate) ResetField(name string) error {
	if m.schema.field(name) == nil {
		return fmt.Errorf("unknown %s field %s", m.schema.typ, name)
	}
	delete(m.fields, name)
	delete(m.added, name)
	delete(m.cleared, name)
	return nil
}

func (m *mstate) edgeNames(match func(*edgeState) bool) []string {
	names := make([]string, 0, len(m.edges))
	for _, e := range m.schema.edges {
		if es, ok := m.edges[e.name]; ok && match(es) {
			names = append(names, e.name)
		}
	}
	return names
}

func values(set map[any]struct{}) []ent.Value {
	ids := make([]ent.Value, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	return ids
}

// AddedEdges returns all edge names that were set/added in this mutation.
func (m *mstate) AddedEdges() []string {
	return m.edgeNames(func(es *edgeState) bool { return es.ids != nil })
}

// AddedIDs returns all IDs (to other nodes) that were added for the given edge name.
func (m *mstate) AddedIDs(name string) []ent.Value {
	if es, ok := m.edges[name]; ok {
		return values(es.ids)
	}
	return nil
}

// RemovedEdges returns all edge names that were removed in this mutation.
func (m *mstate) RemovedEdges() []string {
	return m.edgeNames(func(es *edgeState) bool { return es.removed != nil })
}

// RemovedIDs returns all IDs (to other nodes) that were removed for the given edge name.
func (m *mstate) RemovedIDs(name string) []ent.Value {
	if es, ok := m.edges[name]; ok {
		return values(es.removed)
	}
	return nil
}

// ClearedEdges returns all edge names that were cleared in this mutation.
func (m *mstate) ClearedEdges() []string {
	return m.edgeNames(func(es *edgeState) bool { return es.cleared })
}

// EdgeCleared reports if the edge with the given name was cleared in this mutation.
func (m *mstate) EdgeCleared(name string) bool {
	es, ok := m.edges[name]
	return ok && es.cleared
}

// ClearEdge clears the value of the edge with the given name.
func (m *mstate) ClearEdge(name string) error {
	e := m.schema.edge(name)
	if e == nil || !e.unique {
		return fmt.Errorf("unknown %s unique edge %s", m.schema.typ, name)
	}
	if es, ok := m.edges[name]; ok {
		es.cleared = true
	} else {
		m.edges[name] = &edgeState{cleared: true}
	}
	return nil
}

// ResetEdge resets all changes to the edge with the given name in this mutation.
func (m *mstate) ResetEdge(name string) error {
	if m.schema.edge(name) == nil {
		return fmt.Errorf("unknown %s edge %s", m.schema.typ, name)
	}
	delete(m.edges, name)
	return nil
}

// OldField returns the old value of the field from the database. The node
// mutation that embeds this type shadows it with a working implementation.
func (m *mstate) OldField(context.Context, string) (ent.Value, error) {
	return nil, fmt.Errorf("OldField is not available on %s field mutations", m.schema.typ)
}

// Mutation is embedded by the mutation type of every per-type package.
type Mutation[P ~func(*sql.Selector)] struct {
	mstate
	predicates []P
}

// NewMutation returns a mutation for the given schema.
func NewMutation[P ~func(*sql.Selector)](op ent.Op, schema *MutationSchema) Mutation[P] {
	return Mutation[P]{mstate: mstate{
		op: op, schema: schema,
		fields: make(map[string]any), added: make(map[string]any),
		cleared: make(map[string]struct{}), edges: make(map[string]*edgeState),
	}}
}

// Where appends a list predicates to the mutation.
func (m *Mutation[P]) Where(ps ...P) { m.predicates = append(m.predicates, ps...) }

// WhereP appends storage-level predicates to the mutation.
func (m *Mutation[P]) WhereP(ps ...func(*sql.Selector)) {
	for _, p := range ps {
		m.predicates = append(m.predicates, P(p))
	}
}

// Predicates returns the list of predicates set on the mutation.
func (m *Mutation[P]) Predicates() []P { return m.predicates }

//nolint:unused // Called through the interface that execution asserts on.
func (m *Mutation[P]) predicate() func(*sql.Selector) {
	if len(m.predicates) == 0 {
		return nil
	}
	return func(s *sql.Selector) {
		for _, p := range m.predicates {
			p(s)
		}
	}
}

type (
	// nstate is the type-erased state of a node mutation.
	nstate struct {
		cfg   *Config
		node  *Node
		self  NodeMut
		id    any
		done  bool
		query func() Querier
		old   func(context.Context) (any, error)
	}
	// NodeMutation holds the parts of a mutation that depend on the node type.
	// It is embedded by the mutation types of the root generated package.
	NodeMutation[N any, ID comparable] struct{ nstate }
	// NodeMut is implemented by the mutation types of the root generated package.
	NodeMut interface {
		ent.Mutation
		nodeState() *nstate
		predicate() func(*sql.Selector)
	}
)

//nolint:unused // Implements NodeMut.
func (m *nstate) nodeState() *nstate { return m }

// InitMutation initializes a node mutation. The query function returns
// a new typed query builder, so interceptors observe the generated type.
func InitMutation[N any, ID comparable](m *NodeMutation[N, ID], self NodeMut, cfg *Config, node *Node) {
	m.nstate = nstate{cfg: cfg, node: node, self: self, query: func() Querier { return node.Query(cfg) }}
}

// MutationConfig returns the config of the mutation.
func MutationConfig(m NodeMut) *Config { return m.nodeState().cfg }

// SetMutationID sets the ID of the mutation. The old node is fetched lazily.
func SetMutationID[N any, ID comparable](m *NodeMutation[N, ID], id ID) {
	var (
		err   error
		once  sync.Once
		value any
	)
	m.id = id
	m.old = func(ctx context.Context) (any, error) {
		once.Do(func() {
			if m.done {
				err = errors.New("querying old values post mutation is not allowed")
				return
			}
			st := m.query().queryState()
			st.predicates = append(st.predicates, sql.FieldEQ(m.node.ID.Name, id))
			value, err = st.only(ctx)
		})
		return value, err
	}
}

// SetMutationNode sets the old node of the mutation.
func SetMutationNode[N any, ID comparable](m *NodeMutation[N, ID], node N, id ID) {
	m.id = id
	m.old = func(context.Context) (any, error) { return node, nil }
}

// ID returns the ID value in the mutation. Note that the ID is only available
// if it was provided to the builder or after it was returned from the database.
func (m *NodeMutation[N, ID]) ID() (id ID, exists bool) {
	if m.id == nil {
		return id, false
	}
	return m.id.(ID), true
}

// IDs queries the database and returns the entity ids that match the mutation's predicate.
func (m *NodeMutation[N, ID]) IDs(ctx context.Context) ([]ID, error) {
	switch op, self := m.self.Op(), m.self; {
	case op.Is(ent.OpUpdateOne|ent.OpDeleteOne) && m.id != nil:
		return []ID{m.id.(ID)}, nil
	case op.Is(ent.OpUpdateOne | ent.OpDeleteOne | ent.OpUpdate | ent.OpDelete):
		st := m.query().queryState()
		if p := self.predicate(); p != nil {
			st.predicates = append(st.predicates, p)
		}
		var ids []ID
		if err := st.ids(ctx, &ids); err != nil {
			return nil, err
		}
		return ids, nil
	default:
		return nil, fmt.Errorf("IDs is not allowed on %s operations", op)
	}
}

// OldField returns the old value of the field from the database.
func (m *NodeMutation[N, ID]) OldField(ctx context.Context, name string) (ent.Value, error) {
	f, ok := m.node.byName[name]
	if !ok {
		return nil, fmt.Errorf("unknown %s field %s", m.node.Type, name)
	}
	old, err := m.oldNode(ctx, name)
	if err != nil {
		return nil, err
	}
	v, _ := f.get(old)
	return v, nil
}

func (m *nstate) oldNode(ctx context.Context, name string) (any, error) {
	if m.id == nil || m.old == nil {
		return nil, fmt.Errorf("old value of %q requires an ID field in the mutation", name)
	}
	old, err := m.old(ctx)
	if err != nil {
		return nil, fmt.Errorf("querying old value for %q: %w", name, err)
	}
	return old, nil
}

// Old returns the old value of a field using its typed struct accessor.
func Old[N, V any, ID comparable](ctx context.Context, m *NodeMutation[N, ID], op ent.Op, name string, get func(N) V) (v V, err error) {
	if !op.Is(ent.OpUpdateOne) {
		return v, fmt.Errorf("old value of %q is only allowed on UpdateOne operations", name)
	}
	old, err := m.oldNode(ctx, name)
	if err != nil {
		return v, err
	}
	return get(old.(N)), nil
}
