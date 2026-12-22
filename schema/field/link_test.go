// Copyright 2019-present Facebook Inc. All rights reserved.
// This source code is licensed under the Apache 2.0 license found
// in the LICENSE file in the root directory of this source tree.

package field_test

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnusedMethodPruned(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a standalone Go program")
	}
	binary := filepath.Join(t.TempDir(), "linkpruning")
	out, err := exec.Command("go", "build", "-ldflags=", "-o", binary, "./testdata/linkpruning").CombinedOutput()
	require.NoError(t, err, "%s", out)
	out, err = exec.Command("go", "tool", "nm", binary).CombinedOutput()
	require.NoError(t, err, "%s", out)
	require.Contains(t, string(out), "main.(*linkCanary).Used\n")
	require.NotContains(t, string(out), "main.(*linkCanary).UnusedLinkProbe")
}
