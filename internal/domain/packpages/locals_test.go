package packpages

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
)

// localeRelease is a release whose locale directory holds en.json.
func localeRelease(owner, name, ver, en string, blobs mapBlobs) packages.Release {
	sum := sha256.Sum256([]byte(en))
	digest := hex.EncodeToString(sum[:])
	blobs[digest] = []byte(en)

	return packages.Release{
		Owner: owner, Name: name, Version: ver, Manifest: &packages.Manifest{Locales: "locales"},
		Files: map[string]packages.FileInfo{"locales/en.json": {SHA256: digest, Size: int64(len(en))}},
	}
}

// A word the package lacks comes from its closure: the package's own word
// wins, then the first dependency by address.
func TestTextsOverTheClosure(t *testing.T) {
	t.Parallel()

	blobs := mapBlobs{}
	own := localeRelease("acme", "x", "0.2.0", `{"tests.x":"X","inputs.vus":"Users"}`, blobs)
	lib := localeRelease("acme", "lib", "0.1.0", `{"inputs.vus":"VUs","inputs.runs":"Runs","hints.runs":"Each run"}`, blobs)
	std := localeRelease("stroppy", "std", "0.3.0", `{"inputs.runs":"Std runs","groups.driver":"Driver"}`, blobs)
	own.Closure = map[string]packages.PinnedModule{
		"acme/x@v0": {Version: "0.2.0"}, "acme/lib@v0": {Version: "0.1.0"}, "stroppy/std@v0": {Version: "0.3.0"},
	}
	registry := fixtureRegistry{Release: own, pinned: map[string]packages.Release{
		"acme/lib@0.1.0": lib, "stroppy/std@0.3.0": std,
	}}
	s, err := New(fixtureRuns{}, registry, blobs, NoSources{}, NoHistory{}, nil)
	require.NoError(t, err)

	want := map[string]string{
		"tests.x": "X", "inputs.vus": "Users", "inputs.runs": "Runs", "hints.runs": "Each run", "groups.driver": "Driver",
	}
	for range 2 { // the second read comes from the cache
		texts, err := s.texts(t.Context(), &own, "en")
		require.NoError(t, err)
		require.Equal(t, want, texts)
	}
}

// An input's words are its owner's, for each test it is part of: two tests
// of one package may take an input of the same key from two packages, and
// each reads that package's words under its own key prefix.
func TestTextsOfAnInputsOwner(t *testing.T) {
	t.Parallel()

	blobs := mapBlobs{}
	own := localeRelease("acme", "x", "0.2.0", `{"tests.bench":"Bench","tests.other":"Other","inputs.vus":"Wrong"}`, blobs)
	lib := localeRelease("acme", "lib", "0.1.0", `{"inputs.vus":"Lib users","hints.vus":"Lib hint"}`, blobs)
	std := localeRelease("stroppy", "std", "0.3.0", `{"inputs.vus":"Std users","inputs.runs":"Runs"}`, blobs)
	own.Closure = map[string]packages.PinnedModule{
		"acme/x@v0": {Version: "0.2.0"}, "acme/lib@v0": {Version: "0.1.0"}, "stroppy/std@v0": {Version: "0.3.0"},
	}
	libInput := func(owner string) abi.InputM {
		return abi.InputM{Key: "vus", Kind: "int", Owner: owner, Paths: []string{"vus"}}
	}
	own.Tests = []*abi.TestManifest{
		{Key: "bench", Inputs: []abi.InputM{libInput("acme/lib@0.1.0")}},
		{Key: "other", Inputs: []abi.InputM{libInput("stroppy/std@0.3.0")}},
		// A release stored before inputs named their owner: the merged words.
		{Key: "old", Inputs: []abi.InputM{{Key: "vus", Kind: "int"}}},
	}
	registry := fixtureRegistry{Release: own, pinned: map[string]packages.Release{
		"acme/lib@0.1.0": lib, "stroppy/std@0.3.0": std,
	}}
	s, err := New(fixtureRuns{}, registry, blobs, NoSources{}, NoHistory{}, nil)
	require.NoError(t, err)

	texts, err := s.texts(t.Context(), &own, "en")
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		// The words of the release and of its closure, as before — but not a
		// dependency's word for an input that has an owner: only what the
		// package itself says of it stays ("Wrong").
		"tests.bench": "Bench", "tests.other": "Other", "inputs.vus": "Wrong", "inputs.runs": "Runs",
		// The owners' words, under each test's prefix: a hint is the owner's too.
		"bench/inputs.vus": "Lib users", "bench/hints.vus": "Lib hint", "other/inputs.vus": "Std users",
	}, texts)

	// A test's words: its inputs by their owners, with their hints or
	// without, and no other test's words under a prefix.
	require.Equal(t, map[string]string{
		"tests.bench": "Bench", "tests.other": "Other", "inputs.runs": "Runs",
		"inputs.vus": "Lib users", "hints.vus": "Lib hint",
	}, wordsOf(texts, "bench"))
	require.Equal(t, map[string]string{
		"tests.bench": "Bench", "tests.other": "Other", "inputs.runs": "Runs", "inputs.vus": "Std users",
	}, wordsOf(texts, "other"))
	// A test stored before its inputs named their owner keeps the package's
	// own words.
	require.Equal(t, map[string]string{
		"tests.bench": "Bench", "tests.other": "Other", "inputs.runs": "Runs", "inputs.vus": "Wrong",
	}, wordsOf(texts, "old"))

	// The words every test shares carry no test's prefix.
	require.Equal(t, map[string]string{
		"tests.bench": "Bench", "tests.other": "Other", "inputs.runs": "Runs", "inputs.vus": "Wrong",
	}, sharedWords(texts))
}
