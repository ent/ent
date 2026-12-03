// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

//go:generate go run entgo.io/ent/entrt/spike/tools/genfn -target ../ent -package entgo.io/ent/examples/startfn/ent .

package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/examples/start/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type Car struct{ schema.Car }
type Group struct{ schema.Group }
type User struct{ schema.User }
type Project struct{ ent.Schema }

func (User) Edges() []ent.Edge {
	return append(schema.User{}.Edges(),
		edge.From("project", Project.Type).Ref("members").Unique(),
		edge.From("reviews", Project.Type).Ref("reviewers"),
	)
}

func (Project) Fields() []ent.Field {
	return []ent.Field{field.UUID("id", uuid.UUID{}).Default(uuid.New), field.String("name")}
}

func (Project) Edges() []ent.Edge {
	return []ent.Edge{edge.To("members", User.Type), edge.To("reviewers", User.Type)}
}
