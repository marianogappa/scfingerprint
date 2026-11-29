package verdict

import (
	"testing"

	scfingerprint "github.com/marianogappa/scfingerprint"
)

func TestSame(t *testing.T) {
	cases := []struct {
		name      string
		fpr       float64
		evidenceN int
		want      string
	}{
		{"strong rate on one game is a lead", 0.0001, 1, Lead},
		{"strong rate on two games is a lead", 0.0001, 2, Lead},
		{"strong rate on three games is strong", 0.0001, 3, Strong},
		{"lead rate on many games is a lead", 0.01, 30, Lead},
		{"no rate is weak", 1, 30, Weak},
	}
	for _, c := range cases {
		if got := Same(c.fpr, c.evidenceN); got != c.want {
			t.Errorf("%s: Same(%v, %d) = %q, want %q", c.name, c.fpr, c.evidenceN, got, c.want)
		}
	}
}

func TestMatch(t *testing.T) {
	const minZ = 2.0
	m := func(z, fpr float64, n int, clears bool) scfingerprint.MatchResult {
		return scfingerprint.MatchResult{Z: z, SearchFPR: fpr, EvidenceN: n, ClearsIdentityBar: clears}
	}
	cases := []struct {
		name    string
		matches []scfingerprint.MatchResult
		want    string
	}{
		{"nothing survived the filter", nil, None},
		{"no lead-grade rate is weak", []scfingerprint.MatchResult{m(4.5, 0.56, 4, true), m(2.1, 1, 4, false)}, Weak},
		{"lead-grade rate too close to the runner-up is weak", []scfingerprint.MatchResult{m(5.5, 0.079, 4, true), m(4.4, 0.56, 4, true)}, Weak},
		{"lead-grade rate with a clear gap on two games is a lead", []scfingerprint.MatchResult{m(5.5, 0.079, 2, true), m(3.0, 1, 2, false)}, Lead},
		{"clear gap below the identity bar is a lead", []scfingerprint.MatchResult{m(5.0, 0.079, 4, false), m(3.0, 1, 4, false)}, Lead},
		{"clear gap on three games clearing the bar is strong", []scfingerprint.MatchResult{m(5.0, 0.079, 3, true), m(3.0, 1, 3, false)}, Strong},
		{"a lone survivor measures its gap from the filter", []scfingerprint.MatchResult{m(5.0, 0.079, 3, true)}, Strong},
		{"a lone survivor near the filter is weak", []scfingerprint.MatchResult{m(3.2, 0.079, 3, true)}, Weak},
	}
	for _, c := range cases {
		if got := Match(c.matches, minZ); got != c.want {
			t.Errorf("%s: Match = %q, want %q", c.name, got, c.want)
		}
	}
}
