package repositories

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func release(prerelease, yanked bool, title string) releaseFacts {
	return releaseFacts{Prerelease: prerelease, Yanked: yanked, Title: json.RawMessage(`{"en":"` + title + `"}`)}
}

func TestShownRelease(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		rows []releaseFacts
		want map[string]string
	}{
		"no releases": {nil, map[string]string{}},
		"one release": {[]releaseFacts{release(false, false, "TPC-C")}, map[string]string{"en": "TPC-C"}},
		"the latest release wins over a newer rc": {
			[]releaseFacts{release(true, false, "rc text"), release(false, false, "release text")},
			map[string]string{"en": "release text"},
		},
		"a yanked release steps aside": {
			[]releaseFacts{release(false, true, "yanked"), release(false, false, "live")}, map[string]string{"en": "live"},
		},
		"only pre-releases: the newest": {
			[]releaseFacts{release(true, false, "first"), release(true, false, "second")}, map[string]string{"en": "first"},
		},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, c.want, packageOf(packageRow{}, nil, c.rows).Title)
		})
	}
}
