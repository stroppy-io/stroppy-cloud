package share

import (
	"strings"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/documents"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/compare"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
)

// publicComparison retains metric results and typed spec fields, never raw
// inputs or configs. A package run's section is typed as well: its inputs are
// the ones its launch form shows, without their secrets, and the rest is what
// it pinned.
func publicComparison(cmp compare.Comparison) compare.Comparison {
	out := compare.Comparison{
		BaselineID: cmp.BaselineID,
		Columns:    make([]compare.Column, 0, len(cmp.Columns)),
		Metrics:    cmp.Metrics,
		SpecDiff:   map[string]map[uuid.UUID][]documents.Change{},
	}

	for i := range cmp.Columns {
		r := &cmp.Columns[i].Run
		out.Columns = append(out.Columns, compare.Column{
			Run: run.Run{
				ID: r.ID, Name: r.Name, Status: r.Status, StartedAt: r.StartedAt,
				DurationSeconds: r.DurationSeconds, Summary: r.Summary,
				Snapshot: run.Snapshot{Pack: r.Snapshot.Pack},
			},
			Verdict: cmp.Columns[i].Verdict,
		})
	}

	for section, byRun := range cmp.SpecDiff {
		for runID, changes := range byRun {
			kept := make([]documents.Change, 0, len(changes))

			for _, change := range changes {
				if published(section, change.Path) {
					kept = append(kept, change)
				}
			}

			if len(kept) == 0 {
				continue
			}

			if out.SpecDiff[section] == nil {
				out.SpecDiff[section] = map[uuid.UUID][]documents.Change{}
			}

			out.SpecDiff[section][runID] = kept
		}
	}

	return out
}

// published names the fields of a section a comparison may show. The old
// path's are typed: which database kind and version, which stroppy release
// and protocol, and whether a run had machines at all. A package run's are
// typed as well: the test it pinned and the inputs its launch form shows,
// which never include their secrets.
func published(section, path string) bool {
	field := section
	if path != "" {
		field += "." + path
	}

	switch field {
	case "machines", "database.kind", "database.version", "workload.stroppy_version", "workload.protocol":
		return true
	}

	return field == "inputs" || field == "package" ||
		strings.HasPrefix(field, "inputs.") || strings.HasPrefix(field, "package.")
}
