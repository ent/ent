package invalid

import (
	"context"

	"entgo.io/ent/entrt/spike/fn"
	"entgo.io/ent/examples/startfn/ent"
	"entgo.io/ent/examples/startfn/ent/cars"
	"entgo.io/ent/examples/startfn/ent/groups"
	"entgo.io/ent/examples/startfn/ent/projects"
	"entgo.io/ent/examples/startfn/ent/users"
	"github.com/google/uuid"
)

func invalid(ctx context.Context, c *ent.Client, u *ent.User, m fn.Mutation[*ent.User, int]) {
	fn.Set(users.Age, "30")                                     // want rejection
	fn.Create(ctx, c, users.Schema, fn.Set(groups.Name, "g"))   // want rejection
	fn.From(c, users.Schema, fn.Where(fn.EQ(groups.Name, "g"))) // want rejection
	fn.From(c, users.Schema, fn.OrderBy(fn.Asc(groups.Name)))   // want rejection
	fn.From(c, users.Schema, fn.With(groups.Users))             // want rejection
	fn.With(groups.Users, fn.With(cars.Owner))                  // want rejection
	fn.Traverse(fn.From(c, users.Schema), groups.Users)         // want rejection
	fn.Link(users.Cars, u)                                      // want rejection
	fn.GetID(ctx, c, projects.Schema, 42)                       // want rejection
	fn.Create(ctx, c, users.Schema, fn.Add(users.Age, 1))       // want rejection
	fn.Get(m, projects.Name)                                    // want rejection
	fn.SetField(m, projects.Name, "g")                          // want rejection
	var intIDs []int
	intIDs, _ = fn.IDs(ctx, fn.From(c, projects.Schema)) // want rejection
	_ = intIDs
	var uuidIDs []uuid.UUID
	uuidIDs, _ = fn.IDs(ctx, fn.From(c, users.Schema)) // want rejection
	_ = uuidIDs
}
