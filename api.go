package scfingerprint

import (
	"errors"
	"fmt"
	"sort"

	"github.com/marianogappa/scfingerprint/internal/features"
	"github.com/marianogappa/scfingerprint/internal/openset"
	"github.com/marianogappa/scfingerprint/internal/scoring"
)

// ErrBotPlayer is returned instead of any match or comparison when most of a
// player's games were played by a bot: no human hand could have produced
// them, so a style resemblance would mean nothing. The test is the same one
// screpdb uses to badge bots.
var ErrBotPlayer = errors.New("scfingerprint: player is a bot; refusing to fingerprint")

// Match identifies a single observed player against every fingerprint in db.
// Results are returned sorted by cosine descending, filtered to those at or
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
// cosine descending, filtered to the minimum z threshold.
//
// Every result carries SearchFPR: how often a player who is not in the
// catalog scores at least this high against someone in it, measured on
// thousands of non-catalog ladder accounts. It returns ErrBotPlayer when most
// games are a bot's; bot games in a human's minority are left out.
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
	calibrated := db.table.MatchesCatalog(db.Labels())
	n := len(whitened)

	var results []MatchResult
	for i, fp := range db.fps {
		sc, err := db.scorer.Score(whitened, db.projs[i])
		if err != nil {
			return nil, err
		}
		z := db.table.Z(sc.Cosine, n)
		if z < o.minZ {
			continue
		}
		rate := db.table.ComparisonSearchRate(sc.Cosine, n, catalogSize)
		if calibrated {
			rate = db.table.SearchRate(sc.Cosine, n)
		}
		results = append(results, MatchResult{
			Label:            fp.Meta.Label,
			Registry:         opinion.forLabel(fp.Meta.Label),
			Liquipedia:       db.links[i],
			Z:                z,
			Cosine:           sc.Cosine,
			EvidenceN:        n,
			SearchFPR:        rate,
			CatalogSize:      catalogSize,
			ModelIsSynthetic: synthetic,
		})
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].Cosine > results[j].Cosine })
	return results, nil
}

// Same answers "are these two observed players the same human?" without
// requiring either to be in any dataset. Each side is one or more games.
// The smaller side is the probe, scored against the centroid of the larger
// one, and its game count is the evidence: calibration is per probe size, and
// a pile of games on one side cannot make up for a single game on the other.
// FPR is how often two different non-catalog players score this high. It
// returns ErrBotPlayer when either side is a bot.
func Same(a, b []PlayerGame, opts ...Option) (Verdict, error) {
	if len(a) == 0 || len(b) == 0 {
		return Verdict{}, fmt.Errorf("scfingerprint: both sides must have at least one game")
	}

	o := defaultOptions()
	for _, opt := range opts {
		opt(&o)
	}
	newScorer, newTable := scoring.NewFromEmbedded, openset.Modern
	if o.archive {
		newScorer, newTable = scoring.NewFromEmbeddedArchive, openset.Archive
	}
	scorer, err := newScorer()
	if err != nil {
		return Verdict{}, err
	}
	table, err := newTable()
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
		Z:                table.PairZ(sc.Cosine, len(wp)),
		Cosine:           sc.Cosine,
		EvidenceN:        len(wp),
		GamesA:           len(a),
		GamesB:           len(b),
		FPR:              table.PairRate(sc.Cosine, len(wp)),
		ModelIsSynthetic: scorer.IsSynthetic(),
	}, nil
}

// extractAndTransform resolves each PlayerGame to a raw vector, then
// transforms it through the scorer's pipeline into the whitened space. Bot
// games are left out, and a player whose games are mostly a bot's is refused.
func extractAndTransform(games []PlayerGame, scorer *scoring.Scorer, archive bool) ([][]float64, error) {
	vecs, err := humanVectors(games, archive)
	if err != nil {
		return nil, err
	}
	whitened := make([][]float64, len(vecs))
	for i, vec := range vecs {
		w, err := scorer.Transform(vec)
		if err != nil {
			return nil, err
		}
		whitened[i] = w
	}
	return whitened, nil
}

// humanVectors resolves games to raw vectors, dropping bot games. Like
// screpdb, it calls the player a bot when at least half their games are.
func humanVectors(games []PlayerGame, archive bool) ([][]float64, error) {
	var out [][]float64
	bots := 0
	for _, g := range games {
		vec, _, bot, err := resolveVector(g, archive)
		if err != nil {
			return nil, err
		}
		if bot {
			bots++
			continue
		}
		out = append(out, vec)
	}
	if bots*2 >= len(games) {
		return nil, ErrBotPlayer
	}
	return out, nil
}

// resolveVector turns a PlayerGame into a raw feature vector, its race and
// whether a bot played it, either from a pre-extracted vector or by
// extracting from the replay.
func resolveVector(g PlayerGame, archive bool) ([]float64, string, bool, error) {
	if g.Vector != nil {
		return g.Vector, g.Race, g.Bot, nil
	}
	if g.Replay == nil {
		return nil, "", false, fmt.Errorf("scfingerprint: PlayerGame has neither Vector nor Replay")
	}
	pfs, err := features.Extract(g.Replay)
	if err != nil {
		return nil, "", false, fmt.Errorf("scfingerprint: extracting features: %w", err)
	}
	for _, pf := range pfs {
		if pf.PlayerID == g.PlayerID {
			race := g.Race
			if race == "" {
				race = pf.Race
			}
			if archive {
				return pf.ArchiveVector, race, pf.Bot, nil
			}
			return pf.Vector, race, pf.Bot, nil
		}
	}
	return nil, "", false, fmt.Errorf("scfingerprint: playerID %d not found in replay", g.PlayerID)
}
