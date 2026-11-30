// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

// Package check exercises the paths that start.go does not cover. The same file
// runs against the generated code of origin/master (build tag "baseline") and
// against the generic shells, so both must give the same answers.
package check

import (
	"context"
	"entgo.io/ent/examples/start/ent"
	"entgo.io/ent/examples/start/ent/car"
	"entgo.io/ent/examples/start/ent/group"
	"entgo.io/ent/examples/start/ent/hook"
	"entgo.io/ent/examples/start/ent/user"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	_ "github.com/mattn/go-sqlite3"
)

func TestFlows(t *testing.T) {
	ctx := context.Background()
	var queries []string
	drv, err := entsql.Open("sqlite3", "file:"+t.Name()+"?mode=memory&cache=shared&_fk=1")
	if err != nil {
		t.Fatal(err)
	}
	client := ent.NewClient(ent.Driver(dialect.DebugWithContext(drv, func(_ context.Context, v ...any) {
		queries = append(queries, fmt.Sprint(v...))
	})))
	defer client.Close()
	if err := client.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}
	queries = nil

	// Hooks observe the typed mutation, through the generic ent.Mutation surface too.
	var hooked []string
	client.User.Use(func(next ent.Mutator) ent.Mutator {
		return hook.UserFunc(func(ctx context.Context, m *ent.UserMutation) (ent.Value, error) {
			name, _ := m.Name()
			added := m.AddedEdges()
			sort.Strings(added)
			hooked = append(hooked, fmt.Sprintf("%s %s name=%q fields=%v added=%v", m.Op(), m.Type(), name, m.Fields(), added))
			return next.Mutate(ctx, m)
		})
	})
	// Interceptors observe the typed query and the typed result.
	var intercepted []string
	client.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			v, err := next.Query(ctx, q)
			intercepted = append(intercepted, fmt.Sprintf("%T->%T", q, v))
			return v, err
		})
	}))

	// Create, with a default, a validator, and bulk.
	if _, err := client.User.Create().SetAge(-1).Save(ctx); !ent.IsValidationError(err) {
		t.Fatalf("want validation error, got %v", err)
	}
	if _, err := client.User.Create().Save(ctx); !ent.IsValidationError(err) || !strings.Contains(err.Error(), `missing required field "User.age"`) {
		t.Fatalf("want missing field error, got %v", err)
	}
	a8m := client.User.Create().SetAge(30).SetName("a8m").SaveX(ctx)
	anon := client.User.Create().SetAge(20).SaveX(ctx)
	if anon.Name != "unknown" {
		t.Fatalf("default not applied: %q", anon.Name)
	}
	cars := client.Car.CreateBulk(
		client.Car.Create().SetModel("Tesla").SetRegisteredAt(time.Unix(100, 0)).SetOwner(a8m),
		client.Car.Create().SetModel("Ford").SetRegisteredAt(time.Unix(200, 0)).SetOwner(a8m),
		client.Car.Create().SetModel("Mazda").SetRegisteredAt(time.Unix(300, 0)),
	).SaveX(ctx)
	if len(cars) != 3 || cars[2].ID == 0 {
		t.Fatalf("bulk: %v", cars)
	}
	hub := client.Group.Create().SetName("GitHub").AddUsers(a8m, anon).SaveX(ctx)
	lab := client.Group.Create().SetName("GitLab").AddUsers(a8m).SaveX(ctx)

	// Eager loading: O2M, M2O, M2M in both directions, nested, with options.
	us := client.User.Query().
		WithCars(func(q *ent.CarQuery) { q.Order(car.ByModel()) }).
		WithGroups(func(q *ent.GroupQuery) {
			q.Order(group.ByName()).WithUsers(func(q *ent.UserQuery) { q.Order(user.ByID()) })
		}).
		Order(user.ByID()).
		AllX(ctx)
	var got []string
	for _, u := range us {
		line := u.Name + ":"
		for _, c := range u.Edges.Cars {
			line += " car=" + c.Model
		}
		for _, g := range u.Edges.Groups {
			line += fmt.Sprintf(" group=%s(%d users)", g.Name, len(g.Edges.Users))
		}
		got = append(got, line)
	}
	want := []string{"a8m: car=Ford car=Tesla group=GitHub(2 users) group=GitLab(1 users)", "unknown: group=GitHub(2 users)"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("eager loading:\n got %v\nwant %v", got, want)
	}
	if _, err := us[0].Edges.CarsOrErr(); err != nil {
		t.Fatal(err)
	}
	withOwner := client.Car.Query().WithOwner().Order(car.ByModel()).AllX(ctx)
	if withOwner[0].Edges.Owner.Name != "a8m" || withOwner[1].Edges.Owner != nil {
		t.Fatalf("M2O eager loading: %v", withOwner)
	}
	if _, err := withOwner[1].Edges.OwnerOrErr(); !ent.IsNotFound(err) {
		t.Fatalf("want not found, got %v", err)
	}
	if _, err := cars[0].Edges.OwnerOrErr(); !ent.IsNotLoaded(err) {
		t.Fatalf("want not loaded, got %v", err)
	}

	// Query helpers.
	if n := client.User.Query().Where(user.HasGroupsWith(group.Name("GitLab"))).CountX(ctx); n != 1 {
		t.Fatalf("count: %d", n)
	}
	if ids := hub.QueryUsers().Order(user.ByID()).IDsX(ctx); fmt.Sprint(ids) != fmt.Sprint([]int{a8m.ID, anon.ID}) {
		t.Fatalf("ids: %v", ids)
	}
	if !client.Car.Query().Where(car.HasOwner()).ExistX(ctx) || client.Group.Query().Where(group.Name("x")).ExistX(ctx) {
		t.Fatal("exist")
	}
	if _, err := client.User.Query().Only(ctx); !ent.IsNotSingular(err) {
		t.Fatalf("want not singular, got %v", err)
	}
	if _, err := client.Group.Query().Where(group.Name("x")).First(ctx); !ent.IsNotFound(err) {
		t.Fatalf("want not found, got %v", err)
	}
	if names := client.User.Query().Order(user.ByName()).Select(user.FieldName).StringsX(ctx); fmt.Sprint(names) != "[a8m unknown]" {
		t.Fatalf("select: %v", names)
	}
	var grouped []struct {
		Name string `json:"name"`
		Sum  int    `json:"sum"`
	}
	client.User.Query().GroupBy(user.FieldName).Aggregate(ent.As(ent.Sum(user.FieldAge), "sum")).ScanX(ctx, &grouped)
	sort.Slice(grouped, func(i, j int) bool { return grouped[i].Name < grouped[j].Name })
	if fmt.Sprint(grouped) != "[{a8m 30} {unknown 20}]" {
		t.Fatalf("group by: %v", grouped)
	}
	base := client.Car.Query().Where(car.HasOwner())
	if n := base.Clone().Where(car.Model("Ford")).CountX(ctx); n != 1 || base.CountX(ctx) != 2 {
		t.Fatalf("clone: %d", n)
	}
	if n := client.User.Query().Limit(1).Offset(1).Order(user.ByID()).OnlyX(ctx); n.ID != anon.ID {
		t.Fatalf("limit/offset: %v", n)
	}

	// Update: set, add, edges, old values, select, and bulk update.
	var old []string
	client.User.Use(hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.UserFunc(func(ctx context.Context, m *ent.UserMutation) (ent.Value, error) {
			age, err := m.OldAge(ctx)
			if err != nil {
				return nil, err
			}
			v, err := m.OldField(ctx, user.FieldName)
			if err != nil {
				return nil, err
			}
			id, _ := m.ID()
			ids, _ := m.IDs(ctx)
			old = append(old, fmt.Sprintf("id=%d ids=%v age=%d name=%v", id, ids, age, v))
			return next.Mutate(ctx, m)
		})
	}, ent.OpUpdateOne))
	a8m = a8m.Update().AddAge(1).SetName("ariel").RemoveCars(cars[0]).AddCars(cars[2]).SaveX(ctx)
	if a8m.Age != 31 || a8m.Name != "ariel" {
		t.Fatalf("update one: %v", a8m)
	}
	if models := a8m.QueryCars().Order(car.ByModel()).Select(car.FieldModel).StringsX(ctx); fmt.Sprint(models) != "[Ford Mazda]" {
		t.Fatalf("edges after update: %v", models)
	}
	anon = client.User.UpdateOneID(anon.ID).SetAge(21).Select(user.FieldAge).SaveX(ctx)
	if anon.Age != 21 || anon.Name != "" {
		t.Fatalf("update one with select: %v", anon)
	}
	if n := client.User.Update().Where(user.AgeGT(1)).AddAge(10).SaveX(ctx); n != 2 {
		t.Fatalf("update: %d", n)
	}
	if err := client.User.UpdateOneID(1000).SetAge(1).Exec(ctx); !ent.IsNotFound(err) {
		t.Fatalf("want not found, got %v", err)
	}
	if n := client.Car.Update().Where(car.Model("Mazda")).ClearOwner().SaveX(ctx); n != 1 {
		t.Fatalf("clear edge: %d", n)
	}
	if err := client.Group.Update().SetName("!").Exec(ctx); !ent.IsValidationError(err) {
		t.Fatalf("want validation error, got %v", err)
	}

	// The name-based ent.Mutation surface and the generic client.Mutate.
	m := client.User.Create().Mutation()
	if err := m.SetField(user.FieldAge, "x"); err == nil {
		t.Fatal("want type error")
	}
	if err := m.SetField(user.FieldAge, 5); err != nil {
		t.Fatal(err)
	}
	if err := m.AddField(user.FieldName, "x"); err == nil {
		t.Fatal("want numeric error")
	}
	m.AddGroupIDs(lab.ID)
	if v, err := client.Mutate(ctx, m); err != nil || v.(*ent.User).Age != 5 {
		t.Fatalf("mutate: %v %v", v, err)
	}
	if n := lab.QueryUsers().CountX(ctx); n != 2 {
		t.Fatalf("mutate edges: %d", n)
	}

	// Transactions: rollback discards, and entities returned from a tx can unwrap.
	tx, err := client.Tx(ctx)
	if err != nil {
		t.Fatal(err)
	}
	txu := tx.User.Create().SetAge(1).SetName("tx").SaveX(ctx)
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if client.User.Query().Where(user.Name("tx")).ExistX(ctx) {
		t.Fatal("rollback did not discard")
	}
	if n := txu.Unwrap().QueryCars().CountX(ctx); n != 0 {
		t.Fatalf("unwrap: %d", n)
	}

	// Delete.
	if err := client.Car.DeleteOneID(1000).Exec(ctx); !ent.IsNotFound(err) {
		t.Fatalf("want not found, got %v", err)
	}
	client.Car.DeleteOne(cars[0]).ExecX(ctx)
	if n := client.Car.Delete().Where(car.Not(car.HasOwner())).ExecX(ctx); n != 1 {
		t.Fatalf("delete: %d", n)
	}
	client.User.DeleteOne(a8m).ExecX(ctx)
	if n := client.Car.Query().Where(car.HasOwner()).CountX(ctx); n != 0 {
		t.Fatalf("owner not cleared: %d", n)
	}

	report := strings.Join(hooked, "\n") + "\n--\n" + strings.Join(old, "\n") + "\n--\n" + strings.Join(intercepted, "\n") + "\n--\n" + strings.Join(queries, "\n")
	t.Log("\n" + report)
}
