package api

import (
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/go-faster/jx"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/catalog"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
)

// GetPublicCatalog exposes the same catalog identities as the authenticated API.
func (h *Handler) GetPublicCatalog(_ context.Context) (*oas.PublicCatalog, error) {
	out := &oas.PublicCatalog{Databases: []oas.PublicCatalogDatabasesItem{}, Providers: []oas.ProviderKind{}}
	for _, d := range h.deps.Catalog.Databases {
		item := oas.PublicCatalogDatabasesItem{Kind: oas.DatabaseKind(d.Kind), Title: oas.NewOptString(d.Title), Versions: []string{}, Topologies: []string{}}
		for _, v := range d.Versions {
			item.Versions = append(item.Versions, v.Version)
		}
		for _, topology := range d.Topologies {
			item.Topologies = append(item.Topologies, topology.ID)
		}
		out.Databases = append(out.Databases, item)
	}
	for _, p := range h.deps.Catalog.Providers {
		out.Providers = append(out.Providers, oas.ProviderKind(p.Kind))
	}
	return out, nil
}

// GetCatalogProviders — locations, platforms, disks, sizes.
func (h *Handler) GetCatalogProviders(ctx context.Context) (*oas.GetCatalogProvidersOK, error) {
	if _, err := actor(ctx); err != nil {
		return nil, err
	}
	out := &oas.GetCatalogProvidersOK{Data: make([]oas.CatalogProvider, 0, len(h.deps.Catalog.Providers))}
	for _, p := range h.deps.Catalog.Providers {
		out.Data = append(out.Data, providerOf(p))
	}
	return out, nil
}

// ListSchemas — registered schemapb schemas.
func (h *Handler) ListSchemas(ctx context.Context, params oas.ListSchemasParams) (*oas.ListSchemasOK, error) {
	if _, err := actor(ctx); err != nil {
		return nil, err
	}
	infos := h.deps.Catalog.SchemaList(params.Namespace.Or(""))
	out := &oas.ListSchemasOK{Data: make([]oas.SchemaInfo, 0, len(infos))}
	for _, s := range infos {
		item := oas.SchemaInfo{ID: s.ID, Version: s.Version, Namespace: s.Namespace, Name: s.Name, Templates: s.Templates}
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

// RenderSchemaValue — the file a config value renders to.
func (h *Handler) RenderSchemaValue(ctx context.Context, req *oas.RenderSchemaValueReq, params oas.RenderSchemaValueParams) (oas.RenderSchemaValueOK, error) {
	if _, err := actor(ctx); err != nil {
		return oas.RenderSchemaValueOK{}, err
	}
	text, err := h.deps.Schemas.Render(ctx, params.SchemaId, req.Template.Or(""), rawOf(req.Value))
	if err != nil {
		return oas.RenderSchemaValueOK{}, err
	}
	return oas.RenderSchemaValueOK{Data: strings.NewReader(text)}, nil
}

var _ io.Reader = (*strings.Reader)(nil)

func providerOf(p catalog.Provider) oas.CatalogProvider {
	out := oas.CatalogProvider{
		Kind: oas.ProviderKind(p.Kind), Title: p.Title,
		SettingsSchema: oas.NewOptString(p.SettingsSchema), CredentialsSchema: oas.NewOptString(p.CredentialsSchema),
		Locations: make([]oas.CatalogProviderLocationsItem, 0, len(p.Locations)), Platforms: make([]oas.CatalogProviderPlatformsItem, 0, len(p.Platforms)),
		DiskTypes: make([]oas.CatalogProviderDiskTypesItem, 0, len(p.DiskTypes)), Sizes: oas.CatalogProviderSizes{}, Images: make([]oas.CatalogProviderImagesItem, 0, len(p.Images)),
	}
	for _, l := range p.Locations {
		out.Locations = append(out.Locations, oas.CatalogProviderLocationsItem{ID: l.ID, Title: oas.NewOptString(l.Title)})
	}
	for _, l := range p.Platforms {
		out.Platforms = append(out.Platforms, oas.CatalogProviderPlatformsItem{ID: l.ID, Title: oas.NewOptString(l.Title)})
	}
	for _, d := range p.DiskTypes {
		out.DiskTypes = append(out.DiskTypes, oas.CatalogProviderDiskTypesItem{ID: d.ID, Title: oas.NewOptString(d.Title), MinGB: oas.NewOptInt(d.MinGB), StepGB: oas.NewOptInt(d.StepGB)})
	}
	for family, table := range p.Sizes {
		rows := make([]oas.SizeSpec, 0, len(catalog.Sizes))
		for _, size := range catalog.Sizes {
			spec, ok := table[size]
			if !ok {
				continue
			}
			rows = append(rows, oas.SizeSpec{Size: oas.Size(size), CPU: spec.CPU, MemoryGB: spec.MemoryGB, InstanceType: spec.InstanceType, DefaultDiskGB: oas.NewOptInt(spec.DefaultDiskGB)})
		}
		out.Sizes[family] = rows
	}
	for _, i := range p.Images {
		out.Images = append(out.Images, oas.CatalogProviderImagesItem{ID: i.ID, Os: i.OS})
	}
	return out
}

func metricOf(m catalog.Metric) oas.MetricDef {
	out := oas.MetricDef{
		Key: oas.MetricKey(m.Key), Title: m.Title, Unit: m.Unit, HigherIsBetter: m.HigherIsBetter, Group: oas.MetricGroup(m.Group),
		Scope: oas.MetricDefScope(m.Scope), DbKinds: make([]oas.DatabaseKind, 0, len(m.DBKinds)), RatingEligible: oas.NewOptBool(m.RatingEligible),
	}
	if m.Description != "" {
		out.Description = oas.NewOptString(m.Description)
	}
	for _, k := range m.DBKinds {
		out.DbKinds = append(out.DbKinds, oas.DatabaseKind(k))
	}
	return out
}
