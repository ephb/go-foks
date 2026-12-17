// Copyright (c) 2025 ne43, Inc.
// Licensed under the MIT License. See LICENSE in the project root for details.

package libclient

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestShutdownClosesDatabases: Shutdown closes the databases, so that the home
// directory can be removed afterwards (Windows does not remove an open file),
// and a database that is asked for again is opened again.
func TestShutdownClosesDatabases(t *testing.T) {
	ctx := context.Background()
	home, err := os.MkdirTemp("", "foks_db_close_test_")
	require.NoError(t, err)
	defer os.RemoveAll(home)

	g := NewGlobalContext()
	g.Cfg().TestSetHomeCLIFlag(home)
	g.Cfg().TestSetLogTargets("stdout", "stderr")
	g.Cfg().TestSetTestingMode()
	require.NoError(t, g.Configure(ctx))

	open := func() map[DbType]*DB {
		ret := make(map[DbType]*DB)
		for _, which := range []DbType{DbTypeHard, DbTypeSoft} {
			db, err := g.Db(ctx, which)
			require.NoError(t, err)
			require.NoError(t, db.db.PingContext(ctx))
			ret[which] = db
		}
		return ret
	}

	first := open()
	g.Shutdown()
	for _, db := range first {
		require.Error(t, db.db.PingContext(ctx), "the handle is closed")
	}

	second := open()
	for which, db := range second {
		require.NotSame(t, first[which], db)
	}

	g.Shutdown()
	require.NoError(t, os.RemoveAll(home))
}
