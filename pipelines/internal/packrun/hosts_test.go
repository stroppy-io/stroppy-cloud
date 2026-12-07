package packrun

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/pipelines/internal/activities"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// A setting is a plan of steps — a file to write or a program with its
// arguments — never a script; a value that would be code to a shell is
// content or an argument.
func TestPlanHostSetting(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		setting *abi.HostSetting
		apply   []hostStep
		undo    []hostStep
	}{
		"sysctl": {
			&abi.HostSetting{
				Kind:   "sysctl",
				Values: map[string]string{"net.ipv4.ip_forward": "1", "vm.swappiness": "$(id)"},
			},
			[]hostStep{
				{
					file: &activities.HostWriteRequest{
						Files: map[string]string{
							"/etc/sysctl.d/90-stroppy-7.conf": "net.ipv4.ip_forward = 1\nvm.swappiness = $(id)\n",
						},
					},
				},
				{argv: []string{"sysctl", "--system"}},
			},
			[]hostStep{
				{argv: []string{"rm", "-f", "/etc/sysctl.d/90-stroppy-7.conf"}},
				{argv: []string{"sysctl", "--system"}},
			},
		},
		"sysfs": {
			&abi.HostSetting{Kind: "sysfs", Path: "/sys/x", Value: "x; touch /pwned"},
			[]hostStep{
				{save: "/sys/x"},
				{file: &activities.HostWriteRequest{Files: map[string]string{"/sys/x": "x; touch /pwned"}}},
			},
			[]hostStep{{restore: "/sys/x"}},
		},
		"dir with owner": {
			&abi.HostSetting{Kind: "dir", Path: "/data", Mode: "0750", Owner: "stroppy:stroppy"},
			[]hostStep{
				{argv: []string{"mkdir", "-p", "-m", "0750", "/data"}},
				{argv: []string{"chown", "stroppy:stroppy", "/data"}},
			},
			nil,
		},
		"dir default mode": {
			&abi.HostSetting{Kind: "dir", Path: "/data"},
			[]hostStep{{argv: []string{"mkdir", "-p", "-m", "0755", "/data"}}},
			nil,
		},
		"unit enabled": {
			&abi.HostSetting{Kind: "unit", Name: "agent.service", Content: "[Unit]\nExecStart=$(id)\n", Enable: true},
			[]hostStep{
				{
					file: &activities.HostWriteRequest{
						Files: map[string]string{"/etc/systemd/system/agent.service": "[Unit]\nExecStart=$(id)\n"},
					},
				},
				{argv: []string{"systemctl", "daemon-reload"}},
				{argv: []string{"systemctl", "enable", "--now", "agent.service"}},
			},
			[]hostStep{
				{argv: []string{"systemctl", "disable", "--now", "agent.service"}},
				{argv: []string{"rm", "-f", "/etc/systemd/system/agent.service"}},
				{argv: []string{"systemctl", "daemon-reload"}},
			},
		},
		"unit not enabled": {
			&abi.HostSetting{Kind: "unit", Name: "agent.service", Content: ""},
			[]hostStep{
				{file: &activities.HostWriteRequest{Files: map[string]string{"/etc/systemd/system/agent.service": ""}}},
				{argv: []string{"systemctl", "daemon-reload"}},
			},
			[]hostStep{
				{argv: []string{"rm", "-f", "/etc/systemd/system/agent.service"}},
				{argv: []string{"systemctl", "daemon-reload"}},
			},
		},
		"mount": {
			&abi.HostSetting{
				Kind:   "mount",
				Path:   "/mnt/x",
				Source: "10.0.0.1:/x",
				FSType: "nfs",
				Opts:   []string{"ro", "vers=3"},
			},
			[]hostStep{
				{argv: []string{"mkdir", "-p", "/mnt/x"}},
				{argv: []string{"mount", "-t", "nfs", "-o", "ro,vers=3", "10.0.0.1:/x", "/mnt/x"}},
			},
			[]hostStep{{argv: []string{"umount", "/mnt/x"}}},
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			apply, undo, err := planHostSetting(c.setting, 7)
			require.NoError(t, err)
			require.Equal(t, c.apply, apply)
			require.Equal(t, c.undo, undo)

			// Nothing in a plan is a shell.
			for _, step := range append(apply, undo...) {
				require.NotContains(t, step.argv, "sh", "a plan runs programs, not a shell")
				require.NotContains(t, step.argv, "-c")
			}
		})
	}

	_, _, err := planHostSetting(&abi.HostSetting{Kind: "cron"}, 0)
	require.ErrorIs(t, err, errUnknownHostSetting)
}
