package repositories

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func release(prerelease, yanked bool, description string) releaseFacts {
	return releaseFacts{Prerelease: prerelease, Yanked: yanked, Manifest: json.RawMessage(`{"description":` + quote(description) + `}`)}
}

// quote is the string as a JSON literal (plain words only in these tests).
func quote(s string) string { return strconv.Quote(s) }

func TestDescriptionOf(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		rows []releaseFacts
		want string
	}{
		"no releases": {nil, ""},
		"one release": {[]releaseFacts{release(false, false, "TPC-C")}, "TPC-C"},
		"the latest release wins over a newer rc": {
			[]releaseFacts{release(true, false, "rc text"), release(false, false, "release text")}, "release text",
		},
		"a yanked release steps aside": {
			[]releaseFacts{release(false, true, "yanked"), release(false, false, "live")}, "live",
		},
		"only pre-releases: the newest":  {[]releaseFacts{release(true, false, "first"), release(true, false, "second")}, "first"},
		"no description in the manifest": {[]releaseFacts{release(false, false, "")}, ""},
	}

	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, c.want, descriptionOf(c.rows))
		})
	}
}

func TestDescriptionOfBrokenManifest(t *testing.T) {
	t.Parallel()

	require.Empty(t, descriptionOf([]releaseFacts{{Manifest: json.RawMessage("not json")}}))
}
