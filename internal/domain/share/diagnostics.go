package share

import (
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
)

// Declaring a failure parameter names it but does not make its value public-safe.
func withoutPrivateDiagnostics(source *SharedRun) SharedRun {
	if source.Pack == nil {
		return *source
	}

	report := *source.Pack
	if report.Timeline.Failure != nil {
		failure := *report.Timeline.Failure
		failure.Params = nil
		report.Timeline.Failure = &failure
	}

	if report.Timeline.Refusal != nil {
		refusal := *report.Timeline.Refusal
		refusal.Params = nil
		report.Timeline.Refusal = &refusal
	}

	clean := *source
	clean.Pack = &report
	clean.Timeline = []run.Event{}
	clean.Result = nil

	return clean
}

// Apply the same rule to snapshots persisted before the publication restriction.
func publicDiagnostics(snapshot Snapshot) Snapshot {
	if snapshot.Run != nil {
		clean := withoutPrivateDiagnostics(snapshot.Run)
		snapshot.Run = &clean
	}

	return snapshot
}
