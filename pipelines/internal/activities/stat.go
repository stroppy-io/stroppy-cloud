package activities

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/graphene-ci/pipeline/pkg/machine"
)

// ErrStat is /proc/stat the activity could not read.
var ErrStat = errors.New("/proc/stat: not read")

// CPUStat is the aggregate cpu line of /proc/stat: the jiffies the host
// spent in each state.
type CPUStat struct {
	User, Nice, System, Idle, Iowait, IRQ, SoftIRQ, Steal uint64
}

// Total is every state's jiffies.
func (s CPUStat) Total() uint64 {
	return s.User + s.Nice + s.System + s.Idle + s.Iowait + s.IRQ + s.SoftIRQ + s.Steal
}

// StatRequest is HostStat's (empty) request.
type StatRequest struct{}

// HostStat reads the machine's /proc/stat: the calibration's and the noise
// poller's probe.
func HostStat(ctx context.Context, _ StatRequest) (CPUStat, error) {
	return ReadStat(ctx)
}

// ReadStat reads the aggregate cpu line of the machine's /proc/stat.
func ReadStat(_ context.Context) (CPUStat, error) {
	file, err := os.Open(machine.Path("/proc/stat"))
	if err != nil {
		return CPUStat{}, fmt.Errorf("%w: %w", ErrStat, err)
	}

	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 || fields[0] != "cpu" || len(fields) < 9 {
			continue
		}

		var stat CPUStat

		parsed := []*uint64{
			&stat.User, &stat.Nice, &stat.System, &stat.Idle, &stat.Iowait, &stat.IRQ, &stat.SoftIRQ, &stat.Steal,
		}

		for i, target := range parsed {
			value, err := strconv.ParseUint(fields[i+1], 10, 64)
			if err != nil {
				return CPUStat{}, fmt.Errorf("%w: %w", ErrStat, err)
			}

			*target = value
		}

		return stat, nil
	}

	return CPUStat{}, ErrStat
}

// StealPct is the steal between two readings of /proc/stat: the share of
// all jiffies the hypervisor took from the machine, in percent.
func StealPct(before, after CPUStat) (float64, error) {
	total := after.Total() - before.Total()
	if total == 0 {
		return 0, fmt.Errorf("%w: no time between the readings", ErrStat)
	}

	return 100 * float64(after.Steal-before.Steal) / float64(total), nil
}
