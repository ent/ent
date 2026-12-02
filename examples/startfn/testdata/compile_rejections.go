package invalid

import (
	"context"

	"entgo.io/ent/entrt/spike/fn"
	"entgo.io/ent/examples/startfn/ent"
	"github.com/google/uuid"
)

func invalid(ctx context.Context, c *ent.Client, u *ent.User, m fn.Mutation[*ent.User, int]) {
	fn.Set(ent.Users.Age, "30")                                         // want rejection
	fn.Create(ctx, c, ent.Users.Schema, fn.Set(ent.Groups.Name, "g"))   // want rejection
	fn.From(c, ent.Users.Schema, fn.Where(fn.EQ(ent.Groups.Name, "g"))) // want rejection
	fn.From(c, ent.Users.Schema, fn.OrderBy(fn.Asc(ent.Groups.Name)))   // want rejection
	fn.From(c, ent.Users.Schema, fn.With(ent.Groups.Users))             // want rejection
	fn.With(ent.Groups.Users, fn.With(ent.Cars.Owner))                  // want rejection
	fn.Traverse(fn.From(c, ent.Users.Schema), ent.Groups.Users)         // want rejection
	fn.Link(ent.Users.Cars, u)                                          // want rejection
	fn.GetID(ctx, c, ent.Projects.Schema, 42)                           // want rejection
	fn.Create(ctx, c, ent.Users.Schema, fn.Add(ent.Users.Age, 1))       // want rejection
	fn.Get(m, ent.Projects.Name)                                        // want rejection
	fn.SetField(m, ent.Projects.Name, "g")                              // want rejection
	var intIDs []int
	intIDs, _ = fn.IDs(ctx, fn.From(c, ent.Projects.Schema)) // want rejection
	_ = intIDs
	var uuidIDs []uuid.UUID
	uuidIDs, _ = fn.IDs(ctx, fn.From(c, ent.Users.Schema)) // want rejection
	_ = uuidIDs
}
