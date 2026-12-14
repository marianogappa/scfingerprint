package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/marianogappa/scfingerprint/internal/dataset"
	"github.com/marianogappa/scfingerprint/internal/openset"
	"github.com/marianogappa/scfingerprint/internal/scoring"
)

// runSweep scores one fold against tables built without it, at several
// claim bars, so the bars can be chosen on data the tables never saw.
func runSweep(w *world, tableDir, split string) {
	b, err := os.ReadFile(filepath.Join(tableDir, "modern.json"))
	must(err)
	var t openset.Table
	must(json.Unmarshal(b, &t))
	sc, err := scoring.NewFromEmbedded()
	must(err)
	_, fps, err := dataset.LoadEmbeddedCatalog(dataset.CatalogModern)
	must(err)
	var projs [][]float64
	var labels []string
	for _, fp := range fps {
		p, err := fp.Projected(sc)
		must(err)
		projs = append(projs, p)
		labels = append(labels, fp.Meta.Label)
	}
	claims := []float64{0.005, 0.003, 0.002, 0.001}
	fmt.Printf("1:N on %s fold (tables from %s)\n", split, tableDir)
	for _, n := range releaseNs {
		var sn, cn int
		sf := make([]int, len(claims))
		accts := make([]map[string]bool, len(claims))
		for i := range accts {
			accts[i] = map[string]bool{}
		}
		cr := make([]int, len(claims))
		for _, a := range w.accounts {
			isStranger := a.class == "stranger" && splitOf(a.fold) == split
			isCatalog := a.class == "catalog"
			if !isStranger && !isCatalog {
				continue
			}
			for _, win := range windows(a, n) {
				p := fingerprintOf(sc, win, false)
				best, bi := -2.0, -1
				for i, proj := range projs {
					if c := cosineV(p, proj); c > best {
						best, bi = c, i
					}
				}
				rate := t.SearchRate(best, n)
				if isStranger {
					sn++
				} else {
					cn++
				}
				for i, c := range claims {
					if rate > c {
						continue
					}
					if isStranger {
						sf[i]++
						accts[i][a.key] = true
					} else if normLabel(labels[bi]) == normLabel(a.label) {
						cr[i]++
					}
				}
			}
		}
		for i, c := range claims {
			fmt.Printf("n=%-2d claim<=%.3f  strangers flagged %s (%d accounts) | catalog named right %s\n", n, c,
				releaseTally{n: sn}.cell(sf[i]), len(accts[i]), releaseTally{n: cn}.cell(cr[i]))
		}
	}
	pairs := []float64{0.01, 0.003, 0.001}
	fmt.Printf("\n1:1 on %s fold\n", split)
	var pool []*account
	for _, a := range w.accounts {
		if a.class == "stranger" && splitOf(a.fold) == split {
			pool = append(pool, a)
		}
	}
	for _, n := range []int{3, 5} {
		byMatch := map[string][]*account{}
		for _, a := range pool {
			for _, g := range a.games {
				byMatch[g.MatchID] = append(byMatch[g.MatchID], a)
			}
		}
		var ids []string
		for m := range byMatch {
			ids = append(ids, m)
		}
		sort.Strings(ids)
		seen := map[[2]*account]bool{}
		on, sameN := 0, 0
		of, sr := make([]int, len(pairs)), make([]int, len(pairs))
		for _, m := range ids {
			as := byMatch[m]
			if len(as) != 2 || as[0] == as[1] || seen[[2]*account{as[0], as[1]}] {
				continue
			}
			seen[[2]*account{as[0], as[1]}] = true
			p, r := gamesExcept(as[0], m, n), gamesExcept(as[1], m, 20)
			if len(p) < n || len(r) < 5 {
				continue
			}
			on++
			rate := t.PairRate(cosineV(fingerprintOf(sc, p, false), fingerprintOf(sc, r, false)), n)
			for i, c := range pairs {
				if rate <= c {
					of[i]++
				}
			}
		}
		for _, a := range append(pool, catalogPool(w)...) {
			if len(a.games) < n+5 {
				continue
			}
			sameN++
			rate := t.PairRate(cosineV(fingerprintOf(sc, a.games[:n], false), fingerprintOf(sc, a.games[n:min(len(a.games), n+20)], false)), n)
			for i, c := range pairs {
				if rate <= c {
					sr[i]++
				}
			}
		}
		for i, c := range pairs {
			fmt.Printf("n=%d pair<=%.3f  opponents flagged %s | same account recognised %s\n", n, c,
				releaseTally{n: on}.cell(of[i]), releaseTally{n: sameN}.cell(sr[i]))
		}
	}
}
