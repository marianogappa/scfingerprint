package main

import (
	"math"
	"sort"
	"strings"

	sf "github.com/marianogappa/scfingerprint"
	"github.com/marianogappa/scfingerprint/internal/dataset"
	"github.com/marianogappa/scfingerprint/internal/fingerprint"
	"github.com/marianogappa/scfingerprint/internal/model"
	"github.com/marianogappa/scfingerprint/internal/scoring"
	"github.com/marianogappa/scfingerprint/internal/verdict"
)

type system struct {
	name     string
	scorer   *scoring.Scorer
	art      *model.Artifact
	labels   []string
	ids      []string
	fps      []*fingerprint.Fingerprint
	projs    [][]float64
	raceP    []map[string][]float64
	bars     []float64
	raceFit  bool
	mask     []bool
	noMargin bool

	nulls       map[string]float64
	zeroed      []int
	zeroVal     []float64
	amateurBars bool
	cosMode     bool
	bigCal      bool
	sameOnly    bool
	fullReport  bool
}

func newSystem(name string, scorer *scoring.Scorer) *system {
	ids, fps, err := dataset.LoadEmbedded()
	must(err)
	s := &system{name: name, scorer: scorer}
	for i, id := range ids {
		if id.Confidence != dataset.ConfidenceConfirmed && id.Confidence != dataset.ConfidenceHigh {
			continue
		}
		p, err := fps[i].Projected(scorer)
		must(err)
		rp := map[string][]float64{}
		for r, c := range fps[i].RaceCounts() {
			if c < fingerprint.MinRaceSubMeanGames {
				continue
			}
			m, _, _ := fps[i].RaceMean(r)
			w, err := scorer.Transform(m)
			must(err)
			rp[strings.ToUpper(r)] = w
		}
		s.ids = append(s.ids, id.ID)
		s.labels = append(s.labels, primaryAlias(id))
		s.fps = append(s.fps, fps[i])
		s.projs = append(s.projs, p)
		s.raceP = append(s.raceP, rp)
		s.bars = append(s.bars, id.IdentityBar())
	}
	return s
}

func primaryAlias(id dataset.Identity) string {
	for _, a := range id.Aliases {
		if a.Primary {
			return a.Name
		}
	}
	if len(id.Aliases) > 0 {
		return id.Aliases[0].Name
	}
	return id.ID
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

type outcome struct {
	results []legacyResult
	verdict string
	tier    string
}

func (s *system) transform(games [][]float64) [][]float64 {
	out := make([][]float64, len(games))
	for i, g := range games {
		w, err := s.scorer.Transform(g)
		must(err)
		out[i] = w
	}
	return out
}

func familyWise(alpha float64, n int) float64 {
	if n == 1 {
		return alpha
	}
	return 1 - math.Pow(1-alpha, float64(n))
}

var perComparisonFPR = map[string]float64{"fpr_1e2": 0.01, "fpr_1e3": 0.001, "fpr_1e4": 0.0001}

func searchFPR(ops map[string]bool, n int) float64 {
	best := 1.0
	for k, c := range ops {
		if c {
			if fw := familyWise(perComparisonFPR[k], n); fw < best {
				best = fw
			}
		}
	}
	return best
}

func (s *system) match(whitened [][]float64, race string) outcome {
	var res []legacyResult
	n := 0
	for i := range s.projs {
		if s.mask != nil && !s.mask[i] {
			continue
		}
		n++
	}
	for i, p := range s.projs {
		if s.mask != nil && !s.mask[i] {
			continue
		}
		target := p
		if s.raceFit {
			rp, ok := s.raceP[i][race]
			if !ok {
				continue
			}
			target = rp
		}
		sc, err := s.scorer.Score(whitened, target)
		must(err)
		if s.cosMode {
			sc.Z = sc.Cosine
		} else if sc.Z < 2.0 {
			continue
		}
		res = append(res, legacyResult{
			MatchResult: sf.MatchResult{
				Label: s.labels[i], Z: sc.Z, Cosine: sc.Cosine, EvidenceN: sc.EvidenceN,
				SearchFPR: searchFPR(sc.OperatingPoints, n), CatalogSize: n,
			},
			ops: sc.OperatingPoints, clears: s.bars[i] <= 0 || sc.Z >= s.bars[i],
		})
	}
	sort.SliceStable(res, func(a, b int) bool { return res[a].Z > res[b].Z })
	o := outcome{results: res, verdict: legacyMatch(res, 2.0)}
	if s.cosMode {
		o.verdict = ""
	}
	if s.noMargin && o.verdict == verdict.Strong && res[0].SearchFPR > legacyFPRStrong {
		o.verdict = verdict.Lead
	}
	if len(res) > 0 {
		o.tier = screpdbTier(res[0])
	}
	return o
}

func screpdbTier(m legacyResult) string {
	if !m.clears {
		return ""
	}
	strict, moderate := m.ops["fpr_1e4"], m.ops["fpr_1e3"]
	switch {
	case strict && m.EvidenceN >= 3:
		return "confirmed"
	case strict || moderate:
		return "high"
	}
	return ""
}

func newSystemShipped() *system {
	a, err := model.LoadEmbedded()
	must(err)
	s, err := scoring.New(a)
	must(err)
	sys := newSystem("shipped", s)
	sys.art = a
	return sys
}
