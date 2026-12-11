package api

import (
	"time"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

func keepFrom(s oas.OptString) (*time.Duration, error) {
	text, ok := s.Get()
	if !ok {
		return nil, nil //nolint:nilnil // absent = keep
	}

	if text == "" {
		d := time.Duration(0)

		return &d, nil
	}

	d, err := time.ParseDuration(text)
	if err != nil {
		return nil, errs.Invalid("keep is not a duration").Because("keep_is_not_a_duration")
	}

	return &d, nil
}
