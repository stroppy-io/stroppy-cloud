package api

import (
	"context"
	"encoding/json"

	"github.com/go-faster/jx"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/provider"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

// GetCatalogProviders — every cloud a profile may name: its forms and locations.
func (h *Handler) GetCatalogProviders(ctx context.Context) (*oas.GetCatalogProvidersOK, error) {
	if _, err := actor(ctx); err != nil {
		return nil, err
	}

	entries := provider.Catalog()

	out := &oas.GetCatalogProvidersOK{Data: make([]oas.CatalogProvider, 0, len(entries))}
	for _, p := range entries {
		out.Data = append(out.Data, providerOf(p))
	}
	return out, nil
}

// ListSchemas — registered schemapb schemas.
func (h *Handler) ListSchemas(ctx context.Context, params oas.ListSchemasParams) (*oas.ListSchemasOK, error) {
	if _, err := actor(ctx); err != nil {
		return nil, err
	}

	infos := h.deps.Schemas.List(params.Namespace.Or(""))
	out := &oas.ListSchemasOK{Data: make([]oas.SchemaInfo, 0, len(infos))}
	for _, s := range infos {
		item := oas.SchemaInfo{ID: s.ID, Version: s.Version, Namespace: s.Namespace, Name: s.Name}
		if s.Description != "" {
			item.Description = oas.NewOptString(s.Description)
		}
		out.Data = append(out.Data, item)
	}
	return out, nil
}

// GetSchema — the schema in protoJSON.
func (h *Handler) GetSchema(ctx context.Context, params oas.GetSchemaParams) (oas.GetSchemaOK, error) {
	if _, err := actor(ctx); err != nil {
		return nil, err
	}
	s, ok := h.deps.Schemas.Schema(params.SchemaId)
	if !ok {
		return nil, errs.Newf(errs.CodeNotFound, "schema %s not found", params.SchemaId).Because("schema_not_found", "schema", params.SchemaId)
	}
	raw, err := protojson.Marshal(s)
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	out := oas.GetSchemaOK{}
	for k, v := range m {
		out[k] = jx.Raw(v)
	}
	return out, nil
}

// ValidateSchemaValue — resolve + validate; the resolved value when it fits.
func (h *Handler) ValidateSchemaValue(ctx context.Context, req *oas.ValidateSchemaValueReq, params oas.ValidateSchemaValueParams) (*oas.ValidateSchemaValueOK, error) {
	if _, err := actor(ctx); err != nil {
		return nil, err
	}
	res, err := h.deps.Schemas.Validate(ctx, params.SchemaId, rawOf(req.Value))
	if err != nil {
		return nil, err
	}
	out := &oas.ValidateSchemaValueOK{Result: validationOf(res)}
	if !res.Blocking() {
		resolved, err := h.deps.Schemas.Bake(ctx, params.SchemaId, rawOf(req.Value))
		if err == nil {
			out.Resolved = oas.NewOptSchemaValue(schemaValueOf(resolved))
		}
	}
	return out, nil
}

func providerOf(entry provider.CatalogEntry) oas.CatalogProvider {
	out := oas.CatalogProvider{
		Kind: oas.ProviderKind(entry.Kind), Title: entry.Title,
		SettingsSchema: oas.NewOptString(entry.SettingsSchema), CredentialsSchema: oas.NewOptString(entry.CredentialsSchema),
		Locations: make([]oas.CatalogProviderLocationsItem, 0, len(entry.Locations)),
	}
	for _, l := range entry.Locations {
		out.Locations = append(out.Locations, oas.CatalogProviderLocationsItem{ID: l.ID, Title: oas.NewOptString(l.Title)})
	}
	return out
}
