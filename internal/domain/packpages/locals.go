package packpages

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packages"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
)

const maxLocale = 256 << 10

func (s *Service) texts(ctx context.Context, release *packages.Release, lang string) (map[string]string, error) {
	texts := map[string]string{}
	if release.Manifest == nil || release.Manifest.Locales == "" {
		return texts, nil
	}

	if lang == "" {
		lang = "en"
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
