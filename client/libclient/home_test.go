// Copyright (c) 2025 ne43, Inc.
// Licensed under the MIT License. See LICENSE in the project root for details.

package libclient

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWin32HomeFinder(t *testing.T) {
	var cmdHome, cfgHome string
	env := make(map[string]string)
	ge := func(s string) string { return env[s] }
	runMode := RunModeProd
	hf := NewHomeFinder("foks", func() string { return cmdHome }, func() string { return cfgHome }, nil,
		"windows", func() RunMode { return runMode }, ge)

	localAppData := filepath.Join("users", "bob", "AppData", "Local")

	requireAllDirs := func(expected string, msg string) {
		for _, f := range []func() (string, error){
			hf.CacheDir, hf.SharedCacheDir, hf.ConfigDir, hf.DataDir, hf.SharedDataDir,
			hf.RuntimeDir, hf.InfoDir, hf.ServiceSpawnDir, hf.LogDir,
		} {
			d, err := f()
			require.NoError(t, err)
			require.Equal(t, expected, d, msg)
		}
	}

	// No home anywhere, and no %LocalAppData%
	_, err := hf.ConfigDir()
	require.Error(t, err)

	// No home, %LocalAppData% set
	env["LocalAppData"] = localAppData
	requireAllDirs(filepath.Join(localAppData, "foks"), "expect %LocalAppData% to win")

	// Home from the environment
	env["FOKS_HOME"] = "envhome"
	requireAllDirs(filepath.Join("envhome", "foks"), "expect FOKS_HOME to win")

	// Home from the config file
	cfgHome = "cfghome"
	requireAllDirs(filepath.Join("cfghome", "foks"), "expect config to win")

	// Home from the command line
	cmdHome = "cmdhome"
	requireAllDirs(filepath.Join("cmdhome", "foks"), "expect custom cmd to win")
	d, err := hf.Home(true)
	require.NoError(t, err)
	require.Equal(t, filepath.Join("cmdhome", "foks"), d)

	// Non-prod run modes get their own subdirectory, with or without a home
	runMode = RunModeDevel
	requireAllDirs(filepath.Join("cmdhome", "foks", "devel"), "expect custom cmd to win in devel")
	cmdHome, cfgHome = "", ""
	delete(env, "FOKS_HOME")
	requireAllDirs(filepath.Join(localAppData, "foks", "devel"), "expect %LocalAppData% to win in devel")
}
