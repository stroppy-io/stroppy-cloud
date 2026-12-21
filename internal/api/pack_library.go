package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/auth"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/matrices"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packlibrary"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packrun"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/run"
	"github.com/stroppy-io/stroppy-cloud/internal/oas"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const packPageSize = 25

func listPackEntries[E, W any](
	ctx context.Context, h *Handler, slug, search, cursor string, limit int, out packPageDecoder,
	list func(context.Context, auth.Actor, uuid.UUID, packlibrary.Query) ([]E, error),
	convert func(E) (W, time.Time, uuid.UUID),
) error {
	actor, tenant, err := h.tenantOf(ctx, slug)
	if err != nil {
		return err
	}

	query, err := packCursor(search, limit, cursor)
	if err != nil {
		return err
	}

	rows, err := list(ctx, actor, tenant.ID, query)
	if err != nil {
		return err
	}

	return packPageWire(out, packEntryPage(rows, limit, convert))
}

type packEntryHeader struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type presetPayload struct {
	packEntryHeader
	packrun.Request
}

type matrixPayload struct {
	packEntryHeader
	matrices.Definition
}

func packHeaderOf[T any](e packlibrary.Entry[T]) packEntryHeader {
	return packEntryHeader{
		ID: e.ID, Name: e.Name, Description: e.Description, CreatedAt: e.CreatedAt,
		UpdatedAt: e.UpdatedAt,
	}
}

func packCursor(search string, limit int, cursor string) (packlibrary.Query, error) {
	query := packlibrary.Query{BeforeTime: time.Now().UTC(), Search: search, Limit: limit + 1}
	if cursor == "" {
		return query, nil
	}

	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return query, errs.Invalid("invalid definition cursor")
	}

	left, right, ok := strings.Cut(string(raw), "/")
	if !ok {
		return query, errs.Invalid("invalid definition cursor")
	}

	query.BeforeTime, err = time.Parse(time.RFC3339Nano, left)
	if err != nil {
		return query, errs.Invalid("invalid definition cursor")
	}

	query.BeforeID, err = uuid.Parse(right)
	if err != nil {
		return query, errs.Invalid("invalid definition cursor")
	}

	return query, nil
}

func packCursorOf(at time.Time, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(at.Format(time.RFC3339Nano) + "/" + id.String()))
}

type packPage[T any] struct {
	Items []T     `json:"items"`
	Next  *string `json:"next_cursor"`
}

func packEntryPage[E, W any](rows []E, pageSize int, convert func(E) (W, time.Time, uuid.UUID)) packPage[W] {
	page := packPage[W]{Items: make([]W, 0, min(len(rows), pageSize))}
	for i, entry := range rows[:min(len(rows), pageSize)] {
		wire, at, id := convert(entry)
		page.Items = append(page.Items, wire)

		if i == pageSize-1 && len(rows) > pageSize {
			cursor := packCursorOf(at, id)
			page.Next = &cursor
		}
	}

	return page
}

func presetOf(e packlibrary.Preset) presetPayload {
	return presetPayload{packEntryHeader: packHeaderOf(e), Request: e.Definition}
}

func matrixOf(e packlibrary.Matrix) matrixPayload {
	return matrixPayload{packEntryHeader: packHeaderOf(e), Definition: e.Definition}
}

func presetRequest(in *oas.PresetWrite) (packrun.Request, error) {
	input := oas.PackRunInput{
		Test: in.Test, Bind: in.Bind, ProviderProfileID: in.ProviderProfileID, RunTimeout: in.RunTimeout,
	}
	if values, ok := in.Inputs.Get(); ok {
		input.Inputs.SetTo(oas.PackRunInputInputs(values))
	}

	return packRunRequestOf(&input)
}

func matrixRequest(in *oas.MatrixWrite) matrices.Definition {
	out := matrices.Definition{Presets: in.Presets, Axes: make([]matrices.Axis, 0, len(in.Axes))}
	for _, axis := range in.Axes {
		values := make([]json.RawMessage, 0, len(axis.Values))
		for _, v := range axis.Values {
			values = append(values, json.RawMessage(v))
		}

		out.Axes = append(out.Axes, matrices.Axis{Input: axis.Input.Or(""), Machine: axis.Machine.Or(false), Values: values})
	}

	return out
}

func (h *Handler) GetPreset(ctx context.Context, params oas.GetPresetParams) (*oas.Preset, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	entry, err := h.deps.PackLibrary.Preset(ctx, actor, tenant.ID, params.ID)
	if err != nil {
		return nil, err
	}

	out := new(oas.Preset)

	return out, packPageWire(out, presetOf(entry))
}

func (h *Handler) ListPresets(ctx context.Context, params oas.ListPresetsParams) (*oas.PresetPage, error) {
	out := new(oas.PresetPage)
	err := listPackEntries(ctx, h, params.Slug, params.Q.Or(""), params.Cursor.Or(""), params.Limit.Or(packPageSize),
		out, h.deps.PackLibrary.Presets, func(entry packlibrary.Preset) (presetPayload, time.Time, uuid.UUID) {
			return presetOf(entry), entry.CreatedAt, entry.ID
		})

	return out, err
}

func (h *Handler) CreatePreset(ctx context.Context, body *oas.PresetWrite, p oas.CreatePresetParams) (
	*oas.Preset, error,
) {
	return h.writePreset(ctx, p.Slug, uuid.Nil, body)
}

func (h *Handler) ReplacePreset(ctx context.Context, body *oas.PresetWrite, p oas.ReplacePresetParams) (
	*oas.Preset, error,
) {
	return h.writePreset(ctx, p.Slug, p.ID, body)
}

func (h *Handler) writePreset(ctx context.Context, slug string, presetID uuid.UUID, body *oas.PresetWrite) (
	*oas.Preset, error,
) {
	actor, tenant, err := h.tenantOf(ctx, slug)
	if err != nil {
		return nil, err
	}

	def, err := presetRequest(body)
	if err != nil {
		return nil, err
	}

	entry, err := h.deps.PackLibrary.WritePreset(ctx, actor, packlibrary.Preset{
		ID: presetID, TenantID: tenant.ID,
		Name: body.Name, Description: body.Description.Or(""), Definition: def,
	})
	if err != nil {
		return nil, err
	}

	out := new(oas.Preset)

	return out, packPageWire(out, presetOf(entry))
}

func (h *Handler) DeletePreset(ctx context.Context, params oas.DeletePresetParams) error {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return err
	}

	return h.deps.PackLibrary.DeletePreset(ctx, actor, tenant.ID, params.ID)
}

func (h *Handler) GetMatrix(ctx context.Context, params oas.GetMatrixParams) (*oas.PackMatrix, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	entry, err := h.deps.PackLibrary.Matrix(ctx, actor, tenant.ID, params.ID)
	if err != nil {
		return nil, err
	}

	out := new(oas.PackMatrix)

	return out, packPageWire(out, matrixOf(entry))
}

func (h *Handler) ListMatrices(ctx context.Context, params oas.ListMatricesParams) (*oas.MatrixPage, error) {
	out := new(oas.MatrixPage)
	err := listPackEntries(ctx, h, params.Slug, params.Q.Or(""), params.Cursor.Or(""), params.Limit.Or(packPageSize),
		out, h.deps.PackLibrary.Matrices, func(entry packlibrary.Matrix) (matrixPayload, time.Time, uuid.UUID) {
			return matrixOf(entry), entry.CreatedAt, entry.ID
		})

	return out, err
}

func (h *Handler) CreateMatrix(ctx context.Context, body *oas.MatrixWrite, p oas.CreateMatrixParams) (
	*oas.PackMatrix, error,
) {
	return h.writeMatrix(ctx, p.Slug, uuid.Nil, body)
}

func (h *Handler) ReplaceMatrix(ctx context.Context, body *oas.MatrixWrite, p oas.ReplaceMatrixParams) (
	*oas.PackMatrix, error,
) {
	return h.writeMatrix(ctx, p.Slug, p.ID, body)
}

func (h *Handler) writeMatrix(ctx context.Context, slug string, matrixID uuid.UUID, body *oas.MatrixWrite) (
	*oas.PackMatrix, error,
) {
	actor, tenant, err := h.tenantOf(ctx, slug)
	if err != nil {
		return nil, err
	}

	def := matrixRequest(body)

	entry, err := h.deps.PackLibrary.WriteMatrix(ctx, actor, packlibrary.Matrix{
		ID: matrixID, TenantID: tenant.ID,
		Name: body.Name, Description: body.Description.Or(""), Definition: def,
	})
	if err != nil {
		return nil, err
	}

	out := new(oas.PackMatrix)

	return out, packPageWire(out, matrixOf(entry))
}

func (h *Handler) DeleteMatrix(ctx context.Context, params oas.DeleteMatrixParams) error {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return err
	}

	return h.deps.PackLibrary.DeleteMatrix(ctx, actor, tenant.ID, params.ID)
}

func (h *Handler) ClonePreset(ctx context.Context, body *oas.ClonePresetReq, params oas.ClonePresetParams) (
	*oas.Preset, error,
) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	entry, err := h.deps.PackLibrary.ClonePreset(ctx, actor, tenant.ID, params.ID, body.Name)
	if err != nil {
		return nil, err
	}

	out := new(oas.Preset)

	return out, packPageWire(out, presetOf(entry))
}

func (h *Handler) ValidatePreset(ctx context.Context, params oas.ValidatePresetParams) (*oas.PackRunValidation, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	report, err := h.deps.PackLibrary.ValidatePreset(ctx, actor, tenant.ID, params.ID)
	if err != nil {
		return nil, err
	}

	out := packRunValidationOf(report)

	return &out, nil
}

// ExportPreset — the preset as a portable document, YAML or JSON.
func (h *Handler) ExportPreset(ctx context.Context, params oas.ExportPresetParams) (oas.ExportPresetRes, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	doc, err := h.deps.PackLibrary.ExportPreset(ctx, actor, tenant.ID, params.ID)
	if err != nil {
		return nil, err
	}

	if wantsYAML(ctx) {
		out, err := yamlDocument(doc)
		if err != nil {
			return nil, err
		}

		return &oas.ExportPresetOKApplicationYaml{Data: out}, nil
	}

	return exportDocumentOf(doc), nil
}

// ImportPreset — a preset from a portable document.
func (h *Handler) ImportPreset(ctx context.Context, req oas.ImportPresetReq, params oas.ImportPresetParams,
) (*oas.Preset, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	body, err := documentOf(req)
	if err != nil {
		return nil, err
	}

	entry, err := h.deps.PackLibrary.ImportPreset(ctx, actor, tenant.ID, body)
	if err != nil {
		return nil, err
	}

	out := new(oas.Preset)

	return out, packPageWire(out, presetOf(entry))
}

// DiffPreset — what differs between two presets.
func (h *Handler) DiffPreset(ctx context.Context, params oas.DiffPresetParams) (*oas.Diff, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	changes, err := h.deps.PackLibrary.DiffPresets(ctx, actor, tenant.ID, params.ID, params.Against)
	if err != nil {
		return nil, err
	}

	return diffOf(changes), nil
}

// DescribePreset — the test a preset names now, with its form.
func (h *Handler) DescribePreset(ctx context.Context, params oas.DescribePresetParams) (*oas.PackResolvedTest, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	resolved, err := h.deps.PackLibrary.DescribePreset(ctx, actor, tenant.ID, params.ID)
	if err != nil {
		return nil, err
	}

	return &oas.PackResolvedTest{
		Test: resolved.Test, ClosureSHA256: resolved.ClosureSHA256,
		Manifest: packTestManifestOf(resolved.Manifest),
	}, nil
}

func (h *Handler) LaunchPreset(ctx context.Context, params oas.LaunchPresetParams) (*oas.PackRunReceipt, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	row, err := h.deps.PackLibrary.LaunchPreset(ctx, actor, tenant.ID, params.ID, run.PackLaunchOptions{},
		params.IdempotencyKey.Or(""))
	if err != nil {
		return nil, err
	}

	out := packRunReceiptOf(&row)

	return &out, nil
}

type matrixCellPayload struct {
	Index         int32                `json:"index"`
	PresetID      uuid.UUID            `json:"preset_id"`
	Inputs        map[string]any       `json:"inputs"`
	Test          string               `json:"test,omitempty"`
	ClosureSHA256 string               `json:"closure_sha256,omitempty"`
	ExpectedMS    int64                `json:"expected_ms,omitempty"`
	Machine       *spec.MachineBinding `json:"machine,omitempty"`
	RunID         *uuid.UUID           `json:"run_id,omitempty"`
	Refusal       string               `json:"refusal,omitempty"`
	Refusals      []spec.Refusal       `json:"refusals,omitempty"`
}

func cellsOf(cells []packlibrary.Cell) []matrixCellPayload {
	out := make([]matrixCellPayload, 0, len(cells))
	for i := range cells {
		cell := &cells[i]

		inputs := cell.Request.Inputs
		if inputs == nil {
			inputs = map[string]any{}
		}

		out = append(out, matrixCellPayload{
			Index: cell.Index, PresetID: cell.PresetID, Inputs: inputs, Test: cell.Pin,
			ClosureSHA256: cell.ClosureSHA256, ExpectedMS: cell.ExpectedMS, Machine: cell.Machine,
			RunID: cell.RunID, Refusal: cell.Refusal, Refusals: cell.Refusals,
		})
	}

	return out
}

func (h *Handler) PreviewMatrix(ctx context.Context, params oas.PreviewMatrixParams) (*oas.PreviewMatrixOK, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	cells, err := h.deps.PackLibrary.PreviewMatrix(ctx, actor, tenant.ID, params.ID)
	if err != nil {
		return nil, err
	}

	out := new(oas.PreviewMatrixOK)

	return out, packPageWire(out, struct {
		Cells []matrixCellPayload `json:"cells"`
	}{Cells: cellsOf(cells)})
}

type matrixRunPayload struct {
	ID        uuid.UUID           `json:"id"`
	MatrixID  uuid.UUID           `json:"matrix_id"`
	Name      string              `json:"name"`
	Cells     []matrixCellPayload `json:"cells"`
	CreatedAt time.Time           `json:"created_at"`
}

func matrixRunOf(r packlibrary.MatrixRun) matrixRunPayload {
	return matrixRunPayload{
		ID: r.ID, MatrixID: r.MatrixID, Name: r.Name, Cells: cellsOf(r.Plan.Cells),
		CreatedAt: r.CreatedAt,
	}
}

func (h *Handler) LaunchMatrix(
	ctx context.Context, req oas.OptPackMatrixLaunch, params oas.LaunchMatrixParams,
) (*oas.PackMatrixRun, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	body := req.Or(oas.PackMatrixLaunch{})

	keep, err := keepFrom(body.Keep)
	if err != nil {
		return nil, err
	}

	if keep != nil && *keep < 0 {
		return nil, errs.Invalid("keep must not be negative").Because("keep_must_not_be_negative")
	}

	rating, explicit := body.RatingTenant.Get()
	if !explicit {
		defaults, err := h.deps.Settings.Get(ctx, actor, tenant.ID)
		if err != nil {
			return nil, err
		}

		rating = defaults.RatingTenant
	}

	opts := run.PackLaunchOptions{Keep: keep, RatingTenant: &rating}

	submission, err := h.deps.PackLibrary.LaunchMatrix(
		ctx, actor, tenant.ID, params.ID, opts, params.IdempotencyKey.Or(""),
	)
	if err != nil {
		return nil, err
	}

	out := new(oas.PackMatrixRun)

	return out, packPageWire(out, matrixRunOf(submission))
}

func (h *Handler) GetMatrixRun(ctx context.Context, params oas.GetMatrixRunParams) (*oas.PackMatrixRun, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	row, err := h.deps.PackLibrary.MatrixRun(ctx, actor, tenant.ID, params.ID)
	if err != nil {
		return nil, err
	}

	out := new(oas.PackMatrixRun)

	return out, packPageWire(out, matrixRunOf(row))
}

// CancelMatrixRun — stop every live run of the launch.
func (h *Handler) CancelMatrixRun(ctx context.Context, params oas.CancelMatrixRunParams) (*oas.PackMatrixRun, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	row, err := h.deps.PackLibrary.CancelMatrixRun(ctx, actor, tenant.ID, params.ID)
	if err != nil {
		return nil, err
	}

	out := new(oas.PackMatrixRun)

	return out, packPageWire(out, matrixRunOf(row))
}

// RetryMatrixRun — launch again the cells that failed or made no run.
func (h *Handler) RetryMatrixRun(
	ctx context.Context, params oas.RetryMatrixRunParams,
) (*oas.PackMatrixRun, error) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	row, err := h.deps.PackLibrary.RetryMatrixRun(ctx, actor, tenant.ID, params.ID, params.IdempotencyKey.Or(""))
	if err != nil {
		return nil, err
	}

	out := new(oas.PackMatrixRun)

	return out, packPageWire(out, matrixRunOf(row))
}

func (h *Handler) ListMatrixRuns(ctx context.Context, params oas.ListMatrixRunsParams) (*oas.MatrixRunPage, error) {
	out := new(oas.MatrixRunPage)
	err := listPackEntries(ctx, h, params.Slug, params.Q.Or(""), params.Cursor.Or(""), params.Limit.Or(packPageSize),
		out, h.deps.PackLibrary.MatrixRuns, func(entry packlibrary.MatrixRun) (matrixRunPayload, time.Time, uuid.UUID) {
			return matrixRunOf(entry), entry.CreatedAt, entry.ID
		})

	return out, err
}

// GetMatrixRunSummary compares completed cells with the previous matrix launch.
func (h *Handler) GetMatrixRunSummary(ctx context.Context, params oas.GetMatrixRunSummaryParams) (
	*oas.PackMatrixRunSummary, error,
) {
	actor, tenant, err := h.tenantOf(ctx, params.Slug)
	if err != nil {
		return nil, err
	}

	summary, err := h.deps.PackLibrary.MatrixRunSummary(ctx, actor, tenant.ID, params.ID)
	if err != nil {
		return nil, err
	}

	out := new(oas.PackMatrixRunSummary)

	return out, packPageWire(out, summary)
}
