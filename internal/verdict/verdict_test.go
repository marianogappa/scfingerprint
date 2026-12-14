package verdict

import (
	"testing"

	scfingerprint "github.com/marianogappa/scfingerprint"
)

func TestSame(t *testing.T) {
	cases := []struct {
		name string
		fpr  float64
		want string
	}{
		{"a rare score is a lead", 0.0005, Lead},
		{"on the bar is a lead", FPRLead1v1, Lead},
		{"above the bar is weak", 0.002, Weak},
		{"no rate is weak", 1, Weak},
	}
	for _, c := range cases {
		for _, n := range []int{1, 3, 30} {
			if got := Same(c.fpr, n); got != c.want {
				t.Errorf("%s: Same(%v, %d) = %q, want %q", c.name, c.fpr, n, got, c.want)
			}
		}
	}
}

func TestMatch(t *testing.T) {
	m := func(fpr float64, n int) scfingerprint.MatchResult {
		return scfingerprint.MatchResult{SearchFPR: fpr, EvidenceN: n}
	}
	cases := []struct {
		name    string
		matches []scfingerprint.MatchResult
		want    string
	}{
		{"nothing survived the filter", nil, None},
		{"a common score is weak", []scfingerprint.MatchResult{m(0.02, 5)}, Weak},
		{"a rare score on two games is a lead", []scfingerprint.MatchResult{m(0.001, 2)}, Lead},
		{"a rare score on three games is strong", []scfingerprint.MatchResult{m(0.001, 3)}, Strong},
		{"on the bar is a claim", []scfingerprint.MatchResult{m(FPRClaim, 3)}, Strong},
		{"a close runner-up does not matter", []scfingerprint.MatchResult{m(0.001, 3), m(0.002, 3)}, Strong},
	}
	for _, c := range cases {
		if got := Match(c.matches, 2.0); got != c.want {
			t.Errorf("%s: Match = %q, want %q", c.name, got, c.want)
		}
	}
}
