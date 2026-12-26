package common

import (
	"strings"
	"testing"
)

func TestStableScores(t *testing.T) {
	query := StableScores(1, "scores_relax")
	for _, want := range []string{"client = 0 AND variant = 1", ") scores_relax", "AS 300_count"} {
		if !strings.Contains(query, want) {
			t.Errorf("%q is missing from %s", want, query)
		}
	}
}
