package graphene

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"

	"github.com/stroppy-io/stroppy-cloud/pipelines/spec"
)

// matrixLine is one series of a Prometheus matrix: the agent that
// reported it and its finite points as [unix seconds, value].
type matrixLine struct {
	Machine string
	// Labels are the series' labels as the store returned them.
	Labels map[string]string
	Points [][2]float64
}

// matrixOf reads a Prometheus range answer.
func matrixOf(raw json.RawMessage) ([]matrixLine, error) {
	var body struct {
		Status string `json:"status"`
		Data   struct {
			Result []struct {
				Metric map[string]string `json:"metric"`
				Values [][2]any          `json:"values"`
			} `json:"result"`
		} `json:"data"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	if body.Status != "success" {
		return nil, fmt.Errorf("%s", body.Error)
	}

	out := make([]matrixLine, 0, len(body.Data.Result))
	for _, r := range body.Data.Result {
		line := matrixLine{Machine: firstOf(r.Metric, spec.AttrAgent, "graphene_agent", "instance"), Labels: r.Metric}
		for _, v := range r.Values {
			ts, ok := v[0].(float64)
			str, ok2 := v[1].(string)
			if !ok || !ok2 {
				continue
			}
			f, err := strconv.ParseFloat(str, 64)
			if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
				continue
			}

			line.Points = append(line.Points, [2]float64{ts, f})
		}

		out = append(out, line)
	}
	return out, nil
}

func firstOf(m map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := m[k]; v != "" {
			return v
		}
	}
	return ""
}
