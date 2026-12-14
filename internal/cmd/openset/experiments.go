package main

import (
	"fmt"
	"log"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/marianogappa/scfingerprint/internal/scoring"
	"github.com/marianogappa/scfingerprint/internal/training"
)

// Evaluation subsets shared by every system so they are comparable:
//
//	strangers: unlabelled accounts never in the shipped training corpus;
//	  CAL fold tunes thresholds, TEST fold reports.
//	catalog: catalog accounts' games outside the shipped training corpus
//	  (later harvests), so no model has seen them.
func strangerPool(w *world, split string) []*account {
	var out []*account
	for _, a := range w.accounts {
		if a.class == "stranger" && !a.inTrain && splitOf(a.fold) == split {
			out = append(out, a)
		}
	}
	return out
}

func catalogPool(w *world) []*account {
	var out []*account
	for _, a := range w.accounts {
		if a.class != "catalog" {
			continue
		}
		c := *a
		c.games = nil
		for _, g := range a.games {
			if g.Source != "corpus" {
				c.games = append(c.games, g)
			}
		}
		out = append(out, &c)
	}
	return out
}

type scored struct {
	acc     *account
	games   []Row
	n       int
	top     string
	z       float64
	rel     float64 // z minus the top identity's null p95 (amateur-measured when available)
	cos     float64
	zLGO    float64
	margin  float64
	correct bool
	o       outcome
}

func scoreAll(s *system, accs []*account, n int) []scored {
	var out []scored
	for _, a := range accs {
		for _, win := range windows(a, n) {
			vs := make([][]float64, len(win))
			for i, g := range win {
				vs[i] = s.prep(vec64(g.Vector))
			}
			o := s.match(s.transform(vs), modalRace(win))
			sc := scored{acc: a, games: win, n: n, z: math.Inf(-1), rel: math.Inf(-1), o: o}
			if len(o.results) > 0 {
				sc.top, sc.z = o.results[0].Label, o.results[0].Z
				sc.rel = sc.z - s.nullOf(sc.top)
				sc.cos = o.results[0].Cosine
				sc.margin = sc.z
				if len(o.results) > 1 {
					sc.margin = sc.z - o.results[1].Z
				}
				if s.art != nil && (sc.z >= 3 || (s.cosMode && sc.z >= 0.55)) {
					raw := make([][]float64, len(win))
					for i, g := range win {
						raw[i] = s.prep(vec64(g.Vector))
					}
					sc.zLGO = s.explain(raw, modalRace(win), sc.top).zLGO
				} else {
					sc.zLGO = sc.z
				}
				sc.correct = a.class == "catalog" && normLabel(sc.top) == normLabel(labelFor(s, a.label))
			}
			out = append(out, sc)
		}
	}
	return out
}

func thresholdAt(neg []float64, fpr float64) float64 {
	s := append([]float64(nil), neg...)
	sort.Float64s(s)
	k := int(math.Floor(fpr * float64(len(s))))
	if k >= len(s) {
		return math.Inf(-1)
	}
	return s[len(s)-1-k] + 1e-9
}

func countAtLeast(xs []float64, t float64) int {
	c := 0
	for _, x := range xs {
		if x >= t {
			c++
		}
	}
	return c
}

type curve struct {
	calNeg, testNeg, pos []float64 // pos: -inf when the top label is wrong
	posWrong             []float64 // catalog probes whose top label is wrong
}

var scoreKinds = []struct {
	name string
	f    func(scored) float64
}{
	{"top z", func(x scored) float64 { return x.z }},
	{"top z - identity null (amateur CAL)", func(x scored) float64 { return x.rel }},
	{"raw cosine of top-z entry", func(x scored) float64 {
		if math.IsInf(x.z, -1) {
			return math.Inf(-1)
		}
		return x.cos
	}},
	{"z after removing the claim's top feature group", func(x scored) float64 { return x.zLGO }},
	{"lead over runner-up", func(x scored) float64 { return x.margin }},
}

type pools struct{ cal, test, cat []scored }

func scorePools(s *system, w *world, n int) pools {
	return pools{scoreAll(s, s.calPool(w), n), scoreAll(s, strangerPool(w, "test"), n), scoreAll(s, catalogPool(w), n)}
}

func buildCurve(p pools, pick func(scored) float64) curve {
	var c curve
	for _, x := range p.cal {
		c.calNeg = append(c.calNeg, pick(x))
	}
	for _, x := range p.test {
		c.testNeg = append(c.testNeg, pick(x))
	}
	for _, x := range p.cat {
		if x.correct {
			c.pos = append(c.pos, pick(x))
		} else {
			c.pos = append(c.pos, math.Inf(-1))
			c.posWrong = append(c.posWrong, pick(x))
		}
	}
	return c
}

func printCurves(s *system, w *world) {
	ns := []int{1, 3, 5, 10}
	ps := map[int]pools{}
	for _, n := range ns {
		ps[n] = scorePools(s, w, n)
	}
	for _, kind := range scoreKinds {
		fmt.Printf("\n[%s] score = %s. Thresholds tuned on CAL strangers, reported on TEST strangers and unseen catalog games.\n", s.name, kind.name)
		fmt.Printf("%-4s %-9s %8s %-24s %-24s %-20s  %s\n", "n", "targetFPR", "thresh", "TEST stranger FPR", "catalog TPR (correct)", "catalog misID", "CAL/TEST/pos sizes")
		for _, n := range ns {
			c := buildCurve(ps[n], kind.f)
			for _, target := range []float64{0.05, 0.01, 0.001} {
				t := thresholdAt(c.calNeg, target)
				fp := countAtLeast(c.testNeg, t)
				tp := countAtLeast(c.pos, t)
				mis := countAtLeast(c.posWrong, t)
				fmt.Printf("%-4d %-9g %8.3f %-24s %-24s %-20s  %d/%d/%d\n", n, target, t, pct(fp, len(c.testNeg)), pct(tp, len(c.pos)), pct(mis, len(c.pos)), len(c.calNeg), len(c.testNeg), len(c.pos))
			}
			for _, target := range []float64{0.01, 0.001} {
				t := thresholdAt(c.testNeg, target)
				fmt.Printf("     TEST-oracle FPR %-6g -> TPR %.1f%%\n", target, 100*float64(countAtLeast(c.pos, t))/float64(len(c.pos)))
			}
		}
	}
}

// amateurNulls measures each identity's 95th-percentile n=1 z against CAL
// strangers, the population a deployed search actually sees.
func (s *system) setAmateurNulls(w *world, margin float64, setBars bool) {
	per := make([][]float64, len(s.projs))
	saveMask, saveRace := s.mask, s.raceFit
	for _, a := range s.calPool(w) {
		for _, g := range a.games {
			wv := s.transform([][]float64{s.prep(vec64(g.Vector))})
			for i, p := range s.projs {
				target := p
				if saveRace {
					rp, ok := s.raceP[i][g.Race]
					if !ok {
						continue
					}
					target = rp
				}
				sc, err := s.scorer.Score(wv, target)
				must(err)
				if s.cosMode {
					sc.Z = sc.Cosine
				}
				per[i] = append(per[i], sc.Z)
			}
		}
	}
	s.mask, s.raceFit = saveMask, saveRace
	s.nulls = map[string]float64{}
	for i := range s.projs {
		sort.Float64s(per[i])
		p95 := per[i][int(0.95*float64(len(per[i])-1))]
		s.nulls[normLabel(s.labels[i])] = p95
		if setBars {
			s.bars[i] = p95 + margin
		}
	}
}

func (s *system) nullOf(label string) float64 {
	if s.nulls == nil {
		return 0
	}
	return s.nulls[normLabel(label)]
}

func (s *system) prep(v []float64) []float64 {
	if s.zeroed == nil {
		return v
	}
	out := append([]float64(nil), v...)
	for _, i := range s.zeroed {
		out[i] = s.zeroVal[i]
	}
	return out
}

// samplesFor turns accounts' games into training samples, one identity per account.
func samplesFor(accs []*account, onlySource string) []training.Sample {
	var out []training.Sample
	for _, a := range accs {
		for _, g := range a.games {
			if onlySource != "" && g.Source != onlySource {
				continue
			}
			out = append(out, training.Sample{File: g.MatchID, Player: a.key, Race: g.Race, StartTime: time.UnixMilli(g.TS), DurationMin: g.DurMin, NumHumans: 2, Vector: vec64(g.Vector)})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Player != out[j].Player {
			return out[i].Player < out[j].Player
		}
		return out[i].StartTime.Before(out[j].StartTime)
	})
	return out
}

// proTrainingAccounts reproduces the shipped training population: every
// account labelled in the repo corpus, with its corpus games (catalog
// accounts keep their enrollment games here too, as the shipped run did).
func proTrainingAccounts(w *world, raw []Row) []*account {
	byKey := map[string]*account{}
	var out []*account
	for _, r := range raw {
		if r.Source != "corpus" || r.Aurora == 0 {
			continue
		}
		a := w.byKey[r.Key]
		if a == nil || !a.inTrain {
			continue
		}
		c, ok := byKey[r.Key]
		if !ok {
			c = &account{key: r.Key, class: a.class}
			byKey[r.Key] = c
			out = append(out, c)
		}
		c.games = append(c.games, r)
	}
	return out
}

func fitSystem(name string, samples []training.Sample, cfg training.Config) *system {
	art, err := training.Fit(samples, cfg)
	must(err)
	s, err := scoring.New(art)
	must(err)
	log.Printf("fit %s: %d samples, %d players", name, art.Provenance.NumGames, art.Provenance.NumPlayers)
	sys := newSystem(name, s)
	sys.art = art
	return sys
}

func strangerTrain(w *world, minGames int) []*account {
	var out []*account
	for _, a := range w.accounts {
		if a.class == "stranger" && !a.inTrain && splitOf(a.fold) == "train" && len(a.games) >= minGames {
			out = append(out, a)
		}
	}
	return out
}

func runExperiment(name string, w *world, args []string) {
	raw := loadRows(os.Args[2])
	pros := proTrainingAccounts(w, raw)
	var systems []*system
	for _, spec := range strings.Split(name, "+") {
		systems = append(systems, buildSystem(spec, w, pros))
	}
	for _, s := range systems {
		if s.sameOnly {
			runSame(w, s)
			continue
		}
		s.setAmateurNulls(w, 2.5, s.amateurBars)
		printCurves(s, w)
		if s.fullReport {
			report(w, s, "test")
		}
	}
}

func buildSystem(spec string, w *world, pros []*account) *system {
	opts := strings.Split(spec, ",")
	base := opts[0]
	var s *system
	cfg := training.DefaultConfig()
	switch base {
	case "shipped":
		s = newSystemShipped()
	case "retrain-pros":
		s = fitSystem(base, samplesFor(pros, ""), cfg)
	case "retrain-mixed":
		samples := append(samplesFor(pros, ""), samplesFor(strangerTrain(w, 5), "")...)
		s = fitSystem(base, samples, cfg)
	case "retrain-mixed-big":
		cfg.CohortSize = 200
		samples := append(samplesFor(pros, ""), samplesFor(strangerTrain(w, 3), "")...)
		cfg.MinGamesPerPlayer = 3
		s = fitSystem(base, samples, cfg)
	default:
		log.Fatalf("unknown system %q", base)
	}
	s.name = spec
	for _, o := range opts[1:] {
		switch o {
		case "race":
			s.raceFit = true
		case "amateurbars":
			s.amateurBars = true
		case "nomargin":
			s.noMargin = true
		case "same":
			s.sameOnly = true
		case "bigcal":
			s.bigCal = true
		case "cos":
			s.cosMode = true
		case "full":
			s.fullReport = true
		default:
			log.Fatalf("unknown option %q", o)
		}
	}
	return s
}

// calPool is the stranger population thresholds and nulls are tuned on. A
// system that never trained on strangers may also use the train fold.
func (s *system) calPool(w *world) []*account {
	p := strangerPool(w, "cal")
	if s.bigCal {
		p = append(p, strangerPool(w, "train")...)
	}
	return p
}
