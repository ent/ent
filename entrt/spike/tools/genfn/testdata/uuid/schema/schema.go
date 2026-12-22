package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/google/uuid"
)

type Project struct{ ent.Schema }

func (Project) Fields() []ent.Field {
	return []ent.Field{
		field.UUID("id", uuid.UUID{}).Default(uuid.New).StorageKey("project_key"),
		field.String("name"),
	}
}

func (Project) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("teams", Team.Type),
		edge.To("reviewers", Team.Type),
	}
}

type Team struct{ ent.Schema }

func (Team) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("project", Project.Type).Ref("teams").Unique(),
		edge.From("reviews", Project.Type).Ref("reviewers"),
	}
}

type Token struct{ ent.Schema }

func (Token) Fields() []ent.Field {
	return []ent.Field{field.UUID("id", uuid.UUID{})}
}

type Sheep struct{ ent.Schema }

func (Sheep) Fields() []ent.Field {
	return []ent.Field{field.String("schema")}
}
