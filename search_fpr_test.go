package scfingerprint

import (
	"errors"
	"math"
	"path/filepath"
	"testing"

	"github.com/icza/screp/repparser"
	"github.com/marianogappa/scfingerprint/internal/features"
	"github.com/marianogappa/scfingerprint/internal/synthtest"
)

func TestMatchResultHasSearchFPR(t *testing.T) {
	names, _ := features.FeatureNames(features.Version)
	d := len(names)
	scorer := synthtest.Scorer(t, synthtest.Corpus(0, 30, 60, d))

	db, err := newDatasetWithScorer(scorer)
	if err != nil {
		t.Fatal(err)
	}
	for p := 0; p < 10; p++ {
		fp := NewFingerprint(Meta{Label: synthtest.GameID(p, 0)})
		for g := 0; g < 30; g++ {
			_ = fp.Add(synthtest.GameVector(p, g, d), "")
		}
		if err := db.Add(fp); err != nil {
			t.Fatal(err)
		}
	}

	probe := []PlayerGame{{Vector: synthtest.GameVector(0, 50, d)}}
	results, err := MatchMany(probe, db, WithMinZ(math.Inf(-1)))
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 {
		t.Fatal("no results")
	}
	top := results[0]
	if top.CatalogSize != 10 {
		t.Fatalf("CatalogSize = %d, want 10", top.CatalogSize)
	}
	if top.SearchFPR <= 0 || top.SearchFPR > 1 {
		t.Fatalf("SearchFPR = %g, want a rate in (0,1]", top.SearchFPR)
	}
	// A self-match is far above any stranger, so it must report a real rate
	// rather than the "too common to quote" sentinel.
	if top.SearchFPR == 1.0 {
		t.Error("self-match reported no confidence at all")
	}
}

func TestBotsAreRefused(t *testing.T) {
	r, err := repparser.ParseFileConfig(filepath.Join("internal", "botdetect", "testdata", "bots", "all_signals_ComfyUI.rep"), repparser.Config{Commands: true})
	if err != nil {
		t.Fatal(err)
	}
	var bot byte
	for _, p := range r.Header.Players {
		if p.Name == "ComfyUI" {
			bot = p.ID
		}
	}
	db, err := BuiltinDataset(ConfidenceHigh)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Match(r, bot, db); !errors.Is(err, ErrBotPlayer) {
		t.Fatalf("Match on a bot: err = %v, want ErrBotPlayer", err)
	}
	vecs, err := Extract(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vecs {
		if v.PlayerID == bot && !v.Bot {
			t.Fatal("Extract did not mark the bot")
		}
	}
	g := PlayerGame{Replay: r, PlayerID: bot}
	if _, err := Same([]PlayerGame{g}, []PlayerGame{g}); !errors.Is(err, ErrBotPlayer) {
		t.Fatalf("Same on a bot: err = %v, want ErrBotPlayer", err)
	}
	if _, err := Enroll([]PlayerGame{g}, Meta{Label: "bot"}); !errors.Is(err, ErrBotPlayer) {
		t.Fatalf("Enroll on a bot: err = %v, want ErrBotPlayer", err)
	}
}

// One bot game among a human's is dropped rather than poisoning the probe
// or refusing the player; a majority of bot games refuses them.
func TestBotGamesAreMajorityRule(t *testing.T) {
	names, _ := features.FeatureNames(features.Version)
	d := len(names)
	db, err := newDatasetWithScorer(synthtest.Scorer(t, synthtest.Corpus(0, 30, 60, d)))
	if err != nil {
		t.Fatal(err)
	}
	fp := NewFingerprint(Meta{Label: "p0"})
	for g := 0; g < 30; g++ {
		_ = fp.Add(synthtest.GameVector(0, g, d), "")
	}
	if err := db.Add(fp); err != nil {
		t.Fatal(err)
	}
	human := func(g int) PlayerGame { return PlayerGame{Vector: synthtest.GameVector(0, g, d)} }
	botGame := PlayerGame{Vector: synthtest.GameVector(5, 0, d), Bot: true}

	res, err := MatchMany([]PlayerGame{human(50), human(51), botGame}, db, WithMinZ(math.Inf(-1)))
	if err != nil {
		t.Fatalf("one bot game in three: %v", err)
	}
	if res[0].EvidenceN != 2 {
		t.Fatalf("EvidenceN = %d, want 2 (the bot game left out)", res[0].EvidenceN)
	}
	if _, err := MatchMany([]PlayerGame{human(50), botGame}, db); !errors.Is(err, ErrBotPlayer) {
		t.Fatalf("half bot games: err = %v, want ErrBotPlayer", err)
	}
}
