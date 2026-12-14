// Package verdict turns calibrated scores into the opinionated confidence
// tiers every front end reports, so the CLI and the web page can never make
// different calls on the same numbers.
package verdict

import scfingerprint "github.com/marianogappa/scfingerprint"

// Verdict tiers, from weakest to strongest.
const (
	None   = "none"
	Weak   = "weak"
	Lead   = "lead"
	Strong = "strong"
)

// Every rate here is measured on players who are not in the catalog, so it
// reads directly as "how often would this call be wrong about a stranger".
// Both bars were chosen on accounts the calibration never saw (see
// docs/OPEN_SET_EVALUATION.md).
const (
	// FPRClaim is the most often a 1:N claim may fire on a stranger: at or
	// below it a result is a lead, and with MinGamesStrong games it is strong.
	FPRClaim = 0.003
	// FPRLead1v1 is the same bar for a 1:1 comparison of two observed
	// players, one notch stricter because ladder opponents, who share rating,
	// region and era, resemble each other more than the calibration's
	// average pair. Same is never strong: two ordinary players resemble each
	// other far more often than one resembles a pro.
	FPRLead1v1 = 0.001

	MinGamesStrong = 3 // fewer games than this can never be strong
)

// Match makes the call for one player's result list, or None when nothing
// survived the minZ filter.
func Match(matches []scfingerprint.MatchResult, _ float64) string {
	if len(matches) == 0 {
		return None
	}
	top := matches[0]
	switch {
	case top.SearchFPR > FPRClaim:
		return Weak
	case top.EvidenceN < MinGamesStrong:
		return Lead
	}
	return Strong
}

// Same makes the call for a 1:1 comparison: lead at best.
func Same(fpr float64, _ int) string {
	if fpr > FPRLead1v1 {
		return Weak
	}
	return Lead
}
