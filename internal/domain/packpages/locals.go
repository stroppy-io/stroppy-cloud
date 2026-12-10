package packpages

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/version"
)

const maxLocale = 256 << 10

// maxCachedWords bounds the cache of a release's words; the cache starts
// over when it is full.
const maxCachedWords = 512

// wordCache keeps the words of a release in a language: a release and its
// closure never change, so the words never go stale.
type wordCache struct {
	mu    sync.Mutex
	words map[string]map[string]string
}

func newWordCache() *wordCache { return &wordCache{words: map[string]map[string]string{}} }

func (c *wordCache) get(key string) (map[string]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	words, ok := c.words[key]

	return words, ok
}

func (c *wordCache) put(key string, words map[string]string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.words) >= maxCachedWords {
		clear(c.words)
	}

	c.words[key] = words
}

// texts are the release's words over its dependencies': a word the package
// lacks comes from the first dependency of its closure, by address, that
// has it. An input is named by the package that declared it, whatever test
// it is part of: under "<test>/" each test carries the words of its own
// inputs as their owner writes them, beside the merged words.
func (s *Service) texts(ctx context.Context, release *packages.Release, lang string) (map[string]string, error) {
	if lang == "" {
		lang = "en"
	}

	key := release.Address() + "\x00" + lang
	if words, ok := s.words.get(key); ok {
		return maps.Clone(words), nil
	}

	texts, err := s.locale(ctx, release, lang)
	if err != nil {
		return nil, err
	}

	// places are the words of every package of the closure by its place: the
	// release's own as it wrote them, before any dependency's word joins.
	places := map[string]map[string]string{release.Address(): maps.Clone(texts)}

	for _, addr := range slices.Sorted(maps.Keys(release.Closure)) {
		mod, err := version.ParseModule(addr)
		if err != nil {
			return nil, errs.Wrap(errs.CodeInternal, "pinned module address", err)
		}

		if mod.Owner == release.Owner && mod.Name == release.Name {
			continue
		}

		dep, err := s.registry.Pinned(ctx, mod.Owner, mod.Name, release.Closure[addr].Version)
		if err != nil {
			return nil, err
		}

		theirs, err := s.locale(ctx, &dep, lang)
		if err != nil {
			return nil, err
		}

		places[dep.Address()] = theirs

		for word, text := range theirs {
			if _, own := texts[word]; !own {
				texts[word] = text
			}
		}
	}

	ownersWords(texts, release.Tests, places, release.Address())
	s.words.put(key, texts)

	return maps.Clone(texts), nil
}

// wordsOf are one test's words: the release's words with each of the test's
// inputs named by the package that declared it, and without the other
// tests' words under their prefixes.
func wordsOf(texts map[string]string, key string) map[string]string {
	out := sharedWords(texts)
	prefix := key + "/"

	for word, text := range texts {
		if own, has := strings.CutPrefix(word, prefix); has {
			out[own] = text
		}
	}

	return out
}

// sharedWords are the words every test of a release shares, without the
// tests' own words under their prefixes.
func sharedWords(texts map[string]string) map[string]string {
	out := make(map[string]string, len(texts))
	for word, text := range texts {
		if !strings.Contains(word, "/") {
			out[word] = text
		}
	}

	return out
}

// ownersWords adds, under "<test>/", the words of each test's inputs as the
// package that declared an input writes them: several tests of a package
// take an input of one key from different packages, and the merged words
// name it by the first of them only.
// ownersWords adds the tests' own words under "<test>/" to the release's
// words; place is the release's.
func ownersWords(
	texts map[string]string, tests []*abi.TestManifest, places map[string]map[string]string, place string,
) {
	// An input that has an owner is not named by the merged words: a
	// dependency's word for its path would name it in every test of the
	// package. What the package itself says of it stays.
	for field := range ownedPaths(tests, places) {
		for _, word := range wordsOfInput(field) {
			if _, said := places[place][word]; !said {
				delete(texts, word)
			}
		}
	}

	for _, test := range tests {
		for _, input := range test.Inputs {
			for _, field := range input.Paths {
				for _, word := range wordsOfInput(field) {
					if text, has := places[input.Owner][word]; has {
						texts[test.Key+"/"+word] = text
					}
				}
			}
		}
	}
}

// ownedPaths are the paths of the tests' inputs whose owner the release
// knows the words of.
func ownedPaths(tests []*abi.TestManifest, places map[string]map[string]string) map[string]bool {
	paths := map[string]bool{}

	for _, test := range tests {
		for _, input := range test.Inputs {
			if _, known := places[input.Owner]; !known {
				continue
			}

			for _, path := range input.Paths {
				paths[path] = true
			}
		}
	}

	return paths
}

// wordsOfInput are the words of an input's path: its name and its hint.
func wordsOfInput(field string) []string {
	return []string{"inputs." + field, "hints." + field}
}

// ReleaseTexts are the words of a release the tenant sees, in a language.
func (s *Service) ReleaseTexts(
	ctx context.Context, tenantID uuid.UUID, owner, name, ver, lang string,
) (map[string]string, error) {
	release, err := s.registry.ReleaseOf(ctx, &tenantID, owner, name, ver)
	if err != nil {
		return nil, err
	}

	return s.texts(ctx, &release, lang)
}

// locale is the release's own locale file of a language.
func (s *Service) locale(ctx context.Context, release *packages.Release, lang string) (map[string]string, error) {
	texts := map[string]string{}
	if release.Manifest == nil || release.Manifest.Locales == "" {
		return texts, nil
	}

	file, ok := release.Files[path.Join(release.Manifest.Locales, lang+".json")]
	if !ok {
		return texts, nil
	}

	if file.Size > maxLocale {
		return nil, limit("release locale exceeds the size budget")
	}

	raw, err := s.blobs.Open(ctx, file.SHA256)
	if err != nil {
		return nil, errs.Wrap(errs.CodeUnavailable, "read pinned locale", err)
	}

	if !verified(raw, file.SHA256, file.Size) {
		return nil, errs.New(errs.CodeInternal, "release locale does not match its manifest")
	}

	if err := json.Unmarshal(raw, &texts); err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "decode pinned locale", err)
	}

	return texts, nil
}

func verified(data []byte, digest string, size int64) bool {
	sum := sha256.Sum256(data)

	return int64(len(data)) == size && hex.EncodeToString(sum[:]) == digest
}

func (snap *snapshot) locals(inputs map[string]any, texts map[string]string) Locals {
	locals := Locals{
		Input: make(map[string]string, len(inputs)), Step: make(map[string]string, len(snap.test.Steps)),
		Label: map[string]string{
			"class": snap.output.Class, "hardware": snap.output.Hardware,
			"pack": snap.release.Address(), "test": snap.test.Key,
		},
	}
	for key, input := range inputs {
		locals.Input[key], _ = packrun.ScalarText(input)
	}

	for _, step := range snap.test.Steps {
		label := texts["steps."+step.Key]
		if label == "" {
			label = step.Key
		}

		locals.Step[step.Key] = label
	}

	for key, value := range locals.Label {
		if value == "" {
			delete(locals.Label, key)
		}
	}

	return locals
}
