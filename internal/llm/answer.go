package llm

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
)

// answer is one validated suggestion.
type answer struct {
	Path       string
	Confidence float64
}

var (
	errInvalidOutput = errors.New("invalid_output")
	errBadBaseURL    = errors.New("must be an http or https URL")
)

// parseAnswer validates a provider's reply as data: it must be JSON of the
// asked shape; ids must be among the n asked (1..n) and appear once; the
// category must be one of the paths offered; confidence must be within 0..1.
// Items that fail are dropped. A reply with no valid item at all is invalid.
func parseAnswer(content string, n int, paths map[string]struct{}) (map[int]answer, error) {
	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	var raw struct {
		Items []struct {
			ID         int      `json:"id"`
			Category   string   `json:"category"`
			Confidence *float64 `json:"confidence"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(content)), &raw); err != nil {
		return nil, errInvalidOutput
	}
	out := map[int]answer{}
	seen := map[int]bool{}
	for _, it := range raw.Items {
		if it.ID < 1 || it.ID > n || it.Confidence == nil {
			continue
		}
		c := *it.Confidence
		if math.IsNaN(c) || c < 0 || c > 1 {
			continue
		}
		if _, ok := paths[it.Category]; !ok {
			continue
		}
		if seen[it.ID] {
			delete(out, it.ID) // contradictory: keep neither
			continue
		}
		seen[it.ID] = true
		out[it.ID] = answer{Path: it.Category, Confidence: c}
	}
	if len(out) == 0 && n > 0 {
		return nil, errInvalidOutput
	}
	return out, nil
}
