package packpages

import (
	"context"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// Pick is a metric the explorer of a run's Metrics tab opens with: what the
// test declared and its word in the language asked.
type Pick struct {
	Key    string    `json:"key"`
	Title  string    `json:"title"`
	Source abi.PickM `json:"source"`
}

// Picks are the metrics the run's test declared for its Metrics tab, in
// order. A run that pinned no test has none.
func (s *Service) Picks(ctx context.Context, actor auth.Actor, tenantID, id uuid.UUID, locale string) ([]Pick, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()

	current, err := s.authorized(ctx, actor, tenantID, id)
	if err != nil {
		return nil, err
	}

	snap, err := decodeRun(&current)
	if errs.CodeOf(err) == errs.CodeNotFound {
		return nil, nil // no package run: nothing to pick
	}

	if err != nil {
		return nil, err
	}

	if snap.input.Test == "" {
		return nil, nil
	}

	snap, err = s.loadRow(ctx, &current)
	if err != nil {
		return nil, err
	}

	texts, err := s.texts(ctx, &snap.release, locale)
	if err != nil {
		return nil, err
	}

	words := wordsOf(texts, snap.test.Key)
	out := make([]Pick, 0, len(snap.test.Metrics))

	for _, source := range snap.test.Metrics {
		out = append(out, Pick{Key: source.Key, Title: words["metrics."+source.Key], Source: source})
	}

	return out, nil
}
