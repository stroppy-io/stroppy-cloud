//go:build integration

package compile_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/decl"
)

func TestLocalPicodataStockPackageConfig(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	topo := catalog.Topology{ID: "single", Params: map[string]any{
		"version": "26.1", "tuning": "stock", "memtx_memory_mb": 128,
	}}
	pack := newPackStandWith(t, ctx, catalog.Picodata, topo, "local-picodata", map[string]any{
		"data_gb": 20, "vus": 1,
	})
	svc := pack.bound.Stand.Service("picodata")
	require.NotNil(t, svc)
	if err := exec.CommandContext(ctx, "docker", "image", "inspect", svc.Image).Run(); err != nil {
		t.Skipf("requires the cached image %s: %v", svc.Image, err)
	}

	machine := pack.bound.Roles["db"][0]
	machine.Value.IP = "127.0.0.1"
	const target = "/etc/stroppy/picodata.yaml"
	files := fileContents(pack.thread, svc.Files, decl.MachineValue(machine.Value, machine.Role, machine.Role.Disks))
	require.NotEmpty(t, files[target])
	require.Contains(t, files[target], `"name":"db-1"`)
	config := filepath.Join(t.TempDir(), "picodata.yaml")
	require.NoError(t, os.WriteFile(config, []byte(files[target]), 0o644))

	ready := mppStrings(t, svc.Ready)
	command := `picodata run --config ` + target + ` & pid=$!; trap 'kill "$pid" 2>/dev/null || true' EXIT
for i in $(seq 1 30); do
  if ` + ready[1] + `; then exit 0; fi
  kill -0 "$pid" || exit 1
  sleep 1
done
exit 1`
	output, err := exec.CommandContext(ctx, "docker", "run", "--rm", "--pull=never", "--network=none",
		"--tmpfs=/var/lib/picodata:uid=1000,gid=1000,mode=0750", "--volume="+config+":"+target+":ro",
		"--entrypoint=/bin/sh", svc.Image, "-ec", command).CombinedOutput()
	require.NoError(t, err, "%s", output)
}
