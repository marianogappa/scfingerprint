package scfingerprint

import (
	"fmt"
	"math"
	"sort"

	"github.com/marianogappa/scfingerprint/internal/features"
	"github.com/marianogappa/scfingerprint/internal/scoring"
)

// Match identifies a single observed player against every fingerprint in db.
// Results are returned sorted by z-score descending, filtered to those at or
// above the minimum z threshold (see WithMinZ; default 2.0).
//
// Accepts the in-memory screp model so callers never pay a re-parse.
// Single-game matches are "leads"; use MatchMany with 3+ games to reach
// accusation-grade confidence.
func Match(r *Replay, playerID byte, db *Dataset, opts ...Option) ([]MatchResult, error) {
	return MatchMany([]PlayerGame{{Replay: r, PlayerID: playerID}}, db, opts...)
}

// MatchMany identifies a player observed across several games against every
// fingerprint in db. More games → stronger evidence. Results sorted by
// z-score descending, filtered to the minimum z threshold.
//
// Measured on the reference corpora: single-game EER 0.21%, 3-game same-race
// EER 0.05% with TPR@FPR=1e-3 = 1.000.
func MatchMany(games []PlayerGame, db *Dataset, opts ...Option) ([]MatchResult, error) {
	if len(games) == 0 {
		return nil, fmt.Errorf("scfingerprint: no games provided")
	}
	if db == nil || db.Len() == 0 {
		return nil, fmt.Errorf("scfingerprint: dataset is nil or empty")
	}

	o := defaultOptions()
	for _, opt := range opts {
		opt(&o)
	}

	whitened, err := extractAndTransform(games, db.scorer, db.archive)
	if err != nil {
		return nil, err
	}

	synthetic := db.scorer.IsSynthetic()
	catalogSize := db.Len()
	opinion := registryOpinion(games, o.registry)

	var results []MatchResult
	for i, fp := range db.fps {
		target := db.projs[i]
		sc, err := db.scorer.Score(whitened, target)
		if err != nil {
			return nil, err
		}
		if sc.Z < o.minZ {
			continue
		}
		results = append(results, MatchResult{
			Label:             fp.Meta.Label,
			Registry:          opinion.forLabel(fp.Meta.Label),
			Liquipedia:        db.links[i],
			Z:                 sc.Z,
			Cosine:            sc.Cosine,
			EvidenceN:         sc.EvidenceN,
			OperatingPoints:   sc.OperatingPoints,
			SearchFPR:         searchFPR(sc.OperatingPoints, catalogSize),
			IdentityBar:       db.bars[i],
			ClearsIdentityBar: db.bars[i] <= 0 || sc.Z >= db.bars[i],
			CatalogSize:       catalogSize,
			ModelIsSynthetic:  synthetic,
		})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Z > results[j].Z })
	return results, nil
}

// Same answers "are these two observed players the same human?" without
// requiring either to be in any dataset. Each side is one or more games.
// The smaller side is the probe, scored against the centroid of the larger
// one, and its game count is the evidence: calibration is per probe size, and
// a pile of games on one side cannot make up for a single game on the other.
func Same(a, b []PlayerGame, opts ...Option) (Verdict, error) {
	if len(a) == 0 || len(b) == 0 {
		return Verdict{}, fmt.Errorf("scfingerprint: both sides must have at least one game")
	}

	o := defaultOptions()
	for _, opt := range opts {
		opt(&o)
	}
	newScorer := scoring.NewFromEmbedded
	if o.archive {
		newScorer = scoring.NewFromEmbeddedArchive
	}
	scorer, err := newScorer()
	if err != nil {
		return Verdict{}, err
	}

	probe, reference := a, b
	if len(b) < len(a) {
		probe, reference = b, a
	}
	wp, err := extractAndTransform(probe, scorer, o.archive)
	if err != nil {
		return Verdict{}, err
	}
	wr, err := extractAndTransform(reference, scorer, o.archive)
	if err != nil {
		return Verdict{}, err
	}

	fpRef, err := scorer.Fingerprint(wr...)
	if err != nil {
		return Verdict{}, err
	}

	sc, err := scorer.Score(wp, fpRef)
	if err != nil {
		return Verdict{}, err
	}
	return Verdict{
		Z:                sc.Z,
		Cosine:           sc.Cosine,
		EvidenceN:        sc.EvidenceN,
		GamesA:           len(a),
		GamesB:           len(b),
		OperatingPoints:  sc.OperatingPoints,
		FPR:              searchFPR(sc.OperatingPoints, 1),
		ModelIsSynthetic: scorer.IsSynthetic(),
	}, nil
}

// perComparisonFPR maps each named operating point to the per-comparison
// false-positive rate it represents.
var perComparisonFPR = map[string]float64{
	"fpr_1e2": 0.01,
	"fpr_1e3": 0.001,
	"fpr_1e4": 0.0001,
}

// searchFPR converts the per-comparison operating points a hit clears into the
// family-wise false-positive rate it achieves across a catalog of N entries:
// the probability that a stranger would score at least this high against *some*
// entry, not against one specific entry.
//
// Šidák: a per-comparison rate α over N independent comparisons gives a
// family-wise rate of 1-(1-α)^N. The strictest point the hit clears gives the
// tightest claim, so that is the one reported. A hit clearing no point gets 1.0
// — no confidence to state.
//
// For example, clearing fpr_1e3 against a 68-entry catalog means ~6.6%
// family-wise: better than chance, but nowhere near proof. That gap between
// per-comparison and family-wise confidence is exactly why a 1:N sweep needs
// this correction reported alongside the raw z.
func searchFPR(perComparison map[string]bool, catalogSize int) float64 {
	if catalogSize < 1 {
		catalogSize = 1
	}
	best := 1.0
	for name, clears := range perComparison {
		if !clears {
			continue
		}
		alpha, ok := perComparisonFPR[name]
		if !ok {
			continue
		}
		if fw := familyWise(alpha, catalogSize); fw < best {
			best = fw
		}
	}
	return best
}

// familyWise applies the Šidák correction. The N=1 case returns alpha
// verbatim: 1-(1-α)^1 is mathematically α but picks up float noise
// (0.010000000000000009), which matters to consumers comparing against
// exact thresholds.
func familyWise(alpha float64, n int) float64 {
	if n == 1 {
		return alpha
	}
	return 1 - math.Pow(1-alpha, float64(n))
}

// extractAndTransform resolves each PlayerGame to a raw vector, then
// transforms it through the scorer's pipeline into the whitened space.
func extractAndTransform(games []PlayerGame, scorer *scoring.Scorer, archive bool) ([][]float64, error) {
	whitened := make([][]float64, len(games))
	for i, g := range games {
		vec, _, err := resolveVector(g, archive)
		if err != nil {
			return nil, err
		}
		w, err := scorer.Transform(vec)
		if err != nil {
			return nil, err
		}
		whitened[i] = w
	}
	return whitened, nil
}

// resolveVector turns a PlayerGame into a raw feature vector and race,
// either from a pre-extracted vector or by extracting from the replay.
func resolveVector(g PlayerGame, archive bool) ([]float64, string, error) {
	if g.Vector != nil {
		return g.Vector, g.Race, nil
	}
	if g.Replay == nil {
		return nil, "", fmt.Errorf("scfingerprint: PlayerGame has neither Vector nor Replay")
	}
	pfs, err := features.Extract(g.Replay)
	if err != nil {
		return nil, "", fmt.Errorf("scfingerprint: extracting features: %w", err)
	}
	for _, pf := range pfs {
		if pf.PlayerID == g.PlayerID {
			race := g.Race
			if race == "" {
				race = pf.Race
			}
			if archive {
				return pf.ArchiveVector, race, nil
			}
			return pf.Vector, race, nil
		}
	}
	return nil, "", fmt.Errorf("scfingerprint: playerID %d not found in replay", g.PlayerID)
}
