package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-faster/jx"
	"gopkg.in/yaml.v3"

	"github.com/stroppy-io/stroppy-cloud/internal/documents"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

/*
LIBRARY WIRE HELPERS: the entity header, derived blocks (topology preview,
requirements, effective configs), documents in JSON or YAML, cursors.
Listing cursors are plain offsets: library sizes are small and every sort
key is served by one query.
*/

func cursorOffset(cursor oas.OptString) (int, error) {
	c, ok := cursor.Get()
	if !ok || c == "" {
		return 0, nil
	}

	n, err := strconv.Atoi(c)
	if err != nil || n < 0 {
		return 0, errs.Invalid("cursor").Because("cursor_invalid")
	}

	return n, nil
}

// page trims a limit+1 slice and renders the meta.
func page[T any](items []T, offset, limit int) ([]T, oas.PageMeta) {
	meta := oas.PageMeta{HasMore: oas.NewOptBool(false)}

	if len(items) > limit {
		items = items[:limit]
		meta.HasMore = oas.NewOptBool(true)
		meta.NextCursor = oas.NewOptNilString(strconv.Itoa(offset + limit))
	}

	return items, meta
}

func tagsOf(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}

	return m
}

func tagsFilterOf(filter oas.OptString) map[string]string {
	value, ok := filter.Get()
	if !ok || value == "" {
		return nil
	}

	out := map[string]string{}

	for _, pair := range splitTags(value) {
		key, tag, _ := cutTag(pair)
		out[key] = tag
	}

	return out
}

func splitTags(text string) []string {
	var out []string

	start := 0

	for i := 0; i <= len(text); i++ {
		if i == len(text) || text[i] == ',' {
			if i > start {
				out = append(out, text[start:i])
			}

			start = i + 1
		}
	}

	return out
}

func cutTag(pair string) (string, string, bool) {
	for i := range len(pair) {
		if pair[i] == '=' || pair[i] == ':' {
			return pair[:i], pair[i+1:], true
		}
	}

	return pair, "", false
}

// --- documents --------------------------------------------------------------

func exportDocumentOf(doc documents.Document) *oas.ExportDocument {
	out := &oas.ExportDocument{
		APIVersion: doc.APIVersion, Kind: oas.ExportDocumentKind(doc.Kind), Spec: oas.ExportDocumentSpec{},
	}

	meta := oas.ExportDocumentMetadata{Name: oas.NewOptString(doc.Metadata.Name)}
	if doc.Metadata.Description != "" {
		meta.Description = oas.NewOptString(doc.Metadata.Description)
	}

	if len(doc.Metadata.Tags) > 0 {
		meta.Tags = oas.NewOptExportDocumentMetadataTags(oas.ExportDocumentMetadataTags(doc.Metadata.Tags))
	}

	out.Metadata = oas.NewOptExportDocumentMetadata(meta)

	var m map[string]json.RawMessage

	_ = json.Unmarshal(browserSchemaJSON(doc.Spec), &m)
	for k, v := range m {
		out.Spec[k] = jx.Raw(v)
	}

	return out
}

func documentFrom(wire *oas.ExportDocument) documents.Document {
	out := documents.Document{APIVersion: wire.APIVersion, Kind: string(wire.Kind)}
	if meta, ok := wire.Metadata.Get(); ok {
		out.Metadata.Name = meta.Name.Or("")

		out.Metadata.Description = meta.Description.Or("")
		if tags, found := meta.Tags.Get(); found {
			out.Metadata.Tags = tags
		}
	}

	out.Spec = rawOf(oas.SchemaValue(wire.Spec))

	return out
}

// yamlDocument renders a document as YAML.
func yamlDocument(d documents.Document) (io.Reader, error) {
	raw, err := json.Marshal(d)
	if err != nil {
		return nil, fmt.Errorf("encode document: %w", err)
	}

	generic, err := spec.DecodeObject(raw)
	if err != nil {
		return nil, err
	}

	out, err := yaml.Marshal(generic)
	if err != nil {
		return nil, fmt.Errorf("render yaml: %w", err)
	}

	return bytesReader(out), nil
}

// maxDocumentBytes is the largest document an import body may hold.
const maxDocumentBytes = 4 << 20

// documentFromYAML parses a YAML document.
func documentFromYAML(r io.Reader) (documents.Document, error) {
	body, err := io.ReadAll(io.LimitReader(r, maxDocumentBytes))
	if err != nil {
		return documents.Document{}, fmt.Errorf("read document: %w", err)
	}

	var generic map[string]any
	if err := yaml.Unmarshal(body, &generic); err != nil {
		return documents.Document{}, errs.Wrap(errs.CodeInvalid, "yaml", err)
	}

	raw, err := json.Marshal(generic)
	if err != nil {
		return documents.Document{}, errs.Wrap(errs.CodeInvalid, "yaml", err)
	}

	var d documents.Document
	if err := json.Unmarshal(raw, &d); err != nil {
		return documents.Document{}, errs.Wrap(errs.CodeInvalid, "document", err)
	}

	return d, nil
}

func diffOf(changes []documents.Change) *oas.Diff {
	out := &oas.Diff{Changes: make([]oas.DiffChangesItem, 0, len(changes))}
	for _, c := range changes {
		item := oas.DiffChangesItem{Path: c.Path, Op: oas.DiffChangesItemOp(c.Op), A: jx.Raw(c.A), B: jx.Raw(c.B)}
		out.Changes = append(out.Changes, item)
	}

	return out
}

// documentOf decodes an import body: a JSON document or YAML text.
func documentOf(req any) (documents.Document, error) {
	switch r := req.(type) {
	case *oas.ExportDocument:
		return documentFrom(r), nil
	case *oas.ImportPresetReqApplicationYaml:
		return documentFromYAML(r.Data)
	}

	return documents.Document{}, errs.Invalid("unsupported document body").Because("unsupported_document_body")
}

type acceptKey struct{}

// WithAccept stores the request's Accept header for exporters.
func WithAccept(ctx context.Context, accept string) context.Context {
	return context.WithValue(ctx, acceptKey{}, accept)
}

func wantsYAML(ctx context.Context) bool {
	accept, _ := ctx.Value(acceptKey{}).(string) // absent = JSON

	return strings.Contains(accept, "yaml")
}

// AcceptMiddleware passes the Accept header to handlers that pick a
// representation (exports).
func AcceptMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Stroppy-Contract-Version", spec.ContractVersion)
		next.ServeHTTP(w, r.WithContext(WithAccept(r.Context(), r.Header.Get("Accept"))))
	})
}
