package api

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

func TestShareCreateLifetime(t *testing.T) {
	t.Parallel()

	cases := []struct {
		ttl  string
		want time.Duration
		bad  bool
	}{
		{ttl: "7d", want: 7 * 24 * time.Hour},
		{ttl: "1d12h", want: 36 * time.Hour},
		{ttl: "1.5h", want: 90 * time.Minute},
		{ttl: "0s"},
		{ttl: ""},
		{ttl: "-1h", bad: true},
		{ttl: "tomorrow", bad: true},
		{ttl: "99999999d", bad: true},
	}
	for _, test := range cases {
		t.Run(test.ttl, func(t *testing.T) {
			t.Parallel()

			got, err := shareCreateFrom(&oas.ShareCreate{TTL: oas.NewOptString(test.ttl)})
			if test.bad {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			if test.want == 0 {
				require.Nil(t, got.TTL)
				return
			}
			require.NotNil(t, got.TTL)
			require.Equal(t, test.want, *got.TTL)
		})
	}
}
