package spec

// Platform failure keys (§15): the key of a failure the platform itself
// raises, whatever its type. A package's or a test's declared failure has
// its own key; the server's contract lists these (PackPlatformFailure) and
// the SPA owns their texts.
const (
	FailClosure         = "closure_unavailable"
	FailEval            = "evaluation_failed"
	FailProvision       = "provision_failed"
	FailMachine         = "machine_unavailable"
	FailQuota           = "quota_exhausted"
	FailAgent           = "agent_lost"
	FailDocker          = "docker_unavailable"
	FailPull            = "image_pull_failed"
	FailDeploy          = "deploy_failed"
	FailServiceNotReady = "service_not_ready"
	FailServiceDied     = "service_died"
	FailLink            = "link_unreachable"
	FailTooLarge        = "too_large"
	FailMetrics         = "metrics_unavailable"
	FailRunTimeout      = "run_timeout"
	// FailStepTimeout no run reports any more: a step has no limit. Runs
	// recorded before keep it, so the vocabulary does too.
	FailStepTimeout = "step_timeout"
	FailRefused     = "refused"
)

// PlatformFailures lists every platform failure key.
func PlatformFailures() []string {
	return []string{
		FailClosure, FailEval, FailProvision, FailMachine, FailQuota, FailAgent, FailDocker, FailPull, FailDeploy,
		FailServiceNotReady, FailServiceDied, FailLink, FailTooLarge, FailMetrics, FailRunTimeout,
		FailStepTimeout, FailRefused,
	}
}
