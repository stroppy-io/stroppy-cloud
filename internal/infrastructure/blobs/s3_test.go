package blobs

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestKey(t *testing.T) {
	t.Parallel()
	sha := strings.Repeat("ab", 32)
	key, err := Key("pk/", sha)
	require.NoError(t, err)
	require.Equal(t, "pk/ab/"+sha, key)
	key, err = Key("", sha)
	require.NoError(t, err)
	require.Equal(t, "ab/"+sha, key)
	for _, bad := range []string{"", "abc", strings.Repeat("AB", 32), strings.Repeat("g", 64), "../x", sha + "0"} {
		_, err := Key("", bad)
		require.Error(t, err, bad)
	}
}

func TestNewS3RequiresSettings(t *testing.T) {
	t.Parallel()
	_, err := NewS3(Config{})
	require.ErrorContains(t, err, "infra.packs.s3")
	_, err = NewS3(Config{Bucket: "b", Region: "r"})
	require.ErrorContains(t, err, "credentials")
	store, err := NewS3(Config{Bucket: "b", Region: "r", AccessKey: "a", SecretKey: "s", Endpoint: "http://minio:9000", PathStyle: true})
	require.NoError(t, err)
	require.Equal(t, "b", store.bucket)
}
