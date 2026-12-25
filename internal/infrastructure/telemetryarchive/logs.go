package telemetryarchive

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/stroppy-io/stroppy-cloud/internal/domain/archive"
)

const (
	pathInsertLines = "/insert/jsonline"

	contentTypeLines = "application/stream+json"

	fieldStream   = "_stream"
	fieldStreamID = "_stream_id"
	fieldTime     = "_time"
	fieldMessage  = "_msg"
)

// copyLogs copies the run's log lines whole and answers how many.
//
// A line keeps its stream: the store orders the lines of one moment by it,
// and the links people share point at a line by that order. The stream's
// fields are a parameter of a write, so lines are gathered by them.
func (s *Stores) copyLogs(ctx context.Context, run *archive.Run) (int64, error) {
	var copied int64

	pending := map[string]*bytes.Buffer{}

	flush := func(fields string) error {
		lines := pending[fields]
		delete(pending, fields)

		return s.insertLines(ctx, fields, lines)
	}

	for _, part := range windowsOf(run, rowChunk) {
		query := logsOf(run) + " AND " + between(part.start, part.end)

		err := s.selectRows(ctx, s.cfg.Shared.LogsURL, query, func(body io.Reader) error {
			return eachLine(body, func(line []byte) error {
				fields, row, err := archivedLine(line)
				if err != nil {
					return err
				}

				if pending[fields] == nil {
					pending[fields] = &bytes.Buffer{}
				}

				pending[fields].Write(row)
				pending[fields].WriteByte('\n')

				copied++

				if pending[fields].Len() >= flushBytes {
					return flush(fields)
				}

				return nil
			})
		})
		if err != nil {
			return 0, err
		}
	}

	for fields := range pending {
		if err := flush(fields); err != nil {
			return 0, err
		}
	}

	return copied, nil
}

func (s *Stores) insertLines(ctx context.Context, streamFields string, lines io.Reader) error {
	query := url.Values{
		"_stream_fields": {streamFields}, "_time_field": {fieldTime}, "_msg_field": {fieldMessage},
	}

	return s.send(ctx, http.MethodPost, s.cfg.Archive.LogsURL+pathInsertLines+"?"+query.Encode(),
		contentTypeLines, lines, discard)
}

// archivedLine is a stored line as the archive is given it, and the names of
// its stream's fields.
func archivedLine(line []byte) (string, []byte, error) {
	var row map[string]string
	if err := json.Unmarshal(line, &row); err != nil {
		return "", nil, fmt.Errorf("%w: a log line: %w", ErrStore, err)
	}

	names, err := streamFields(row[fieldStream])
	if err != nil {
		return "", nil, err
	}

	// The store makes both again from the stream's fields.
	delete(row, fieldStream)
	delete(row, fieldStreamID)

	out, err := json.Marshal(row)
	if err != nil {
		return "", nil, fmt.Errorf("log line: %w", err)
	}

	return strings.Join(names, ","), out, nil
}

// streamFields are the names in a stream's identity, {name="value",...}; a
// name is quoted when it needs to be.
func streamFields(stream string) ([]string, error) {
	rest, opened := strings.CutPrefix(stream, "{")
	names := []string{}

	for opened && rest != "}" {
		name, value, found := strings.Cut(rest, "=")

		if strings.HasPrefix(rest, `"`) {
			quoted, err := strconv.QuotedPrefix(rest)
			if err != nil {
				return nil, fmt.Errorf("%w: a stream %q: %w", ErrStore, stream, err)
			}

			if name, err = strconv.Unquote(quoted); err != nil {
				return nil, fmt.Errorf("%w: a stream %q: %w", ErrStore, stream, err)
			}

			value, found = strings.CutPrefix(rest[len(quoted):], "=")
		}

		quoted, err := strconv.QuotedPrefix(value)
		if !found || err != nil {
			return nil, fmt.Errorf("%w: a stream %q", ErrStore, stream)
		}

		names = append(names, name)
		rest = strings.TrimPrefix(value[len(quoted):], ",")
	}

	if !opened {
		return nil, fmt.Errorf("%w: a stream %q", ErrStore, stream)
	}

	return names, nil
}
