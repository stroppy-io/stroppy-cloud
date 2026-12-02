package blobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func digest(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func TestDir(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "blobs")
	d := NewDir(root, nil)
	content := []byte("x = 1\n")
	sha := digest(content)
	has, err := d.Has(ctx, sha)
	require.NoError(t, err)
	require.False(t, has)
	_, err = d.Open(ctx, sha)
	require.ErrorIs(t, err, ErrNotFound)
	require.NoError(t, d.Put(ctx, sha, content))
	require.NoError(t, d.Put(ctx, sha, content)) // idempotent
	has, err = d.Has(ctx, sha)
	require.NoError(t, err)
	require.True(t, has)
	got, err := d.Open(ctx, sha)
	require.NoError(t, err)
	require.Equal(t, content, got)
	// Sharded two levels deep, no temp files left.
	entries, err := os.ReadDir(filepath.Dir(filepath.Join(root, sha[:2], sha)))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "dir:"+root, d.String())
}

func TestDirRejectsBadHashes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	d := NewDir(t.TempDir(), nil)
	for _, bad := range []string{"", "abc", "ZZZZ", "../x", digest([]byte("a")) + "0"} {
		require.Error(t, d.Put(ctx, bad, nil), bad)
		_, err := d.Has(ctx, bad)
		require.Error(t, err, bad)
		_, err = d.Open(ctx, bad)
		require.Error(t, err, bad)
	}
}

func BenchmarkDirOpen(b *testing.B) {
	d := NewDir(b.TempDir(), nil)
	content := []byte("x = 1\n")
	sha := digest(content)
	if err := d.Put(context.Background(), sha, content); err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := d.Open(context.Background(), sha); err != nil {
			b.Fatal(err)
		}
	}
}
