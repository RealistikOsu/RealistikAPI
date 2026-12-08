package v1

import "testing"

func TestRxOfScoreID(t *testing.T) {
	for id, rx := range map[int]int{1: 0, 1<<30 - 1: 0, 1 << 30: 1, 1076313203: 1, 2000000000: 2, 2000161670: 2} {
		if got := rxOfScoreID(id); got != rx {
			t.Errorf("rxOfScoreID(%d) = %d, want %d", id, got, rx)
		}
	}
}
