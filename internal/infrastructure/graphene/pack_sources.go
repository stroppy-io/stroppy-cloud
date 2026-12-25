package graphene

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	managementv1 "github.com/graphene-ci/graphene/pkg/proto/management/v1"
	"k8s.io/client-go/util/jsonpath"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/errs"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/observe"
	"github.com/stroppy-io/stroppy-cloud/internal/domain/packpages"
	"github.com/stroppy-io/stroppy-cloud/pipelines/pack/abi"
	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

const (
	packSourcePoints = 300
	packLogGroups    = 256
	packFileBytes    = 4 << 20
)

// PackSources reads only the authorized run: its telemetry and its saved
// files.
type PackSources struct {
	client  *Client
	metrics observe.Metrics
	logs    observe.Logs
}

func NewPackSources(c *Client, metrics observe.Metrics, logs observe.Logs) *PackSources {
	return &PackSources{client: c, metrics: metrics, logs: logs}
}

func (p *PackSources) Read(ctx context.Context, request *packpages.SourceRequest) ([]packpages.Frame, error) {
	switch request.Source.Kind {
	case abi.SrcMetric:
		return p.metric(ctx, request)
	case abi.SrcLogCounts:
		return p.logCounts(ctx, request)
	case abi.SrcFile:
		return p.file(ctx, request)
	default:
		return nil, errs.Invalid("unsupported pack source")
	}
}

func (p *PackSources) metric(ctx context.Context, request *packpages.SourceRequest) ([]packpages.Frame, error) {
	step := max(time.Second, request.Range.End.Sub(request.Range.Start)/packSourcePoints)

	raw, err := p.metrics.Raw(ctx, request.Scope, request.Source.Expr, request.Range.Start, request.Range.End, step)
	if err != nil {
		return nil, err
	}

	return metricFrames(raw, request.Scope.Run)
}

// metricFrames turns a range answer into one frame per series. A frame is
// named by its machine, and its value field carries the labels a chart's
// legend tells lines apart by: the metric's own, `machine` and `container`.
func metricFrames(raw json.RawMessage, runID string) ([]packpages.Frame, error) {
	series, err := matrixOf(raw)
	if err != nil {
		return nil, fmt.Errorf("decode pack metric: %w", err)
	}

	frames := make([]packpages.Frame, 0, len(series))
	for i := range series {
		line := &series[i]
		machine := strings.TrimPrefix(line.Machine, spec.AgentName(runID, ""))
		times := packpages.Field{Name: "time", Type: "time", Values: make([]any, 0, len(line.Points))}

		values := packpages.Field{Name: "value", Type: "number", Values: make([]any, 0, len(line.Points))}
		for _, point := range line.Points {
			times.Values = append(times.Values, point[0]*float64(time.Second/time.Millisecond))
			values.Values = append(values.Values, point[1])
		}

		if labels := seriesLabels(line, machine, runID); len(labels) > 0 {
			values.Labels = labels
		}

		frames = append(frames, packpages.Frame{Name: machine, Fields: []packpages.Field{times, values}})
	}

	return frames, nil
}

// seriesLabels are what a reader tells two series of one expression apart by.
func seriesLabels(line *matrixLine, machine, runID string) map[string]string {
	labels := observe.OwnLabels(line.Labels)
	if machine != "" {
		labels["machine"] = machine
	}

	if container := containerOf(firstOf(line.Labels, spec.AttrEntity, "graphene_entity"), runID); container != "" {
		labels["container"] = container
	}

	return labels
}

// containerOf is the container a container entity of this run names: the
// pipeline writes it as docker/<run>-<container>.
func containerOf(entity, runID string) string {
	container, found := strings.CutPrefix(entity, "docker/"+runID+"-")
	if !found {
		return ""
	}

	return container
}

func (p *PackSources) logCounts(ctx context.Context, request *packpages.SourceRequest) ([]packpages.Frame, error) {
	const countField = "stroppy_count"

	group := ""

	if len(request.Source.By) > 0 {
		quoted := make([]string, 0, len(request.Source.By))
		for _, name := range request.Source.By {
			quoted = append(quoted, strconv.Quote(name))
		}

		group = " by (" + strings.Join(quoted, ",") + ")"
	}

	page, err := p.logs.Raw(ctx, request.Scope, request.Source.Expr+" | stats"+group+" count() as "+countField,
		request.Range.Start, request.Range.End, packLogGroups)
	if err != nil {
		return nil, err
	}

	if page.Older != "" {
		return nil, errs.New(errs.CodeLimit, "too many log groups")
	}

	fields := make([]packpages.Field, 0, len(request.Source.By)+1)
	for _, name := range request.Source.By {
		fields = append(fields, packpages.Field{Name: name, Type: "string", Values: []any{}})
	}

	count := packpages.Field{Name: "count", Type: "number", Values: []any{}}

	for i := range page.Lines {
		line := &page.Lines[i]

		value, err := strconv.ParseUint(line.Fields[countField], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("decode pack log count: %w", err)
		}

		for i, name := range request.Source.By {
			fields[i].Values = append(fields[i].Values, line.Fields[name])
		}

		count.Values = append(count.Values, value)
	}

	return []packpages.Frame{{Fields: append(fields, count)}}, nil
}

// packFileOfRun tells a run's saved file from another run's: the record
// names the run as its owner until the run hands it to the stand, and the
// spec keeps naming it as the one that saved it afterwards.
func packFileOfRun(res *managementv1.Resource, run string) bool {
	if res.GetOwner() == "run/"+run {
		return true
	}

	var owner struct {
		Owner string `json:"owner"`
	}

	return json.Unmarshal(res.GetSpec(), &owner) == nil && owner.Owner == "run/"+run
}

func (p *PackSources) file(ctx context.Context, request *packpages.SourceRequest) ([]packpages.Frame, error) {
	if request.File.Size < 0 || request.File.Size > packFileBytes {
		return nil, errs.New(errs.CodeLimit, "pack file exceeds read budget")
	}

	ctx = WithNamespace(ctx, request.Scope.Namespace)
	ref := "artifact/" + request.File.Name

	res, err := p.client.Resources.Get(ctx, connect.NewRequest(&managementv1.GetRequest{Ref: ref}))
	if err != nil {
		return nil, fmt.Errorf("read pack artifact: %w", err)
	}

	if !packFileOfRun(res.Msg.GetResource(), request.Scope.Run) {
		return nil, errs.NotFound("run file")
	}

	reader, err := p.client.Download(ctx, ref)
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	data, err := io.ReadAll(io.LimitReader(reader, request.File.Size+1))
	if err != nil {
		return nil, fmt.Errorf("read pack file: %w", err)
	}

	sum := sha256.Sum256(data)
	if int64(len(data)) != request.File.Size || hex.EncodeToString(sum[:]) != request.File.SHA256 {
		return nil, errs.New(errs.CodeInternal, "run file does not match its digest")
	}

	return packFileFrames(data, request.Source.Path)
}

func packFileFrames(data []byte, path string) ([]packpages.Frame, error) {
	var doc any
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("decode pack JSON file: %w", err)
	}

	query := jsonpath.New("pack file").AllowMissingKeys(true)

	if path == "" || path == "$" {
		path = "{@}"
	} else if !strings.HasPrefix(path, "{") {
		path = "{" + strings.TrimPrefix(path, "$") + "}"
	}

	if err := query.Parse(path); err != nil {
		return nil, fmt.Errorf("parse pack JSON path: %w", err)
	}

	matches, err := query.FindResults(doc)
	if err != nil {
		return nil, fmt.Errorf("read pack JSON path: %w", err)
	}

	field := packpages.Field{Name: "value", Type: "other", Values: []any{}}

	for _, group := range matches {
		for _, value := range group {
			field.Values = append(field.Values, value.Interface())
		}
	}

	return []packpages.Frame{{Fields: []packpages.Field{field}}}, nil
}
