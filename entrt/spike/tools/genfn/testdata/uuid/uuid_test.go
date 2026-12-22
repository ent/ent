package uuidtest

import (
	"context"
	"errors"
	"testing"

	"entgo.io/ent/entrt"
	"entgo.io/ent/entrt/spike/fn"
	"example.com/uuidtest/ent"
	"example.com/uuidtest/ent/projects"
	"example.com/uuidtest/ent/sheepslice"
	"example.com/uuidtest/ent/teams"
	"example.com/uuidtest/ent/tokens"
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
	if sheep, err := fn.Create(ctx, c, sheepslice.SchemaHandle, fn.Set(sheepslice.Schema, "test")); err != nil || sheep.Schema != "test" {
		t.Fatalf("uncountable package and field naming: %v, %v", sheep, err)
	}
	project, err := fn.Create(ctx, c, projects.Schema, fn.Set(projects.Name, "default"))
	if err != nil || project.ID == uuid.Nil {
		t.Fatalf("UUID default: %v, %v", project, err)
	}
	explicit := uuid.MustParse("91b635fb-41a1-4f6a-847b-c37cf26ccff2")
	other, err := fn.Create(ctx, c, projects.Schema, fn.Set(projects.ID, explicit), fn.Set(projects.Name, "explicit"))
	if err != nil || other.ID != explicit {
		t.Fatalf("explicit UUID: %v, %v", other, err)
	}
	if _, err := fn.Create(ctx, c, tokens.Schema); !errors.As(err, new(*entrt.ValidationError)) {
		t.Fatalf("missing UUID should fail validation, got %v", err)
	}
	if token, err := fn.Create(ctx, c, tokens.Schema, fn.Set(tokens.ID, explicit)); err != nil || token.ID != explicit {
		t.Fatalf("UUID without default: %v, %v", token, err)
	}
	team, err := fn.Create(ctx, c, teams.Schema, fn.Link(teams.Project, project), fn.Link(teams.Reviews, other))
	if err != nil {
		t.Fatal(err)
	}
	got, err := fn.Only(ctx, fn.From(c, teams.Schema, fn.With(teams.Project), fn.With(teams.Reviews)))
	if err != nil || got.Edges.Project == nil || got.Edges.Project.ID != project.ID ||
		len(got.Edges.Reviews) != 1 || got.Edges.Reviews[0].ID != explicit {
		t.Fatalf("eager load UUID from int: %+v, %v", got, err)
	}
	for _, tc := range []struct {
		id   uuid.UUID
		with fn.Option[*ent.Project]
		get  func(*ent.Project) []*ent.Team
	}{
		{project.ID, fn.With(projects.Teams), func(p *ent.Project) []*ent.Team { return p.Edges.Teams }},
		{explicit, fn.With(projects.Reviewers), func(p *ent.Project) []*ent.Team { return p.Edges.Reviewers }},
	} {
		got, err := fn.Only(ctx, fn.From(c, projects.Schema, fn.Where(fn.EQ(projects.ID, tc.id)), tc.with))
		if err != nil || got.ID != tc.id || len(tc.get(got)) != 1 || tc.get(got)[0].ID != team.ID {
			t.Fatalf("eager load int from UUID %s: %+v, %v", tc.id, got, err)
		}
	}
	gotProject, err := fn.UpdateOne(ctx, c, projects.Schema, other, fn.Set(projects.Name, "updated"))
	if err != nil || gotProject.ID != explicit || gotProject.Name != "updated" {
		t.Fatalf("update by UUID: %v, %v", gotProject, err)
	}
	if _, err := fn.UpdateOne(ctx, c, projects.Schema, gotProject, fn.Set(projects.ID, project.ID)); err == nil {
		t.Fatal("expected an error when attempting to change the primary key")
	}
}
