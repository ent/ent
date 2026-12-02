// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package startfn

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/entrt/spike/fn"
	. "entgo.io/ent/examples/startfn/ent"
	"entgo.io/ent/examples/startfn/ent/cars"
	"entgo.io/ent/examples/startfn/ent/groups"
	"entgo.io/ent/examples/startfn/ent/projects"
	"entgo.io/ent/examples/startfn/ent/users"

	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestStart(t *testing.T) {
	ctx := context.Background()
	c := must(Open("sqlite3", "file:startfn?mode=memory&cache=shared&_fk=1"))
	defer c.Close()
	if err := c.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	var hooked []string
	fn.Use(c, users.Schema, func(next fn.Mutator[*User, int]) fn.Mutator[*User, int] {
		return func(ctx context.Context, m fn.Mutation[*User, int]) (ent.Value, error) {
			if name, ok := fn.Get(m, users.Name); ok {
				hooked = append(hooked, fmt.Sprint(fn.Op(m), " ", name))
			}
			return next(ctx, m)
		}
	})

	var user *User = must(fn.Create(ctx, c, users.Schema, fn.Set(users.Age, 30), fn.Set(users.Name, "a8m")))
	if user.Age != 30 || user.Name != "a8m" {
		t.Fatalf("unexpected user: %v", user)
	}
	if u := must(fn.Create(ctx, c, users.Schema, fn.Set(users.Age, 1))); u.Name != "unknown" {
		t.Fatalf("default not applied: %v", u)
	}
	if _, err := fn.Create(ctx, c, users.Schema, fn.Set(users.Age, -1)); err == nil {
		t.Fatal("expected the age validator to reject a negative age")
	}
	if got := must(fn.Only(ctx, fn.From(c, users.Schema, fn.Where(fn.EQ(users.Name, "a8m"))))); got.ID != user.ID {
		t.Fatalf("unexpected user: %v", got)
	}

	now := time.Unix(1_000_000, 0).UTC()
	tesla := must(fn.Create(ctx, c, cars.Schema, fn.Set(cars.Model, "Tesla"), fn.Set(cars.RegisteredAt, now), fn.Link(cars.Owner, user)))
	ford := must(fn.Create(ctx, c, cars.Schema, fn.Set(cars.Model, "Ford"), fn.Set(cars.RegisteredAt, now)))
	user = must(fn.UpdateOne(ctx, c, users.Schema, user, fn.Add(users.Age, 1), fn.Link(users.Cars, ford)))
	if user.Age != 31 {
		t.Fatalf("age was not incremented: %v", user)
	}
	github := must(fn.Create(ctx, c, groups.Schema, fn.Set(groups.Name, "GitHub"), fn.Link(groups.Users, user)))

	var models []string = must(fn.Pluck(ctx, fn.Neighbors(c, user, users.Cars, fn.OrderBy(fn.Asc(cars.Model))), cars.Model))
	if !slices.Equal(models, []string{"Ford", "Tesla"}) {
		t.Fatalf("unexpected models: %v", models)
	}
	group := fn.From(c, groups.Schema, fn.Where(fn.EQ(groups.Name, "GitHub")))
	var groupCars []*Car = must(fn.All(ctx, fn.Traverse(fn.Traverse(group, groups.Users), users.Cars)))
	if len(groupCars) != 2 {
		t.Fatalf("unexpected cars of the group: %v", groupCars)
	}
	if owner := must(fn.Only(ctx, fn.Neighbors(c, tesla, cars.Owner))); owner.ID != user.ID {
		t.Fatalf("unexpected owner: %v", owner)
	}

	loadedGroups := must(fn.All(ctx, fn.From(c, groups.Schema,
		fn.With(groups.Users, fn.With(users.Cars, fn.OrderBy(fn.Desc(cars.Model)))),
	)))
	if len(loadedGroups) != 1 || loadedGroups[0].ID != github.ID || len(loadedGroups[0].Edges.Users) != 1 {
		t.Fatalf("unexpected groups: %v", loadedGroups)
	}
	if loaded := loadedGroups[0].Edges.Users[0].Edges.Cars; len(loaded) != 2 || loaded[0].Model != "Tesla" || loaded[1].Model != "Ford" {
		t.Fatalf("unexpected eager-loaded cars: %v", loaded)
	}

	if n := must(fn.Update(ctx, c, cars.Schema, fn.EQ(cars.Model, "Ford"), fn.Set(cars.Model, "Mazda"))); n != 1 {
		t.Fatalf("updated %d cars", n)
	}
	if n := must(fn.Delete(ctx, c, cars.Schema, fn.In(cars.Model, "Mazda", "Tesla"))); n != 2 {
		t.Fatalf("deleted %d cars", n)
	}
	if n := must(fn.Count(ctx, fn.From(c, cars.Schema))); n != 0 {
		t.Fatalf("%d cars left", n)
	}
	if want := []string{"OpCreate a8m", "OpCreate unknown", "OpCreate unknown"}; !slices.Equal(hooked, want) {
		t.Fatalf("hook observed %v, want %v", hooked, want)
	}
}

func TestMixedIDs(t *testing.T) {
	ctx := context.Background()
	c := must(Open("sqlite3", "file:startfn-uuid?mode=memory&cache=shared&_fk=1"))
	defer c.Close()
	if err := c.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}
	a := must(fn.Create(ctx, c, projects.Schema, fn.Set(projects.Name, "members")))
	b := must(fn.Create(ctx, c, projects.Schema, fn.Set(projects.Name, "reviews")))
	if a.ID == uuid.Nil || b.ID == uuid.Nil || a.ID == b.ID {
		t.Fatalf("bad default UUIDs: %v, %v", a.ID, b.ID)
	}
	u := must(fn.Create(ctx, c, users.Schema, fn.Set(users.Age, 3), fn.Link(users.Project, a), fn.Link(users.Reviews, b)))
	if got := must(fn.GetID(ctx, c, projects.Schema, a.ID)); got.Name != a.Name {
		t.Fatalf("GetID returned %v for %v", got, a.ID)
	}
	var ids []uuid.UUID = must(fn.IDs(ctx, fn.From(c, projects.Schema, fn.Where(fn.EQ(projects.Name, b.Name)))))
	if !slices.Equal(ids, []uuid.UUID{b.ID}) {
		t.Fatalf("UUID IDs = %v", ids)
	}
	var userIDs []int = must(fn.IDs(ctx, fn.Neighbors(c, a, projects.Members)))
	if !slices.Equal(userIDs, []int{u.ID}) {
		t.Fatalf("int IDs = %v", userIDs)
	}
	if p := must(fn.Only(ctx, fn.Neighbors(c, u, users.Reviews))); p.ID != b.ID {
		t.Fatalf("review traversal = %v", p)
	}
	if p := must(fn.Only(ctx, fn.Traverse(fn.From(c, users.Schema), users.Project))); p.ID != a.ID {
		t.Fatalf("project traversal = %v", p)
	}
	if reviewer := must(fn.Only(ctx, fn.Neighbors(c, b, projects.Reviewers))); reviewer.ID != u.ID {
		t.Fatalf("reviewer traversal = %v", reviewer)
	}
	got := must(fn.Only(ctx, fn.From(c, users.Schema, fn.With(users.Project), fn.With(users.Reviews))))
	if got.Edges.Project == nil || got.Edges.Project.ID != a.ID || len(got.Edges.Reviews) != 1 || got.Edges.Reviews[0].ID != b.ID {
		t.Fatalf("UUID eager load = %+v", got.Edges)
	}
	ps := must(fn.All(ctx, fn.From(c, projects.Schema, fn.OrderBy(fn.Asc(projects.Name)), fn.With(projects.Members), fn.With(projects.Reviewers))))
	if len(ps) != 2 || len(ps[0].Edges.Members) != 1 || ps[0].Edges.Members[0].ID != u.ID ||
		len(ps[0].Edges.Reviewers) != 0 || len(ps[1].Edges.Members) != 0 ||
		len(ps[1].Edges.Reviewers) != 1 || ps[1].Edges.Reviewers[0].ID != u.ID {
		t.Fatalf("int eager load = %+v", ps)
	}
	fn.Use(c, projects.Schema, func(next fn.Mutator[*Project, uuid.UUID]) fn.Mutator[*Project, uuid.UUID] {
		return func(ctx context.Context, m fn.Mutation[*Project, uuid.UUID]) (ent.Value, error) {
			id, ok := fn.MutationID(m)
			if !ok || id != b.ID || fn.Op(m) != ent.OpUpdateOne {
				return nil, fmt.Errorf("hook: unexpected ID %v and operation %s", id, fn.Op(m))
			}
			name, ok := fn.Get(m, projects.Name)
			if !ok || name != "requested" {
				return nil, fmt.Errorf("hook: unexpected name %q", name)
			}
			if err := fn.SetField(m, projects.Name, "rewritten"); err != nil {
				return nil, err
			}
			return next(ctx, m)
		}
	})
	if p := must(fn.UpdateOne(ctx, c, projects.Schema, b, fn.Set(projects.Name, "requested"))); p.Name != "rewritten" {
		t.Fatalf("hook did not update name: %v", p)
	}
}

func TestTypedInterceptor(t *testing.T) {
	ctx := context.Background()
	c := must(Open("sqlite3", "file:startfn-observer?mode=memory&cache=shared&_fk=1"))
	defer c.Close()
	if err := c.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}
	var mutationTypes []string
	fn.UseAll(c, func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			mutationTypes = append(mutationTypes, m.Type())
			return next.Mutate(ctx, m)
		})
	})
	var queries int
	fn.InterceptAll(c, ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			queries++
			return next.Query(ctx, q)
		})
	}))
	a := must(fn.Create(ctx, c, users.Schema, fn.Set(users.Age, 29)))
	b := must(fn.Create(ctx, c, users.Schema, fn.Set(users.Age, 30)))
	g := must(fn.Create(ctx, c, groups.Schema, fn.Set(groups.Name, "group"), fn.Link(groups.Users, a, b)))
	var observed []int
	fn.Intercept(c, users.Schema, func(_ context.Context, s fn.Source[*User, int]) error {
		fn.Apply(s, fn.Where(fn.EQ(users.Age, 30)), fn.Limit(users.Schema, 1))
		return nil
	}, func(_ context.Context, rows []*User) error {
		for _, u := range rows {
			observed = append(observed, u.ID)
		}
		return nil
	})
	if rows := must(fn.All(ctx, fn.From(c, users.Schema))); len(rows) != 1 || rows[0].ID != b.ID {
		t.Fatalf("intercepted query returned %v", rows)
	}
	if got := must(fn.Only(ctx, fn.From(c, groups.Schema, fn.Where(fn.EQ(groups.ID, g.ID)), fn.With(groups.Users)))); len(got.Edges.Users) != 1 || got.Edges.Users[0].ID != b.ID {
		t.Fatalf("intercepted eager load returned %v", got.Edges.Users)
	}
	if count := must(fn.Count(ctx, fn.From(c, users.Schema))); count != 2 || !slices.Equal(observed, []int{b.ID, b.ID}) {
		t.Fatalf("scalar query count = %d, observed nodes = %v", count, observed)
	}
	if queries != 4 || !slices.Equal(mutationTypes, []string{"User", "User", "Group"}) {
		t.Fatalf("global observers saw %d queries and %v mutations", queries, mutationTypes)
	}
}
