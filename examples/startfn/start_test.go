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
	fn.Use(c, Users.Schema, func(next fn.Mutator) fn.Mutator {
		return func(ctx context.Context, m *fn.Mutation) (ent.Value, error) {
			if name, ok := fn.Get(m, Users.Name); ok {
				hooked = append(hooked, fmt.Sprint(m.Op(), " ", name))
			}
			return next(ctx, m)
		}
	})

	var user *User = must(fn.Create(ctx, c, Users.Schema, fn.Set(Users.Age, 30), fn.Set(Users.Name, "a8m")))
	if user.Age != 30 || user.Name != "a8m" {
		t.Fatalf("unexpected user: %v", user)
	}
	if u := must(fn.Create(ctx, c, Users.Schema, fn.Set(Users.Age, 1))); u.Name != "unknown" {
		t.Fatalf("default not applied: %v", u)
	}
	if _, err := fn.Create(ctx, c, Users.Schema, fn.Set(Users.Age, -1)); err == nil {
		t.Fatal("expected the age validator to reject a negative age")
	}
	if got := must(fn.Only(ctx, fn.From(c, Users.Schema, fn.Where(fn.EQ(Users.Name, "a8m"))))); got.ID != user.ID {
		t.Fatalf("unexpected user: %v", got)
	}

	now := time.Unix(1_000_000, 0).UTC()
	tesla := must(fn.Create(ctx, c, Cars.Schema, fn.Set(Cars.Model, "Tesla"), fn.Set(Cars.RegisteredAt, now), fn.Link(Cars.Owner, user)))
	ford := must(fn.Create(ctx, c, Cars.Schema, fn.Set(Cars.Model, "Ford"), fn.Set(Cars.RegisteredAt, now)))
	user = must(fn.UpdateOne(ctx, c, Users.Schema, user, fn.Add(Users.Age, 1), fn.Link(Users.Cars, ford)))
	if user.Age != 31 {
		t.Fatalf("age was not incremented: %v", user)
	}
	github := must(fn.Create(ctx, c, Groups.Schema, fn.Set(Groups.Name, "GitHub"), fn.Link(Groups.Users, user)))

	var models []string = must(fn.Pluck(ctx, fn.Neighbors(c, user, Users.Cars, fn.OrderBy(fn.Asc(Cars.Model))), Cars.Model))
	if !slices.Equal(models, []string{"Ford", "Tesla"}) {
		t.Fatalf("unexpected models: %v", models)
	}
	group := fn.From(c, Groups.Schema, fn.Where(fn.EQ(Groups.Name, "GitHub")))
	var cars []*Car = must(fn.All(ctx, fn.Traverse(fn.Traverse(group, Groups.Users), Users.Cars)))
	if len(cars) != 2 {
		t.Fatalf("unexpected cars of the group: %v", cars)
	}
	if owner := must(fn.Only(ctx, fn.Neighbors(c, tesla, Cars.Owner))); owner.ID != user.ID {
		t.Fatalf("unexpected owner: %v", owner)
	}

	groups := must(fn.All(ctx, fn.From(c, Groups.Schema,
		fn.With(Groups.Users, fn.With(Users.Cars, fn.OrderBy(fn.Desc(Cars.Model)))),
	)))
	if len(groups) != 1 || groups[0].ID != github.ID || len(groups[0].Edges.Users) != 1 {
		t.Fatalf("unexpected groups: %v", groups)
	}
	if loaded := groups[0].Edges.Users[0].Edges.Cars; len(loaded) != 2 || loaded[0].Model != "Tesla" || loaded[1].Model != "Ford" {
		t.Fatalf("unexpected eager-loaded cars: %v", loaded)
	}

	if n := must(fn.Update(ctx, c, Cars.Schema, fn.EQ(Cars.Model, "Ford"), fn.Set(Cars.Model, "Mazda"))); n != 1 {
		t.Fatalf("updated %d cars", n)
	}
	if n := must(fn.Delete(ctx, c, Cars.Schema, fn.In(Cars.Model, "Mazda", "Tesla"))); n != 2 {
		t.Fatalf("deleted %d cars", n)
	}
	if n := must(fn.Count(ctx, fn.From(c, Cars.Schema))); n != 0 {
		t.Fatalf("%d cars left", n)
	}
	if want := []string{"OpCreate a8m", "OpCreate unknown", "OpCreate unknown"}; !slices.Equal(hooked, want) {
		t.Fatalf("hook observed %v, want %v", hooked, want)
	}
}
