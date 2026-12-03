// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

//go:build go1.27

// Package startgm runs the flow of examples/start/start.go on the API that
// Go 1.27 generic methods allow: typed handles instead of generated methods.
package startgm

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"entgo.io/ent"
	"entgo.io/ent/entrt/spike/gm"
	. "entgo.io/ent/examples/startgm/ent"

	_ "github.com/mattn/go-sqlite3"
)

func TestStart(t *testing.T) {
	ctx := context.Background()
	client, err := Open("sqlite3", "file:startgm?mode=memory&cache=shared&_fk=1")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}

	// A hook reads the mutation through the same handles.
	var hooked []string
	client.User.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if name, ok := m.(*gm.Mutation[*User, int]).Get(Users.Name); ok {
				hooked = append(hooked, fmt.Sprint(m.Op(), " ", name))
			}
			return next.Mutate(ctx, m)
		})
	})

	// Create: one Set method for every field. The value type follows the handle.
	a8m, err := client.User.Create().Set(Users.Age, 30).Set(Users.Name, "a8m").Save(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if a8m.Age != 30 || a8m.Name != "a8m" {
		t.Fatalf("unexpected user: %v", a8m)
	}
	// The default of the name field and the validator of the age field apply.
	if u := client.User.Create().Set(Users.Age, 1).SaveX(ctx); u.Name != "unknown" {
		t.Fatalf("default not applied: %v", u)
	}
	if _, err := client.User.Create().Set(Users.Age, -1).Save(ctx); err == nil {
		t.Fatal("expected a validation error for a negative age")
	}

	// Query with typed predicates.
	if got := client.User.Query().Where(Users.Name.EQ("a8m")).OnlyX(ctx); got.ID != a8m.ID {
		t.Fatalf("unexpected user: %v", got)
	}

	// Edges: Link takes nodes of the edge's target type.
	tesla := client.Car.Create().Set(Cars.Model, "Tesla").Set(Cars.RegisteredAt, time.Now()).Link(Cars.Owner, a8m).SaveX(ctx)
	ford := client.Car.Create().Set(Cars.Model, "Ford").Set(Cars.RegisteredAt, time.Now()).SaveX(ctx)
	a8m = client.User.UpdateOne(a8m).Link(Users.Cars, ford).Add(Users.Age, 1).SaveX(ctx)
	if a8m.Age != 31 {
		t.Fatalf("age was not incremented: %v", a8m)
	}
	github := client.Group.Create().Set(Groups.Name, "GitHub").Link(Groups.Users, a8m).SaveX(ctx)

	// Traversal from a node, and from a query. The result type follows the edge.
	models, err := client.User.QueryEdge(a8m, Users.Cars).Order(Cars.Model.Asc()).Pluck(ctx, Cars.Model)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(models, []string{"Ford", "Tesla"}) {
		t.Fatalf("unexpected models: %v", models)
	}
	cars := client.Group.Query().Where(Groups.Name.EQ("GitHub")).QueryEdge(Groups.Users).QueryEdge(Users.Cars).AllX(ctx)
	if len(cars) != 2 {
		t.Fatalf("unexpected cars of the group: %v", cars)
	}
	if owner := client.Car.QueryEdge(tesla, Cars.Owner).OnlyX(ctx); owner.ID != a8m.ID {
		t.Fatalf("unexpected owner: %v", owner)
	}

	// Eager loading, nested, with options typed by the edge's target.
	groups := client.Group.Query().
		With(Groups.Users, func(q *gm.Query[*User, int]) {
			q.With(Users.Cars, func(q *gm.Query[*Car, int]) { q.Order(Cars.Model.Desc()) })
		}).
		AllX(ctx)
	if len(groups) != 1 || groups[0].ID != github.ID || len(groups[0].Edges.Users) != 1 {
		t.Fatalf("unexpected groups: %v", groups)
	}
	if loaded := groups[0].Edges.Users[0].Edges.Cars; len(loaded) != 2 || loaded[0].Model != "Tesla" {
		t.Fatalf("unexpected eager-loaded cars: %v", loaded)
	}

	// Update and delete by predicate.
	if n := client.Car.Update().Where(Cars.Model.EQ("Ford")).Set(Cars.Model, "Mazda").SaveX(ctx); n != 1 {
		t.Fatalf("updated %d cars", n)
	}
	if n := client.Car.Delete().Where(Cars.Model.In("Mazda", "Tesla")).ExecX(ctx); n != 2 {
		t.Fatalf("deleted %d cars", n)
	}
	if n := client.Car.Query().CountX(ctx); n != 0 {
		t.Fatalf("%d cars left", n)
	}

	// Defaults are set before the hooks run, and validators run after them,
	// so the hook also observes the create with a default name and the rejected one.
	if want := []string{"OpCreate a8m", "OpCreate unknown", "OpCreate unknown"}; !slices.Equal(hooked, want) {
		t.Fatalf("hook observed %v, want %v", hooked, want)
	}
}
