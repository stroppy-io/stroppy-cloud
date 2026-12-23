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
	own := localeRelease("acme", "x", "0.2.0", `{"title":"X","inputs.vus":"Users"}`, blobs)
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
		"title": "X", "inputs.vus": "Users", "inputs.runs": "Runs", "hints.runs": "Each run", "groups.driver": "Driver",
	}
	for range 2 { // the second read comes from the cache
		texts, err := s.texts(t.Context(), &own, "en")
		require.NoError(t, err)
		require.Equal(t, want, texts)
	}
}

// An input's words are its owner's: the package that declares it says what
// it is, unless the test has a word of its own.
func TestTextsOfAnInputsOwner(t *testing.T) {
	t.Parallel()

	blobs := mapBlobs{}
	own := localeRelease("acme", "x", "0.2.0", `{"title":"Bench","inputs.runs":"My runs"}`, blobs)
	lib := localeRelease("acme", "lib", "0.1.0", `{"inputs.vus":"Lib users","hints.vus":"Lib hint","inputs.runs":"Lib runs"}`, blobs)
	std := localeRelease("stroppy", "std", "0.3.0", `{"inputs.vus":"Std users","inputs.runs":"Runs"}`, blobs)
	own.Closure = map[string]packages.PinnedModule{
		"acme/x@v0": {Version: "0.2.0"}, "acme/lib@v0": {Version: "0.1.0"}, "stroppy/std@v0": {Version: "0.3.0"},
	}
	registry := fixtureRegistry{Release: own, pinned: map[string]packages.Release{
		"acme/lib@0.1.0": lib, "stroppy/std@0.3.0": std,
	}}
	input := func(key, owner string) abi.InputM {
		return abi.InputM{Key: key, Kind: "int", Owner: owner, Paths: []string{key}}
	}

	for owner, want := range map[string]map[string]string{
		"acme/lib@0.1.0": {
			"title": "Bench", "inputs.runs": "My runs", "inputs.vus": "Lib users", "hints.vus": "Lib hint",
		},
		// The owner says nothing under the input, so nothing is said of it:
		// another package's hint would be about another input.
		"stroppy/std@0.3.0": {"title": "Bench", "inputs.runs": "My runs", "inputs.vus": "Std users"},
	} {
		t.Run(owner, func(t *testing.T) {
			t.Parallel()

			release := own
			release.Test = &abi.TestManifest{Inputs: []abi.InputM{input("vus", owner), input("runs", owner)}}

			s, err := New(fixtureRuns{}, registry, blobs, NoSources{}, NoHistory{}, nil)
			require.NoError(t, err)

			texts, err := s.texts(t.Context(), &release, "en")
			require.NoError(t, err)
			require.Equal(t, want, texts)
		})
	}
}
