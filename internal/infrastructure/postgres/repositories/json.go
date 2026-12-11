package repositories

import (
	"encoding/json"
	"time"
)

func tagsJSON(tags map[string]string) json.RawMessage {
	if tags == nil {
		tags = map[string]string{}
	}

	raw, err := json.Marshal(tags)
	if err != nil {
		// A map of strings has nothing JSON cannot encode.
		return json.RawMessage("{}")
	}

	return raw
}

func tagsFilter(tags map[string]string) json.RawMessage {
	if len(tags) == 0 {
		return nil
	}

	return tagsJSON(tags)
}

func orEmpty(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage("{}")
	}

	return raw
}

func keepText(d time.Duration) string {
	if d <= 0 {
		return ""
	}

	return d.String()
}
