package uuidtest

import (
	"context"
	"errors"
	"testing"

	"entgo.io/ent/entrt"
	"entgo.io/ent/entrt/spike/fn"
	"example.com/uuidtest/ent"
	"github.com/google/uuid"
	_ "github.com/mattn/go-sqlite3"
)

func TestUUIDRoundTrip(t *testing.T) {
	ctx := context.Background()
	c, err := ent.Open("sqlite3", "file:uuidtest?mode=memory&cache=shared&_fk=1")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Schema.Create(ctx); err != nil {
		t.Fatal(err)
	}
	project, err := fn.Create(ctx, c, ent.Projects.Schema, fn.Set(ent.Projects.Name, "default"))
	if err != nil || project.ID == uuid.Nil {
		t.Fatalf("UUID default: %v, %v", project, err)
	}
	explicit := uuid.MustParse("91b635fb-41a1-4f6a-847b-c37cf26ccff2")
	other, err := fn.Create(ctx, c, ent.Projects.Schema, fn.Set(ent.Projects.ID, explicit), fn.Set(ent.Projects.Name, "explicit"))
	if err != nil || other.ID != explicit {
		t.Fatalf("explicit UUID: %v, %v", other, err)
	}
	if _, err := fn.Create(ctx, c, ent.Tokens.Schema); !errors.As(err, new(*entrt.ValidationError)) {
		t.Fatalf("missing UUID should fail validation, got %v", err)
	}
	if token, err := fn.Create(ctx, c, ent.Tokens.Schema, fn.Set(ent.Tokens.ID, explicit)); err != nil || token.ID != explicit {
		t.Fatalf("UUID without default: %v, %v", token, err)
	}
	team, err := fn.Create(ctx, c, ent.Teams.Schema, fn.Link(ent.Teams.Project, project), fn.Link(ent.Teams.Reviews, other))
	if err != nil {
		t.Fatal(err)
	}
	got, err := fn.Only(ctx, fn.From(c, ent.Teams.Schema, fn.With(ent.Teams.Project), fn.With(ent.Teams.Reviews)))
	if err != nil || got.Edges.Project == nil || got.Edges.Project.ID != project.ID ||
		len(got.Edges.Reviews) != 1 || got.Edges.Reviews[0].ID != explicit {
		t.Fatalf("eager load UUID from int: %+v, %v", got, err)
	}
	for _, tc := range []struct {
		id   uuid.UUID
		with fn.Option[*ent.Project]
		get  func(*ent.Project) []*ent.Team
	}{
		{project.ID, fn.With(ent.Projects.Teams), func(p *ent.Project) []*ent.Team { return p.Edges.Teams }},
		{explicit, fn.With(ent.Projects.Reviewers), func(p *ent.Project) []*ent.Team { return p.Edges.Reviewers }},
	} {
		got, err := fn.Only(ctx, fn.From(c, ent.Projects.Schema, fn.Where(fn.EQ(ent.Projects.ID, tc.id)), tc.with))
		if err != nil || got.ID != tc.id || len(tc.get(got)) != 1 || tc.get(got)[0].ID != team.ID {
			t.Fatalf("eager load int from UUID %s: %+v, %v", tc.id, got, err)
		}
	}
	gotProject, err := fn.UpdateOne(ctx, c, ent.Projects.Schema, other, fn.Set(ent.Projects.Name, "updated"))
	if err != nil || gotProject.ID != explicit || gotProject.Name != "updated" {
		t.Fatalf("update by UUID: %v, %v", gotProject, err)
	}
	if _, err := fn.UpdateOne(ctx, c, ent.Projects.Schema, gotProject, fn.Set(ent.Projects.ID, project.ID)); err == nil {
		t.Fatal("expected an error when attempting to change the primary key")
	}
}
