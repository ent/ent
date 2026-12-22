// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package nohandles_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	"entgo.io/ent/entrt/spike/fn"
	"entgo.io/ent/examples/startfn/ent"
	"entgo.io/ent/examples/startfn/ent/users"
	_ "github.com/mattn/go-sqlite3"
)

// This test binary does not import the target handle package ent/cars.
func TestLoadAndTraverseWithoutTargetHandles(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite3", "file:nohandles?mode=memory&cache=shared&_fk=1")
	if err != nil {
		t.Fatal(err)
	}
	c := ent.NewClient(entsql.OpenDB(dialect.SQLite, db))
	defer c.Close()
	if err := c.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}
	u, err := fn.Create(ctx, c, users.Schema, fn.Set(users.Age, 30))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO cars (model, registered_at, user_cars) VALUES (?, ?, ?)", "Fiat", time.Unix(1, 0).UTC(), u.ID); err != nil {
		t.Fatal(err)
	}
	got, err := fn.Only(ctx, fn.From(c, users.Schema, fn.Where(fn.EQ(users.ID, u.ID)), fn.With(users.Cars)))
	if err != nil || len(got.Edges.Cars) != 1 || got.Edges.Cars[0].Model != "Fiat" {
		t.Fatalf("eager-loaded user = %v, err = %v", got, err)
	}
	var car *ent.Car
	car, err = fn.Only(ctx, fn.Traverse(fn.From(c, users.Schema, fn.Where(fn.EQ(users.ID, u.ID))), users.Cars))
	if err != nil || car.ID != got.Edges.Cars[0].ID {
		t.Fatalf("traversed car = %v, err = %v", car, err)
	}
}
