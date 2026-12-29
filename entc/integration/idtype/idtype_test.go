// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package idtype

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"testing"

	"entgo.io/ent/entc/integration/idtype/ent"
	"entgo.io/ent/entc/integration/idtype/ent/migrate"
	"entgo.io/ent/entc/integration/idtype/ent/user"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/mattn/go-sqlite3"
	"github.com/stretchr/testify/require"
)

func TestIDType(t *testing.T) {
	client, err := ent.Open("sqlite3", "file:ent?mode=memory&cache=shared&_fk=1")
	require.NoError(t, err)
	defer client.Close()
	ctx := context.Background()
	require.NoError(t, client.Schema.Create(ctx, migrate.WithGlobalUniqueID(true)))

	a8m := client.User.Create().SetName("a8m").SaveX(ctx)
	require.Equal(t, "a8m", a8m.Name)
	neta := client.User.Create().SetName("neta").SetSpouse(a8m).SaveX(ctx)
	require.Equal(t, "neta", neta.Name)
	require.Equal(t, []string{a8m.Name}, neta.QuerySpouse().Select(user.FieldName).StringsX(ctx))
}

// Identifiers greater than math.MaxInt64 are supported only by MySQL-based databases.
func TestMaxUint64(t *testing.T) {
	for version, port := range map[string]int{
		"MySQL/56":   3306,
		"MySQL/57":   3307,
		"MySQL/8":    3308,
		"Maria/10.5": 4306,
		"Maria/10.2": 4307,
		"Maria/10.3": 4308,
	} {
		t.Run(version, func(t *testing.T) {
			dsn := fmt.Sprintf("root:pass@tcp(localhost:%d)/", port)
			db, err := sql.Open("mysql", dsn)
			require.NoError(t, err)
			defer db.Close()
			_, err = db.Exec("CREATE DATABASE IF NOT EXISTS idtype")
			require.NoError(t, err, "creating database")
			defer db.Exec("DROP DATABASE IF EXISTS idtype")

			const (
				a8mID  uint64 = math.MaxInt64 + 1
				netaID uint64 = math.MaxUint64
			)
			// Tables are created manually, because the generated schema defines
			// the join table columns as signed integers.
			for _, stmt := range []string{
				"CREATE TABLE idtype.users (id bigint unsigned PRIMARY KEY, name varchar(255) NOT NULL, user_spouse bigint unsigned NULL)",
				"CREATE TABLE idtype.user_following (user_id bigint unsigned, follower_id bigint unsigned, PRIMARY KEY (user_id, follower_id))",
				fmt.Sprintf("INSERT INTO idtype.users VALUES (%d, 'a8m', NULL), (%d, 'neta', %d)", a8mID, netaID, a8mID),
				// The user "neta" follows "a8m".
				fmt.Sprintf("INSERT INTO idtype.user_following VALUES (%d, %d)", netaID, a8mID),
			} {
				_, err = db.Exec(stmt)
				require.NoError(t, err)
			}

			client, err := ent.Open("mysql", dsn+"idtype")
			require.NoError(t, err)
			defer client.Close()
			users, err := client.User.Query().
				Order(user.ByID()).
				WithSpouse().
				WithFollowers().
				WithFollowing().
				All(context.Background())
			require.NoError(t, err)
			require.Len(t, users, 2)
			a8m, neta := users[0], users[1]
			require.Equal(t, a8mID, a8m.ID)
			require.Equal(t, netaID, neta.ID)
			require.Nil(t, a8m.Edges.Spouse)
			require.Equal(t, a8mID, neta.Edges.Spouse.ID)
			// Both directions of the M2M edge.
			require.Len(t, a8m.Edges.Followers, 1)
			require.Equal(t, netaID, a8m.Edges.Followers[0].ID)
			require.Empty(t, a8m.Edges.Following)
			require.Len(t, neta.Edges.Following, 1)
			require.Equal(t, a8mID, neta.Edges.Following[0].ID)
			require.Empty(t, neta.Edges.Followers)
		})
	}
}
