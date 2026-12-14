package main

import (
	"fmt"
	"sort"

	"github.com/marianogappa/scfingerprint/internal/scoring"
)

func runOppDist(w *world) {
	sc, err := scoring.NewFromEmbedded()
	must(err)
	for _, split := range []string{"train", "cal", "test"} {
		var pool []*account
		for _, a := range w.accounts {
			if a.class == "stranger" && splitOf(a.fold) == split {
				pool = append(pool, a)
			}
		}
		byMatch := map[string][]*account{}
		for _, a := range pool {
			for _, g := range a.games {
				byMatch[g.MatchID] = append(byMatch[g.MatchID], a)
			}
		}
		seen := map[[2]*account]bool{}
		var cs []float64
		pairs := 0
		for m, as := range byMatch {
			if len(as) != 2 || as[0] == as[1] || seen[[2]*account{as[0], as[1]}] {
				continue
			}
			seen[[2]*account{as[0], as[1]}] = true
			p, r := gamesExcept(as[0], m, 3), gamesExcept(as[1], m, 20)
			if len(p) < 3 || len(r) < 5 {
				continue
			}
			pairs++
			cs = append(cs, cosineV(fingerprintOf(sc, p, false), fingerprintOf(sc, r, false)))
		}
		sort.Float64s(cs)
		q := func(f float64) float64 { return cs[int(f*float64(len(cs)-1))] }
		fmt.Printf("%-5s opponent pairs n=3: %d  median %.3f p90 %.3f p95 %.3f p99 %.3f max %.3f\n", split, pairs, q(.5), q(.9), q(.95), q(.99), cs[len(cs)-1])
	}
}
