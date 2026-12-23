package packlibrary

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/gopherex/schemapb/go/schemapb"

	"github.com/stroppy-io/stroppy-cloud/internal/documents"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// KindPreset is the kind of a preset's document.
const KindPreset = "Preset"

// Profiles reads the provider profiles of a tenant: a document names a
// profile, never its id. Optional: without it a document carries no profile.
type Profiles = provider.Repository

// presetSpec is a preset as a portable document carries it: the test, the
// inputs it is given and the binding, as the API does; the provider profile
// by name.
type presetSpec struct {
	Test            string         `json:"test"`
	Inputs          map[string]any `json:"inputs"`
	Bind            spec.Binding   `json:"bind,omitzero"`
	ProviderProfile string         `json:"provider_profile,omitempty"`
}

// WithProfiles lets documents name the provider profile.
func (s *Service) WithProfiles(p Profiles) *Service {
	s.profiles = p

	return s
}

// ExportPreset is a preset as a portable document. An input the test's form
// marks secret is left out: a document is carried and read, a secret is not.
func (s *Service) ExportPreset(
	ctx context.Context, actor auth.Actor, tenantID, presetID uuid.UUID,
) (documents.Document, error) {
	preset, err := s.Preset(ctx, actor, tenantID, presetID)
	if err != nil {
		return documents.Document{}, err
	}

	resolved, err := s.resolver.Resolve(ctx, tenantID, preset.Definition.Test, preset.Definition.Inputs)
	if err != nil {
		return documents.Document{}, err
	}

	secrets, err := secretInputs(resolved.Manifest)
	if err != nil {
		return documents.Document{}, err
	}

	inputs := make(map[string]any, len(preset.Definition.Inputs))
	for key, value := range preset.Definition.Inputs {
		if !secrets[key] {
			inputs[key] = value
		}
	}

	profile, err := s.profileName(ctx, tenantID, preset.Definition.ProfileID)
	if err != nil {
		return documents.Document{}, err
	}

	raw, err := json.Marshal(presetSpec{
		Test: preset.Definition.Test, Inputs: inputs, Bind: preset.Definition.Binding, ProviderProfile: profile,
	})
	if err != nil {
		return documents.Document{}, errs.Wrap(errs.CodeInternal, "encode preset document", err)
	}

	return documents.Document{
		APIVersion: documents.APIVersion, Kind: KindPreset,
		Metadata: documents.Metadata{Name: preset.Name, Description: preset.Description},
		Spec:     raw,
	}, nil
}

// ImportPreset creates a preset from a portable document. The profile is
// found in the tenant by the name the document gives; the test and the
// inputs are checked as any saved preset's are.
func (s *Service) ImportPreset(
	ctx context.Context, actor auth.Actor, tenantID uuid.UUID, doc documents.Document,
) (Preset, error) {
	if err := doc.Validate(KindPreset); err != nil {
		return Preset{}, err
	}

	var body presetSpec
	if err := json.Unmarshal(doc.Spec, &body); err != nil {
		return Preset{}, errs.Wrap(errs.CodeInvalid, "preset document", err).Because("document_invalid")
	}

	profileID, err := s.profileNamed(ctx, tenantID, body.ProviderProfile)
	if err != nil {
		return Preset{}, err
	}

	request := packrun.Request{Test: body.Test, Inputs: body.Inputs, Binding: body.Bind}
	if profileID != uuid.Nil {
		request.ProfileID = &profileID
	}

	return s.WritePreset(ctx, actor, Preset{
		TenantID: tenantID, Name: doc.Metadata.Name, Description: doc.Metadata.Description,
		Definition: request,
	})
}

// DiffPresets is what differs between two presets, field by field, as their
// documents read: a secret input differs in neither.
func (s *Service) DiffPresets(
	ctx context.Context, actor auth.Actor, tenantID, id, other uuid.UUID,
) ([]documents.Change, error) {
	left, err := s.ExportPreset(ctx, actor, tenantID, id)
	if err != nil {
		return nil, err
	}

	right, err := s.ExportPreset(ctx, actor, tenantID, other)
	if err != nil {
		return nil, err
	}

	return documents.Diff(left.Spec, right.Spec)
}

// secretInputs are the inputs the test's form marks secret, or that have a
// secret inside: a map whose values are.
func secretInputs(test *abi.TestManifest) (map[string]bool, error) {
	secrets := map[string]bool{}
	if len(test.Schema) == 0 {
		return secrets, nil
	}

	var schema schemapb.Schema
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(test.Schema, &schema); err != nil {
		return nil, errs.Wrap(errs.CodeInternal, "decode pinned input schema", err)
	}

	for _, field := range schema.GetFields() {
		if (&abi.Input{Field: field}).HoldsSecret() {
			secrets[field.GetName()] = true
		}
	}

	return secrets, nil
}

// profileName is the name of a profile of the tenant; none for no profile.
func (s *Service) profileName(
	ctx context.Context, tenantID uuid.UUID, profileID *uuid.UUID,
) (string, error) {
	if profileID == nil {
		return "", nil
	}

	if s.profiles == nil {
		return "", errs.Invalid("the provider profiles are not readable").Because("provider_profile_unavailable")
	}

	profile, err := s.profiles.ByID(ctx, *profileID)
	if err != nil {
		return "", err
	}

	if profile.TenantID != tenantID {
		return "", errs.NotFound("provider profile").Because("provider_profile_not_found")
	}

	return profile.Name, nil
}

// profileNamed finds a profile of the tenant by the name a document gives;
// no id for no name.
func (s *Service) profileNamed(ctx context.Context, tenantID uuid.UUID, name string) (uuid.UUID, error) {
	if name == "" {
		return uuid.Nil, nil
	}

	if s.profiles == nil {
		return uuid.Nil, errs.Invalid("the provider profiles are not readable").Because(
			"provider_profile_unavailable")
	}

	profiles, err := s.profiles.OfTenant(ctx, tenantID)
	if err != nil {
		return uuid.Nil, err
	}

	for i := range profiles {
		if profiles[i].Name == name {
			return profiles[i].ID, nil
		}
	}

	return uuid.Nil, errs.Invalid("no provider profile named " + name).Because("provider_profile_not_found")
}
