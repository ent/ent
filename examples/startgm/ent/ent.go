// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

//go:build go1.27

// Package ent is everything a generator would emit for the schema of
// examples/start when the API is built on typed handles and Go 1.27 generic
// methods (see entrt/spike/gm). It is written by hand for the spike.
//
// It reuses the constants, the migration schema and the ent/schema definitions
// of examples/start.
package ent

import (
	"fmt"
	"log"
	"time"

	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqlgraph"
	"entgo.io/ent/entrt"
	"entgo.io/ent/entrt/spike/gm"
	"entgo.io/ent/examples/start/ent/car"
	"entgo.io/ent/examples/start/ent/group"
	"entgo.io/ent/examples/start/ent/migrate"
	"entgo.io/ent/examples/start/ent/schema"
	"entgo.io/ent/examples/start/ent/user"
	"entgo.io/ent/schema/field"
)

type config = entrt.Config

// User is the model entity for the User schema.
type User struct {
	config `json:"-"`
	ID     int    `json:"id,omitempty"`
	Age    int    `json:"age,omitempty"`
	Name   string `json:"name,omitempty"`
	Edges  struct {
		Cars        []*Car   `json:"cars,omitempty"`
		Groups      []*Group `json:"groups,omitempty"`
		loadedTypes [2]bool
	} `json:"edges"`
	selectValues sql.SelectValues
}

// Car is the model entity for the Car schema.
type Car struct {
	config       `json:"-"`
	ID           int       `json:"id,omitempty"`
	Model        string    `json:"model,omitempty"`
	RegisteredAt time.Time `json:"registered_at,omitempty"`
	Edges        struct {
		Owner       *User `json:"owner,omitempty"`
		loadedTypes [1]bool
	} `json:"edges"`
	user_cars    *int
	selectValues sql.SelectValues
}

// Group is the model entity for the Group schema.
type Group struct {
	config `json:"-"`
	ID     int    `json:"id,omitempty"`
	Name   string `json:"name,omitempty"`
	Edges  struct {
		Users       []*User `json:"users,omitempty"`
		loadedTypes [1]bool
	} `json:"edges"`
	selectValues sql.SelectValues
}

// The descriptors bind tables and columns to the structs.
var (
	userNode = &entrt.Node{
		Type: "User", Label: user.Label, Table: user.Table,
		ID: entrt.F(user.FieldID, field.TypeInt, func(n *User) *int { return &n.ID }),
		Fields: []*entrt.Field{
			entrt.F(user.FieldAge, field.TypeInt, func(n *User) *int { return &n.Age }, entrt.Validator(&user.AgeValidator)),
			entrt.F(user.FieldName, field.TypeString, func(n *User) *string { return &n.Name }, entrt.Default(&user.DefaultName)),
		},
		New:      func(c *config) any { return &User{config: *c} },
		Loaded:   func(n any) []bool { return n.(*User).Edges.loadedTypes[:] },
		Selected: func(n any) *sql.SelectValues { return &n.(*User).selectValues },
	}
	carNode = &entrt.Node{
		Type: "Car", Label: car.Label, Table: car.Table,
		ID: entrt.F(car.FieldID, field.TypeInt, func(n *Car) *int { return &n.ID }),
		Fields: []*entrt.Field{
			entrt.F(car.FieldModel, field.TypeString, func(n *Car) *string { return &n.Model }),
			entrt.F(car.FieldRegisteredAt, field.TypeTime, func(n *Car) *time.Time { return &n.RegisteredAt }),
		},
		FKs: []*entrt.Field{
			entrt.FN(car.ForeignKeys[0], field.TypeInt, func(n *Car) **int { return &n.user_cars }),
		},
		New:      func(c *config) any { return &Car{config: *c} },
		Loaded:   func(n any) []bool { return n.(*Car).Edges.loadedTypes[:] },
		Selected: func(n any) *sql.SelectValues { return &n.(*Car).selectValues },
	}
	groupNode = &entrt.Node{
		Type: "Group", Label: group.Label, Table: group.Table,
		ID: entrt.F(group.FieldID, field.TypeInt, func(n *Group) *int { return &n.ID }),
		Fields: []*entrt.Field{
			entrt.F(group.FieldName, field.TypeString, func(n *Group) *string { return &n.Name }, entrt.Validator(&group.NameValidator)),
		},
		New:      func(c *config) any { return &Group{config: *c} },
		Loaded:   func(n any) []bool { return n.(*Group).Edges.loadedTypes[:] },
		Selected: func(n any) *sql.SelectValues { return &n.(*Group).selectValues },
	}
)

// The handles are the typed names of fields and edges. They replace the
// predicate functions, the order functions and the per-field builder methods.
var (
	Users = struct {
		*gm.Schema[*User, int]
		ID     gm.Field[*User, int]
		Age    gm.Field[*User, int]
		Name   gm.Field[*User, string]
		Cars   gm.Edge[*User, *Car, int]
		Groups gm.Edge[*User, *Group, int]
	}{
		ID:     gm.FieldOf[*User, int](user.FieldID),
		Age:    gm.NumOf[*User, int](user.FieldAge),
		Name:   gm.FieldOf[*User, string](user.FieldName),
		Cars:   gm.EdgeOf[*User, *Car, int](user.EdgeCars, false, func() *entrt.Node { return carNode }),
		Groups: gm.EdgeOf[*User, *Group, int](user.EdgeGroups, false, func() *entrt.Node { return groupNode }),
	}
	Cars = struct {
		*gm.Schema[*Car, int]
		ID           gm.Field[*Car, int]
		Model        gm.Field[*Car, string]
		RegisteredAt gm.Field[*Car, time.Time]
		Owner        gm.Edge[*Car, *User, int]
	}{
		ID:           gm.FieldOf[*Car, int](car.FieldID),
		Model:        gm.FieldOf[*Car, string](car.FieldModel),
		RegisteredAt: gm.FieldOf[*Car, time.Time](car.FieldRegisteredAt),
		Owner:        gm.EdgeOf[*Car, *User, int](car.EdgeOwner, true, func() *entrt.Node { return userNode }),
	}
	Groups = struct {
		*gm.Schema[*Group, int]
		ID    gm.Field[*Group, int]
		Name  gm.Field[*Group, string]
		Users gm.Edge[*Group, *User, int]
	}{
		ID:    gm.FieldOf[*Group, int](group.FieldID),
		Name:  gm.FieldOf[*Group, string](group.FieldName),
		Users: gm.EdgeOf[*Group, *User, int](group.EdgeUsers, false, func() *entrt.Node { return userNode }),
	}
)

// The edges are bound in an init function, because the descriptors refer to each other.
func init() {
	userNode.Bind(
		entrt.Many(entrt.Edge{Name: user.EdgeCars, Rel: sqlgraph.O2M, Table: user.CarsTable, Columns: []string{user.CarsColumn}, Target: carNode, FK: carNode.FKs[0]}, func(n *User) *[]*Car { return &n.Edges.Cars }),
		entrt.Many(entrt.Edge{Name: user.EdgeGroups, Rel: sqlgraph.M2M, Inverse: true, Table: user.GroupsTable, Columns: user.GroupsPrimaryKey, Target: groupNode}, func(n *User) *[]*Group { return &n.Edges.Groups }),
	)
	carNode.Bind(
		entrt.One(entrt.Edge{Name: car.EdgeOwner, Rel: sqlgraph.M2O, Inverse: true, Table: car.OwnerTable, Columns: []string{car.OwnerColumn}, Target: userNode, FK: carNode.FKs[0]}, func(n *Car) **User { return &n.Edges.Owner }),
	)
	groupNode.Bind(
		entrt.Many(entrt.Edge{Name: group.EdgeUsers, Rel: sqlgraph.M2M, Table: group.UsersTable, Columns: group.UsersPrimaryKey, Target: userNode}, func(n *Group) *[]*User { return &n.Edges.Users }),
	)
	Users.Schema = gm.NewSchema[*User, int](userNode, Users.Age, Users.Name, Users.Cars, Users.Groups)
	Cars.Schema = gm.NewSchema[*Car, int](carNode, Cars.Model, Cars.RegisteredAt, Cars.Owner)
	Groups.Schema = gm.NewSchema[*Group, int](groupNode, Groups.Name, Groups.Users)

	// Validators and defaults come from the schema definition.
	groupFields, userFields := schema.Group{}.Fields(), schema.User{}.Fields()
	group.NameValidator = groupFields[0].Descriptor().Validators[0].(func(string) error)
	user.AgeValidator = userFields[0].Descriptor().Validators[0].(func(int) error)
	user.DefaultName = userFields[1].Descriptor().Default.(string)
}

// Client is the client that holds all ent builders.
type Client struct {
	config
	// Schema is the client for creating, migrating and dropping schema.
	Schema *migrate.Schema
	User   *gm.Client[*User, int]
	Car    *gm.Client[*Car, int]
	Group  *gm.Client[*Group, int]
}

// Open opens a database and returns a client for it.
func Open(driverName, dataSourceName string) (*Client, error) {
	switch driverName {
	case dialect.MySQL, dialect.Postgres, dialect.SQLite:
		drv, err := sql.Open(driverName, dataSourceName)
		if err != nil {
			return nil, err
		}
		return NewClient(drv), nil
	default:
		return nil, fmt.Errorf("unsupported driver: %q", driverName)
	}
}

// NewClient returns a client that uses the given driver.
func NewClient(drv dialect.Driver) *Client {
	c := &Client{config: entrt.NewConfig(log.Println)}
	entrt.SetDriver(&c.config, drv)
	c.Schema = migrate.NewSchema(drv)
	c.User = gm.NewClient(c.config, Users.Schema)
	c.Car = gm.NewClient(c.config, Cars.Schema)
	c.Group = gm.NewClient(c.config, Groups.Schema)
	return c
}

// Close closes the database connection.
func (c *Client) Close() error { return entrt.Driver(&c.config).Close() }

func (n *User) String() string  { return userNode.String(n) }
func (n *Car) String() string   { return carNode.String(n) }
func (n *Group) String() string { return groupNode.String(n) }
