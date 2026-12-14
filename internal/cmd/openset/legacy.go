package main

import sf "github.com/marianogappa/scfingerprint"

// legacyResult is a MatchResult as v0 scored it: t-normed z, operating points
// and a per-identity bar. Kept so the old scheme stays measurable next to the
// new one.
type legacyResult struct {
	sf.MatchResult
	ops    map[string]bool
	clears bool
}

const (
	legacyFPRStrong      = 0.01
	legacyFPRLead        = 0.10
	legacyMarginStrong   = 1.5
	legacyMarginLead     = 1.5
	legacyFPRStrong1v1   = 0.001
	legacyFPRLead1v1     = 0.01
	legacyMinGamesStrong = 3
)

func legacyMatch(ms []legacyResult, minZ float64) string {
	if len(ms) == 0 {
		return "none"
	}
	top := ms[0]
	margin := top.Z - minZ
	if len(ms) > 1 {
		margin = top.Z - ms[1].Z
	}
	switch {
	case top.SearchFPR > legacyFPRLead, margin < legacyMarginLead:
		return "weak"
	case top.EvidenceN < legacyMinGamesStrong, !top.clears:
		return "lead"
	case top.SearchFPR <= legacyFPRStrong || margin >= legacyMarginStrong:
		return "strong"
	}
	return "lead"
}

func legacySame(fpr float64, n int) string {
	switch {
	case fpr > legacyFPRLead1v1:
		return "weak"
	case n < legacyMinGamesStrong:
		return "lead"
	case fpr <= legacyFPRStrong1v1:
		return "strong"
	}
	return "lead"
}
