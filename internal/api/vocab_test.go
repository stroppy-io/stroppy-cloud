package api

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/archive"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/audit"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/examples"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/leaks"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/settings"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/share"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/stands"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/check"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// Every value set the server sends is an enum of the contract, equal to the
// domain's list: a new value is a code change in both, and the SPA (which
// owns every text) translates each enum value (web/src/lib/vocab.test.ts).
func TestVocabulariesMatchTheContract(t *testing.T) {
	var quotaNames, quotaUnits []string
	for _, q := range spec.QuotaKinds {
		quotaNames = append(quotaNames, q.Name)
		quotaUnits = append(quotaUnits, q.Unit)
	}
	var ids []string
	for _, e := range examples.Gallery {
		ids = append(ids, e.ID)
	}

	var waits []string
	for _, w := range run.WaitReasons() {
		waits = append(waits, string(w))
	}
	for _, tc := range []struct {
		name     string
		domain   []string
		contract []string
	}{
		{"ShareTargetKind", strs(share.Kinds()), values(oas.ShareTargetKind("").AllValues())},
		{"ArchiveSignal", strs(archive.Signals()), values(oas.ArchiveSignal("").AllValues())},
		{"ArchiveLevel", strs(archive.Levels()), values(oas.ArchiveLevel("").AllValues())},
		{"LeakReason", strs(leaks.Reasons()), values(oas.LeakReason("").AllValues())},
		{"RunEventKind", run.EventKinds, values(oas.RunEventKind("").AllValues())},
		{"RunWaitReason", waits, values(oas.RunWaitReason("").AllValues())},
		{"QueuePauseReason", strs(settings.PauseReasons()), values(oas.QueuePauseReason("").AllValues())},
		{"Trigger", strs([]run.Trigger{run.TriggerManual, run.TriggerMatrix, run.TriggerAPI, run.TriggerSchedule}), values(oas.Trigger("").AllValues())},
		{"ConnectivityOutcome", run.ConnectivityOutcomes, values(oas.ConnectivityOutcome("").AllValues())},
		{"AuditAction", audit.Actions, values(oas.AuditAction("").AllValues())},
		{"AuditTargetKind", audit.TargetKinds, values(oas.AuditTargetKind("").AllValues())},
		{"QuotaName", quotaNames, values(oas.QuotaName("").AllValues())},
		{"QuotaUnit", quotaUnits, values(oas.QuotaUnit("").AllValues())},
		{"LogLevel", observe.LogLevels, values(oas.LogLevel("").AllValues())},
		{"MetricOrigin", strs(observe.MetricOrigins), values(oas.MetricOrigin("").AllValues())},
		{"MetricKind", strs(observe.MetricKinds()), values(oas.MetricKind("").AllValues())},
		{"ErrorReason", errorReasons(t), values(oas.ErrorReason("").AllValues())},
		{"PackCheckCode", check.Codes(), values(oas.PackCheckCode("").AllValues())},
		{"PackPlatformFailure", spec.PlatformFailures(), values(oas.PackPlatformFailure("").AllValues())},
		{"PackPlatformRefusal", spec.PlatformRefusals(), values(oas.PackPlatformRefusal("").AllValues())},
		{"StandOrigin", strs(stands.Origins()), values(oas.StandOrigin("").AllValues())},
		{"StandOpKind", strs(run.StandOpKinds()), values(oas.StandOpKind("").AllValues())},
		{"StandState", strs(stands.States()), values(oas.StandState("").AllValues())},
		{"ExampleId", ids, values(oas.ExampleId("").AllValues())},
		{"ExampleUse", examples.Uses(), values(oas.ExampleUse("").AllValues())},
	} {
		t.Run(tc.name, func(t *testing.T) {
			domain, contract := set(tc.domain), set(tc.contract)
			for v := range domain {
				if !contract[v] {
					t.Errorf("the server sends %q, which the contract's %s does not list", v, tc.name)
				}
			}
			for v := range contract {
				if !domain[v] {
					t.Errorf("the contract's %s lists %q, which the server never sends", tc.name, v)
				}
			}
		})
	}

	// A stand the worker cannot bind comes with a reason of its own: the
	// server names each, so that the contract lists it and the SPA words it.
	t.Run("PackBindingRefusal", func(t *testing.T) {
		t.Parallel()

		named := set(errorReasons(t))

		for _, reason := range spec.BindingRefusalReasons() {
			if !named[reason] {
				t.Errorf("the worker can refuse a binding with %q, which the server never names", reason)
			}
		}
	})
}

func values[T ~string](in []T) []string {
	out := make([]string, len(in))
	for i, v := range in {
		out[i] = string(v)
	}
	return out
}

func set(in []string) map[string]bool {
	out := make(map[string]bool, len(in))
	for _, v := range in {
		out[v] = true
	}
	return out
}

// errorReasons scans the server for the reasons it can send: every
// `.Because("<reason>"` and every `errs.NotFound("<what>")` (as
// `<what>_not_found`), plus the kinds library.owned names with a variable.
func errorReasons(t *testing.T) []string {
	t.Helper()
	// A reason may be named on the next line of a chained call.
	because := regexp.MustCompile(`Because\(\s*"([a-z0-9_]+)"`)
	notFound := regexp.MustCompile(`errs\.NotFound\("([^"]+)"\)`)
	word := regexp.MustCompile(`[^a-z0-9]+`)
	reasons := []string{"database_not_found", "workload_not_found", "test_not_found"}
	err := filepath.WalkDir(filepath.Join(".."), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "oas" {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, m := range because.FindAllSubmatch(src, -1) {
			reasons = append(reasons, string(m[1]))
		}
		for _, m := range notFound.FindAllSubmatch(src, -1) {
			reasons = append(reasons, strings.Trim(word.ReplaceAllString(strings.ToLower(string(m[1])), "_"), "_")+"_not_found")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(reasons) < 50 {
		t.Fatalf("found only %d reasons; the scan is broken", len(reasons))
	}
	slices.Sort(reasons)
	return slices.Compact(reasons)
}

func strs[T ~string](list []T) []string {
	out := make([]string, len(list))
	for i, v := range list {
		out[i] = string(v)
	}
	return out
}
