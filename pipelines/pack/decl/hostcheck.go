package decl

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// Patterns a host setting's words must match (design §8): checked when the
// stand declares the setting, so a bad value is a diagnostic at its place
// and never a command on a machine. These are the only words that reach
// a program's arguments or a system file: a value outside them is refused.
var (
	unitName     = regexp.MustCompile(`^[A-Za-z0-9@._-]+\.(service|timer|mount|socket)$`)
	sysctlKey    = regexp.MustCompile(`^[a-z0-9_.-]+$`)
	symbolicName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	ownerName    = regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`)
	octalMode    = regexp.MustCompile(`^[0-7]{3,4}$`)
)

// Errors of a host setting's words, each with the rule it names.
var (
	errUnitName    = errors.New("host.unit: name: want a unit file name (*.service, *.timer, *.mount, *.socket)")
	errHostPath    = errors.New("want an absolute, clean path without NUL")
	errSysctlKey   = errors.New("host.sysctl: key: want [a-z0-9_.-]+")
	errSysctlLine  = errors.New("host.sysctl: value: want one line without NUL")
	errSysfsValue  = errors.New("host.sysfs: value: want one line without NUL")
	errFSType      = errors.New("host.mount: fstype: want [A-Za-z0-9._-]+")
	errMountOpt    = errors.New("host.mount: opts: each option without comma, space or NUL")
	errOwner       = errors.New("host.dir: owner: want user[:group]")
	errMode        = errors.New("host.dir: mode: want octal, 0755")
	errUnitContent = errors.New("host.unit: content: no NUL")
)

// forbiddenHostPath is what a path may never hold: a NUL byte.
const nul = "\x00"

// checkHostPath refuses a relative or unclean path and one with a NUL.
func checkHostPath(path string) error {
	if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path || strings.Contains(path, nul) {
		return fmt.Errorf("%w: %q", errHostPath, path)
	}

	return nil
}

// oneLine refuses a NUL or a line break in a value written to one line.
func oneLine(value string) error {
	if strings.ContainsAny(value, nul+"\n\r") {
		return errOneLine
	}

	return nil
}

// errOneLine is a value that must fit one line.
var errOneLine = errors.New("want one line without NUL")

// checkHostSetting validates a host setting's words by its kind.
func checkHostSetting(setting *abi.HostSetting) error {
	switch setting.Kind {
	case "sysctl":
		return checkSysctl(setting)
	case "sysfs":
		return checkSysfs(setting)
	case "dir":
		return checkDir(setting)
	case wordUnit:
		return checkUnit(setting)
	case "mount":
		return checkMount(setting)
	}

	return nil
}

func checkSysctl(setting *abi.HostSetting) error {
	for key, value := range setting.Values {
		if !sysctlKey.MatchString(key) {
			return fmt.Errorf("%w: %q", errSysctlKey, key)
		}

		if err := oneLine(value); err != nil {
			return fmt.Errorf("%w: %q", errSysctlLine, value)
		}
	}

	return nil
}

func checkSysfs(setting *abi.HostSetting) error {
	if err := checkHostPath(setting.Path); err != nil {
		return fmt.Errorf("host.sysfs: path: %w", err)
	}

	if err := oneLine(setting.Value); err != nil {
		return fmt.Errorf("%w: %q", errSysfsValue, setting.Value)
	}

	return nil
}

func checkDir(setting *abi.HostSetting) error {
	if err := checkHostPath(setting.Path); err != nil {
		return fmt.Errorf("host.dir: path: %w", err)
	}

	if setting.Mode != "" && !octalMode.MatchString(setting.Mode) {
		return fmt.Errorf("%w: %q", errMode, setting.Mode)
	}

	if setting.Owner != "" && !ownerName.MatchString(setting.Owner) {
		return fmt.Errorf("%w: %q", errOwner, setting.Owner)
	}

	return nil
}

func checkUnit(setting *abi.HostSetting) error {
	if !unitName.MatchString(setting.Name) {
		return fmt.Errorf("%w: %q", errUnitName, setting.Name)
	}

	if strings.Contains(setting.Content, nul) {
		return errUnitContent
	}

	return nil
}

func checkMount(setting *abi.HostSetting) error {
	if err := checkHostPath(setting.Path); err != nil {
		return fmt.Errorf("host.mount: path: %w", err)
	}

	if !symbolicName.MatchString(setting.FSType) {
		return fmt.Errorf("%w: %q", errFSType, setting.FSType)
	}

	for _, opt := range setting.Opts {
		if opt == "" || strings.ContainsAny(opt, ", "+nul) {
			return fmt.Errorf("%w: %q", errMountOpt, opt)
		}
	}

	return nil
}
