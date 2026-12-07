package decl

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.starlark.net/starlark"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// Every word of a host setting is checked when it is declared: a value a
// program would take as code is refused here, at the stand's place.
func TestCheckHostSetting(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		setting *abi.HostSetting
		want    error
	}{
		"sysctl ok":              {&abi.HostSetting{Kind: "sysctl", Values: map[string]string{"net.ipv4.ip_forward": "1", "kernel.domainname": "x"}}, nil},
		"sysctl bad key":         {&abi.HostSetting{Kind: "sysctl", Values: map[string]string{"Net IPv4": "1"}}, errSysctlKey},
		"sysctl key with ;":      {&abi.HostSetting{Kind: "sysctl", Values: map[string]string{"a;b": "1"}}, errSysctlKey},
		"sysctl value newline":   {&abi.HostSetting{Kind: "sysctl", Values: map[string]string{"a.b": "1\n evil = 2"}}, errSysctlLine},
		"sysctl value nul":       {&abi.HostSetting{Kind: "sysctl", Values: map[string]string{"a.b": "1\x00"}}, errSysctlLine},
		"sysfs ok":               {&abi.HostSetting{Kind: "sysfs", Path: "/sys/block/sda/queue/scheduler", Value: "noop"}, nil},
		"sysfs relative":         {&abi.HostSetting{Kind: "sysfs", Path: "sys/x", Value: "1"}, errHostPath},
		"sysfs unclean":          {&abi.HostSetting{Kind: "sysfs", Path: "/sys/../etc/passwd", Value: "1"}, errHostPath},
		"sysfs value newline":    {&abi.HostSetting{Kind: "sysfs", Path: "/sys/x", Value: "a\nb"}, errSysfsValue},
		"dir ok":                 {&abi.HostSetting{Kind: "dir", Path: "/data", Mode: "0755", Owner: "root:root"}, nil},
		"dir no mode":            {&abi.HostSetting{Kind: "dir", Path: "/data"}, nil},
		"dir bad mode":           {&abi.HostSetting{Kind: "dir", Path: "/data", Mode: "755; id"}, errMode},
		"dir bad owner":          {&abi.HostSetting{Kind: "dir", Path: "/data", Owner: "root; touch /pwned"}, errOwner},
		"unit ok":                {&abi.HostSetting{Kind: "unit", Name: "stroppy-agent.service", Content: "[Unit]\n"}, nil},
		"unit timer ok":          {&abi.HostSetting{Kind: "unit", Name: "cleanup@.timer", Content: ""}, nil},
		"unit no suffix":         {&abi.HostSetting{Kind: "unit", Name: "evil", Content: ""}, errUnitName},
		"unit injection":         {&abi.HostSetting{Kind: "unit", Name: "x; touch /pwned.service", Content: ""}, errUnitName},
		"unit path":              {&abi.HostSetting{Kind: "unit", Name: "../x.service", Content: ""}, errUnitName},
		"unit content nul":       {&abi.HostSetting{Kind: "unit", Name: "x.service", Content: "a\x00"}, errUnitContent},
		"mount ok":               {&abi.HostSetting{Kind: "mount", Path: "/mnt/x", Source: "10.0.0.1:/x", FSType: "nfs", Opts: []string{"ro", "vers=3"}}, nil},
		"mount fstype injection": {&abi.HostSetting{Kind: "mount", Path: "/mnt/x", Source: "a", FSType: "nfs; id"}, errFSType},
		"mount opt comma":        {&abi.HostSetting{Kind: "mount", Path: "/mnt/x", Source: "a", FSType: "nfs", Opts: []string{"ro,tcp"}}, errMountOpt},
		"mount opt space":        {&abi.HostSetting{Kind: "mount", Path: "/mnt/x", Source: "a", FSType: "nfs", Opts: []string{"ro; touch /pwned"}}, errMountOpt},
		"mount opt empty":        {&abi.HostSetting{Kind: "mount", Path: "/mnt/x", Source: "a", FSType: "nfs", Opts: []string{""}}, errMountOpt},
		"mount relative path":    {&abi.HostSetting{Kind: "mount", Path: "mnt", Source: "a", FSType: "nfs"}, errHostPath},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := checkHostSetting(c.setting)
			if c.want == nil {
				require.NoError(t, err)

				return
			}

			require.ErrorIs(t, err, c.want)
		})
	}
}

// A refused setting is a diagnostic of the stand: the host builtin fails
// at the setting's place.
func TestHostBuiltinRefusesBadWords(t *testing.T) {
	t.Parallel()

	_, err := hostBuiltin("unit")(threadForTest(), map[string]starlark.Value{"name": starlark.String("x; id"), "content": starlark.String("")})
	require.Error(t, err)
	require.ErrorContains(t, err, "host.unit: name")
}

// threadForTest is a thread outside any file.
func threadForTest() *starlark.Thread { return &starlark.Thread{Name: "test"} }
