package run

import "time"

// NativeProgress is stroppy's own view of how far the workload has gone
// (stroppy 6.5.0, PR #299), read from the metric store while the run is
// live. Ratio is the run-level 0..1 estimate over the whole workload; it
// is heuristic, not a success rate or a runtime prediction. Sources are
// the per-step activities stroppy reports (a table being loaded, a query
// being run), each with its own current/total work.
type NativeProgress struct {
	Ratio   float64          `json:"ratio"`
	At      time.Time        `json:"at"`
	Sources []ProgressSource `json:"sources,omitempty"`
}

// ProgressSource is one activity stroppy is working on: a step, an optional
// named activity inside it (a table, a query), the unit of work and how much
// of it is done. Total is nil when the amount of work is unknown.
type ProgressSource struct {
	Step           string   `json:"step"`
	Activity       string   `json:"activity,omitempty"`
	Unit           string   `json:"unit"`
	Worker         int      `json:"worker"`
	Current        float64  `json:"current"`
	Total          *float64 `json:"total,omitempty"`
	Active         bool     `json:"active"`
	ElapsedSeconds float64  `json:"elapsed_seconds,omitempty"`
}

// workloadNativeShare is the workload's 0..1 completion from stroppy's own
// ratio, clamped. The second result is false when no native ratio is stored.
func (r Run) workloadNativeShare() (float64, bool) {
	np := r.Summary.NativeProgress
	if np == nil {
		return 0, false
	}
	return min(max(np.Ratio, 0), 1), true
}

// nativeFinishAt estimates the workload's end from stroppy's ratio and the
// elapsed time: start + elapsed/ratio. Unlike the planned-duration budget it
// works for every workload kind, iteration-bounded ones included, because it
// measures actual progress rather than a declared duration. It is a coarse
// estimate and needs a meaningful ratio and a known workload start.
func (r Run) nativeFinishAt(now time.Time) *time.Time {
	np := r.Summary.NativeProgress
	if np == nil || np.Ratio <= 0.01 || np.Ratio >= 1 {
		return nil
	}
	var start time.Time
	for _, p := range r.State.Phases {
		if p.ID == PhaseWorkload && p.StartedAt != nil {
			start = *p.StartedAt
		}
	}
	if start.IsZero() {
		return nil
	}
	elapsed := now.Sub(start)
	if elapsed <= 0 {
		return nil
	}
	at := start.Add(time.Duration(float64(elapsed) / np.Ratio))
	return &at
}
