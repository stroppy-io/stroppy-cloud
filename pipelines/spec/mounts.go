package spec

import (
	"errors"
	"path"
	"regexp"
	"strings"
)

// ErrMountPoint is a data directory the platform refuses: not a clean
// absolute path of its own, or inside the machine's system directories.
var ErrMountPoint = errors.New("a data directory is a clean absolute path of its own, outside the system directories")

// systemDirs are the directories the platform never keeps data at or under:
// a disk mounted there would hide the machine's own system, and a data
// directory there would let a package write into it.
const systemDirs = "/bin /boot /dev /etc /home /lib /lib32 /lib64 /proc /root /run /sbin /sys /tmp /usr /var"

// mountPointRe is the shape of a data directory: letters, digits and a few
// separators, nothing a shell or docker's bind string would read.
var mountPointRe = regexp.MustCompile(`^/[A-Za-z0-9._/-]+$`)

// ValidMountPoint is where the platform may keep data on a machine: the
// mount point of a role's disk, or the directory an owner gives the
// platform on a brought machine.
func ValidMountPoint(dir string) error {
	if !mountPointRe.MatchString(dir) || dir == "/" || path.Clean(dir) != dir {
		return ErrMountPoint
	}

	for _, sys := range strings.Fields(systemDirs) {
		if dir == sys || strings.HasPrefix(dir, sys+"/") {
			return ErrMountPoint
		}
	}

	return nil
}
