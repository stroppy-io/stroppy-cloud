package packrun

// Words the run's payloads, labels and records share: the keys of a
// milestone's payload, of a failure's params and of a record's labels.
const (
	wordError   = "error"
	wordKey     = "key"
	wordName    = "name"
	wordMachine = "machine"
	wordStep    = "step"
	wordRole    = "role"
	wordRun     = "run"
	kindService = "service"
	kindJob     = "job"
)
