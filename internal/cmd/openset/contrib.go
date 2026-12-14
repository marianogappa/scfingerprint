package main

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/marianogappa/scfingerprint/internal/features"
)

var featNames = func() []string {
	n, err := features.FeatureNames(features.Version)
	must(err)
	return n
}()

// featureGroup puts each raw feature in a habit family; hotkey features are
// grouped by the control group they describe, so "double-taps hotkey 1" is one
// group however many columns record it.
func featureGroup(name string) string {
	var i, j int
	switch {
	case scan(name, "hk_assign_g%d", &i), scan(name, "hk_select_g%d", &i), scan(name, "firstassign_g%d", &i):
		return fmt.Sprintf("hotkey %d", i)
	case scan(name, "hktrans_%d_%d", &i, &j):
		if i == j {
			return fmt.Sprintf("hotkey %d", i)
		}
		return "hotkey transitions"
	case name == "hk_double_tap_rate" || name == "dbltap_gap_med" || strings.HasPrefix(name, "dblgap_h"):
		return "double-tap"
	case strings.HasPrefix(name, "hk_") || strings.HasPrefix(name, "a2s"):
		return "hotkey volume/latency"
	case strings.HasPrefix(name, "bigram_"):
		return "command bigrams"
	case strings.HasPrefix(name, "bici_"):
		return "pair gaps (bici)"
	case strings.HasPrefix(name, "preici_"):
		return "gap before class"
	case strings.HasPrefix(name, "ici") || strings.HasPrefix(name, "burst"):
		return "rhythm"
	case strings.HasPrefix(name, "dist"):
		return "click distance"
	case strings.HasPrefix(name, "frac_") || strings.HasPrefix(name, "sel_") || name == "queued_frac":
		return "command mix"
	case strings.HasPrefix(name, "apm") || name == "eapm" || name == "redundancy":
		return "tempo"
	}
	return "other"
}

func scan(s, format string, args ...any) bool {
	n, err := fmt.Sscanf(s, format, args...)
	return err == nil && n == len(args)
}

// standardizedMean returns the probe's mean standardized value on each
// selected feature: whitening is linear, so this is what the score sees.
func (s *system) standardizedMean(raw [][]float64) []float64 {
	a := s.art
	out := make([]float64, a.K)
	for _, v := range raw {
		for i, idx := range a.SelectedIndices {
			out[i] += (v[idx] - a.Means[idx]) / a.Stds[idx] / float64(len(raw))
		}
	}
	return out
}

// contributions splits the raw cosine between the probe and target into one
// additive term per selected feature: cos = sp·(Wᵀt) / (|W sp| |t|).
func (s *system) contributions(raw [][]float64, target []float64) []float64 {
	a := s.art
	sp := s.standardizedMean(raw)
	k := a.K
	u := make([]float64, k)
	wp := make([]float64, k)
	for i := 0; i < k; i++ {
		for j := 0; j < k; j++ {
			u[j] += a.WhiteningMatrix[i*k+j] * target[i]
			wp[i] += a.WhiteningMatrix[i*k+j] * sp[j]
		}
	}
	nt, np := norm(target), norm(wp)
	c := make([]float64, k)
	for j := range c {
		c[j] = sp[j] * u[j] / (nt * np)
	}
	return c
}

func norm(v []float64) float64 {
	s := 0.0
	for _, x := range v {
		s += x * x
	}
	return math.Sqrt(s)
}

func (s *system) groupContrib(c []float64) map[string]float64 {
	g := map[string]float64{}
	for j, idx := range s.art.SelectedIndices {
		g[featureGroup(featNames[idx])] += c[j]
	}
	return g
}

func topKey(m map[string]float64) (string, float64) {
	best, bv := "", math.Inf(-1)
	for k, v := range m {
		if v > bv || (v == bv && k < best) {
			best, bv = k, v
		}
	}
	return best, bv
}

// withoutGroup resets one feature group to the training mean in every game.
func (s *system) withoutGroup(raw [][]float64, group string) [][]float64 {
	out := make([][]float64, len(raw))
	for i, v := range raw {
		c := append([]float64(nil), v...)
		for j, name := range featNames {
			if featureGroup(name) == group {
				c[j] = s.art.Means[j]
			}
		}
		out[i] = c
	}
	return out
}

func (s *system) targetFor(i int, race string) ([]float64, bool) {
	if s.raceFit {
		t, ok := s.raceP[i][race]
		return t, ok
	}
	return s.projs[i], true
}

func (s *system) indexOf(label string) int {
	for i, l := range s.labels {
		if l == label {
			return i
		}
	}
	return -1
}

type explainRow struct {
	cos, top1, top3, topGroupS float64
	topGroup                   string
	z, zLGO                    float64
}

func (s *system) explain(raw [][]float64, race, label string) explainRow {
	i := s.indexOf(label)
	t, _ := s.targetFor(i, race)
	c := s.contributions(raw, t)
	cos := 0.0
	var pos []float64
	for _, x := range c {
		cos += x
		if x > 0 {
			pos = append(pos, x)
		}
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(pos)))
	tot := 0.0
	for _, x := range pos {
		tot += x
	}
	top3 := 0.0
	for k := 0; k < 3 && k < len(pos); k++ {
		top3 += pos[k]
	}
	g, gv := topKey(s.groupContrib(c))
	z := s.scoreOne(raw, t)
	zl := s.scoreOne(s.withoutGroup(raw, g), t)
	return explainRow{cos: cos, top1: pos[0] / cos, top3: top3 / cos, topGroup: g, topGroupS: gv / cos, z: z, zLGO: zl}
}

func (s *system) scoreOne(raw [][]float64, target []float64) float64 {
	sc, err := s.scorer.Score(s.transform(raw), target)
	must(err)
	if s.cosMode {
		return sc.Cosine
	}
	return sc.Z
}

func runExplain(w *world, s *system) {
	type agg struct {
		rows   []explainRow
		groups map[string]int
	}
	kinds := map[string]*agg{}
	add := func(kind string, r explainRow) {
		if kinds[kind] == nil {
			kinds[kind] = &agg{groups: map[string]int{}}
		}
		kinds[kind].rows = append(kinds[kind].rows, r)
		kinds[kind].groups[r.topGroup]++
	}
	for _, n := range []int{1, 3, 10} {
		for _, pool := range []struct {
			name string
			accs []*account
		}{{"stranger", append(strangerPool(w, "cal"), strangerPool(w, "test")...)}, {"catalog", catalogPool(w)}} {
			for _, x := range scoreAll(s, pool.accs, n) {
				f := flagsOf(x.o)
				if !f.high && !f.lead {
					continue
				}
				if pool.name == "catalog" && !x.correct {
					continue
				}
				raw := rawOf(x)
				kind := fmt.Sprintf("%s n=%d", map[string]string{"stranger": "FALSE flag", "catalog": "TRUE flag"}[pool.name], n)
				add(kind, s.explain(raw, modalRace(x.games), x.top))
			}
		}
	}
	var keys []string
	for k := range kinds {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Printf("\nCONTRIBUTION ANALYSIS (%s): how much of each flagged claim rests on few features\n", s.name)
	fmt.Printf("%-18s %5s %8s %9s %9s %10s %9s %9s %11s\n", "kind", "count", "med cos", "top1 feat", "top3 feat", "top group", "med z", "z w/o grp", "survive>=4.5")
	for _, k := range keys {
		a := kinds[k]
		var cos, t1, t3, tg, z, zl []float64
		surv := 0
		for _, r := range a.rows {
			cos, t1, t3, tg, z, zl = append(cos, r.cos), append(t1, r.top1), append(t3, r.top3), append(tg, r.topGroupS), append(z, r.z), append(zl, r.zLGO)
			if r.zLGO >= 4.5 {
				surv++
			}
		}
		fmt.Printf("%-18s %5d %8.3f %8.0f%% %8.0f%% %9.0f%% %9.2f %9.2f %10.0f%%\n", k, len(a.rows), med(cos), 100*med(t1), 100*med(t3), 100*med(tg), med(z), med(zl), 100*float64(surv)/float64(len(a.rows)))
	}
	fmt.Printf("\nTop contributing feature group per flagged claim:\n")
	for _, k := range keys {
		type kv struct {
			k string
			v int
		}
		var gs []kv
		for g, c := range kinds[k].groups {
			gs = append(gs, kv{g, c})
		}
		sort.Slice(gs, func(i, j int) bool { return gs[i].v > gs[j].v })
		var parts []string
		for i, g := range gs {
			if i >= 5 {
				break
			}
			parts = append(parts, fmt.Sprintf("%s %d", g.k, g.v))
		}
		fmt.Printf("  %-18s %s\n", k, strings.Join(parts, ", "))
	}
}

func rawOf(x scored) [][]float64 {
	out := make([][]float64, len(x.games))
	for i, g := range x.games {
		out[i] = vec64(g.Vector)
	}
	return out
}

func med(xs []float64) float64 {
	if len(xs) == 0 {
		return math.NaN()
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	return s[len(s)/2]
}
