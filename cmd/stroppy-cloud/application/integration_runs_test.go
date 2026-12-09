//go:build integration

package application

type runView struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Status       string `json:"status"`
	Phase        string `json:"phase"`
	StatusReason string `json:"status_reason"`
	StandKept    bool   `json:"stand_kept"`
	Queue        struct {
		WaitingFor string `json:"waiting_for"`
		Position   int    `json:"position"`
		Live       int    `json:"live"`
		Limit      int    `json:"limit"`
	} `json:"queue"`
	Trigger    string `json:"trigger"`
	TriggerRef struct {
		ParentRunID string `json:"parent_run_id"`
	} `json:"trigger_ref"`
	TestRef struct {
		ID string `json:"id"`
	} `json:"test_ref"`
	Snapshot struct {
		Machines []struct {
			Name string `json:"name"`
			Role string `json:"role"`
			CPU  int    `json:"cpu"`
		} `json:"machines"`
	} `json:"snapshot"`
	RunSpec struct {
		Values map[string]any `json:"values"`
	} `json:"run_spec"`
	Summary struct {
		DBKind        string             `json:"db_kind"`
		TopologyLabel string             `json:"topology_label"`
		NodeCount     int                `json:"node_count"`
		ProgressPct   float64            `json:"progress_pct"`
		Headline      map[string]float64 `json:"headline"`
	} `json:"summary"`
	Result struct {
		Segments []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"segments"`
	} `json:"result"`
	IsFavorite bool   `json:"is_favorite"`
	Duration   string `json:"duration"`
}
