package main

import (
	"errors"
	"fmt"
	"sort"

	sf "github.com/marianogappa/scfingerprint"
	"github.com/marianogappa/scfingerprint/internal/verdict"
)

var releaseNs = []int{1, 3, 5, 10}

func publicGames(win []Row) []sf.PlayerGame {
	out := make([]sf.PlayerGame, len(win))
	for i, g := range win {
		out[i] = sf.PlayerGame{Vector: vec64(g.Vector), Race: g.Race, Bot: g.Bot}
	}
	return out
}

type releaseTally struct {
	n, refused, lead, strong, leadOK, strongOK int
	flaggedAccts                               map[string]bool
}

func (t releaseTally) cell(k int) string {
	if t.n == 0 {
		return "-"
	}
	lo, hi := wilson(k, t.n)
	return fmt.Sprintf("%5.2f%% [%.2f-%.2f] %d/%d", 100*float64(k)/float64(t.n), 100*lo, 100*hi, k, t.n)
}

// runRelease measures the public API as shipped, before and after, on the
// test fold only: none of these accounts touched training or calibration.
func runRelease(w *world) {
	db, err := sf.BuiltinDataset(sf.ConfidenceHigh)
	must(err)
	old := newSystemShipped()
	classes := []string{"stranger", "otherpro", "catalog", "bot", "sb"}
	newT := map[string]map[int]*releaseTally{}
	oldT := map[string]map[int]*releaseTally{}
	for _, c := range classes {
		newT[c], oldT[c] = map[int]*releaseTally{}, map[int]*releaseTally{}
		for _, n := range releaseNs {
			newT[c][n], oldT[c][n] = &releaseTally{}, &releaseTally{}
		}
	}
	for _, a := range w.accounts {
		if splitOf(a.fold) != "test" && a.class != "catalog" && a.class != "sb" {
			continue
		}
		if _, ok := newT[a.class]; !ok {
			continue
		}
		for _, n := range releaseNs {
			for _, win := range windows(a, n) {
				nt, ot := newT[a.class][n], oldT[a.class][n]
				nt.n++
				ot.n++
				ms, err := sf.MatchMany(publicGames(win), db)
				switch {
				case errors.Is(err, sf.ErrBotPlayer):
					nt.refused++
				case err != nil:
					must(err)
				default:
					v := verdict.Match(ms, 2.0)
					ok := len(ms) > 0 && a.class == "catalog" && normLabel(ms[0].Label) == normLabel(labelFor(old, a.label))
					if v == verdict.Lead || v == verdict.Strong {
						if nt.flaggedAccts == nil {
							nt.flaggedAccts = map[string]bool{}
						}
						nt.flaggedAccts[a.key] = true
						nt.lead++
						if ok {
							nt.leadOK++
						}
					}
					if v == verdict.Strong {
						nt.strong++
						if ok {
							nt.strongOK++
						}
					}
				}
				vs := make([][]float64, len(win))
				for i, g := range win {
					vs[i] = vec64(g.Vector)
				}
				o := old.match(old.transform(vs), "")
				ok := len(o.results) > 0 && a.class == "catalog" && normLabel(o.results[0].Label) == normLabel(labelFor(old, a.label))
				if o.tier != "" {
					ot.lead++
					if ok {
						ot.leadOK++
					}
				}
				if o.verdict == verdict.Strong {
					ot.strong++
					if ok {
						ot.strongOK++
					}
				}
			}
		}
	}
	for _, c := range classes {
		fmt.Printf("\n== %s ==\n", c)
		for _, n := range releaseNs {
			nt, ot := newT[c][n], oldT[c][n]
			if c == "catalog" {
				fmt.Printf("n=%-2d recall  OLD screpdb-high+ %s | OLD strong %s\n", n, ot.cell(ot.leadOK), ot.cell(ot.strongOK))
				fmt.Printf("     recall  NEW lead+         %s | NEW strong %s | wrong-name lead+ %s\n", nt.cell(nt.leadOK), nt.cell(nt.strongOK), nt.cell(nt.lead-nt.leadOK))
				continue
			}
			fmt.Printf("n=%-2d flagged OLD screpdb-high+ %s | OLD strong %s\n", n, ot.cell(ot.lead), ot.cell(ot.strong))
			fmt.Printf("     flagged NEW lead+         %s | NEW strong %s | refused as bot %s | distinct accounts flagged %d\n", nt.cell(nt.lead), nt.cell(nt.strong), nt.cell(nt.refused), len(nt.flaggedAccts))
		}
	}
	runReleaseSame(w)
}

func runReleaseSame(w *world) {
	var allTest []*account
	for _, a := range w.accounts {
		if a.class == "stranger" && splitOf(a.fold) == "test" {
			allTest = append(allTest, a)
		}
	}
	for _, pool := range []struct {
		name string
		accs []*account
	}{{"all test strangers", allTest}, {"test strangers outside the training corpus", strangerPool(w, "test")}} {
		runReleaseSamePool(w, pool.name, pool.accs)
	}
}

func runReleaseSamePool(w *world, poolName string, test []*account) {
	for _, n := range []int{3, 5} {
		type t struct{ n, lead, refused int }
		res := map[string]*t{}
		add := func(kind string, p, r []Row) {
			x := res[kind]
			if x == nil {
				x = &t{}
				res[kind] = x
			}
			x.n++
			v, err := sf.Same(publicGames(p), publicGames(r))
			if errors.Is(err, sf.ErrBotPlayer) {
				x.refused++
				return
			}
			must(err)
			if verdict.Same(v.FPR, v.EvidenceN) == verdict.Lead {
				x.lead++
			}
		}
		byMatch := map[string][]*account{}
		for _, a := range test {
			for _, g := range a.games {
				byMatch[g.MatchID] = append(byMatch[g.MatchID], a)
			}
		}
		var ids []string
		for m := range byMatch {
			ids = append(ids, m)
		}
		sort.Strings(ids)
		seen := map[string]bool{}
		for _, m := range ids {
			as := byMatch[m]
			if len(as) != 2 || seen[as[0].key+as[1].key] {
				continue
			}
			p, r := gamesExcept(as[0], m, n), gamesExcept(as[1], m, 20)
			if len(p) < n || len(r) < 5 {
				continue
			}
			seen[as[0].key+as[1].key] = true
			add("opponents (different people)", p, r)
		}
		for _, a := range catalogPool(w) {
			if len(a.games) >= n+5 {
				add("pro, same account", a.games[:n], a.games[n:min(len(a.games), n+20)])
			}
		}
		for _, a := range test {
			if len(a.games) >= n+5 {
				add("stranger, same account", a.games[:n], a.games[n:min(len(a.games), n+20)])
			}
		}
		fmt.Printf("\n== Same, smaller side n=%d (%s) ==\n", n, poolName)
		for _, k := range []string{"opponents (different people)", "pro, same account", "stranger, same account"} {
			x := res[k]
			if x == nil {
				continue
			}
			rt := releaseTally{n: x.n}
			fmt.Printf("%-30s lead %s\n", k, rt.cell(x.lead))
		}
	}
}

// runFlagged lists the test-fold strangers the new scheme still names, and
// whether their own games prove they are someone other than that pro.
func runFlagged(w *world, rowsPath string) {
	db, err := sf.BuiltinDataset(sf.ConfidenceHigh)
	must(err)
	old := newSystemShipped()
	idOf := map[string]string{}
	for i, l := range old.labels {
		idOf[normLabel(l)] = old.ids[i]
	}
	d := newDistinctness(w, loadRows(rowsPath))
	for _, a := range w.accounts {
		if a.class != "stranger" || splitOf(a.fold) != "test" {
			continue
		}
		hits := map[string]int{}
		probes, best := 0, 0.0
		for _, n := range []int{3, 5, 10} {
			for _, win := range windows(a, n) {
				ms, err := sf.MatchMany(publicGames(win), db)
				if err != nil {
					continue
				}
				probes++
				if v := verdict.Match(ms, 2.0); v == verdict.Strong {
					hits[ms[0].Label]++
					best = max(best, ms[0].Cosine)
				}
			}
		}
		for label, k := range hits {
			fmt.Printf("%-28s -> %-12s %d/%d probes  best cos %.3f  games %d  maxMMR %d  provably not: %v\n",
				a.key, label, k, probes, best, len(a.games), a.maxMMR, d.provablyNot(a, idOf[normLabel(label)]))
		}
	}
}
