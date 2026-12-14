package main

import (
	"fmt"
	"sort"

	"github.com/marianogappa/scfingerprint/internal/verdict"
)

type samePair struct {
	probe, ref []Row
	kind       string
}

func gamesExcept(a *account, match string, limit int) []Row {
	var out []Row
	for _, g := range a.games {
		if g.MatchID != match {
			out = append(out, g)
		}
		if len(out) >= limit {
			break
		}
	}
	return out
}

func samePairs(w *world, n int) []samePair {
	var out []samePair
	// Opponents: two accounts in one game are two people.
	byMatch := map[string][]*account{}
	for _, a := range append(strangerPool(w, "cal"), strangerPool(w, "test")...) {
		for _, g := range a.games {
			byMatch[g.MatchID] = append(byMatch[g.MatchID], a)
		}
	}
	var matches []string
	for m := range byMatch {
		matches = append(matches, m)
	}
	sort.Strings(matches)
	seen := map[string]bool{}
	for _, m := range matches {
		as := byMatch[m]
		if len(as) != 2 || seen[as[0].key+as[1].key] {
			continue
		}
		p, r := gamesExcept(as[0], m, n), gamesExcept(as[1], m, 20)
		if len(p) < n || len(r) < 5 {
			continue
		}
		seen[as[0].key+as[1].key] = true
		out = append(out, samePair{p, r, "opponents (different people)"})
	}
	// Random same-race strangers who never met.
	pool := append(strangerPool(w, "cal"), strangerPool(w, "test")...)
	cnt := 0
	for i := 0; i < len(pool) && cnt < 400; i++ {
		a, b := pool[i], pool[(i*7919+13)%len(pool)]
		if a == b || a.race != b.race || len(a.games) < n || len(b.games) < 5 {
			continue
		}
		out = append(out, samePair{a.games[:n], b.games[:min(20, len(b.games))], "random same-race strangers"})
		cnt++
	}
	// Same account, disjoint games; and a pro's other account.
	byLabel := map[string][]*account{}
	for _, a := range catalogPool(w) {
		if len(a.games) >= n+5 {
			out = append(out, samePair{a.games[:n], a.games[n:min(len(a.games), n+20)], "pro, same account"})
		}
		if len(a.games) >= n {
			byLabel[a.label] = append(byLabel[a.label], a)
		}
	}
	for _, accs := range byLabel {
		for i := range accs {
			for j := range accs {
				if i != j && len(accs[j].games) >= 5 {
					p, r := accs[i].games[:n], accs[j].games[:min(20, len(accs[j].games))]
					kind := "pro vs own other acct, same race"
					if modalRace(p) != modalRace(r) {
						kind = "pro vs own other acct, off-race"
					}
					out = append(out, samePair{p, r, kind})
				}
			}
		}
	}
	return out
}

func runSame(w *world, s *system) {
	fmt.Printf("\nSAME() 1:1 (%s)\n", s.name)
	fmt.Printf("%-3s %-30s %6s  %-22s %-22s %-22s %-22s %-22s\n", "n", "pair kind", "pairs", "verdict lead+", "verdict strong", "cos>=0.75", "cos>=0.80", "cos>=0.85")
	for _, n := range []int{1, 3, 5} {
		type t struct{ n, lead, strong, c75, c80, c85 int }
		res := map[string]*t{}
		var kinds []string
		for _, p := range samePairs(w, n) {
			raw := func(rs []Row) [][]float64 {
				out := make([][]float64, len(rs))
				for i, g := range rs {
					out[i] = vec64(g.Vector)
				}
				return out
			}
			fp, err := s.scorer.Fingerprint(s.transform(raw(p.ref))...)
			must(err)
			sc, err := s.scorer.Score(s.transform(raw(p.probe)), fp)
			must(err)
			v := legacySame(searchFPR(sc.OperatingPoints, 1), sc.EvidenceN)
			if res[p.kind] == nil {
				res[p.kind] = &t{}
				kinds = append(kinds, p.kind)
			}
			r := res[p.kind]
			r.n++
			if v == verdict.Lead || v == verdict.Strong {
				r.lead++
			}
			if v == verdict.Strong {
				r.strong++
			}
			if sc.Cosine >= 0.75 {
				r.c75++
			}
			if sc.Cosine >= 0.80 {
				r.c80++
			}
			if sc.Cosine >= 0.85 {
				r.c85++
			}
		}
		for _, k := range kinds {
			r := res[k]
			fmt.Printf("%-3d %-30s %6d  %-22s %-22s %-22s %-22s %-22s\n", n, k, r.n, pct(r.lead, r.n), pct(r.strong, r.n), pct(r.c75, r.n), pct(r.c80, r.n), pct(r.c85, r.n))
		}
	}
}

// runOppAudit lists the most similar opponent pairs with how often they met
// and whether their games ever overlapped in time with someone else.
func runOppAudit(w *world) {
	s := newSystemShipped()
	type rec struct {
		a, b     *account
		cos      float64
		meetings int
		sameName bool
	}
	meet := map[string]int{}
	byMatch := map[string][]*account{}
	for _, a := range append(strangerPool(w, "cal"), strangerPool(w, "test")...) {
		for _, g := range a.games {
			byMatch[g.MatchID] = append(byMatch[g.MatchID], a)
		}
	}
	for _, as := range byMatch {
		if len(as) == 2 {
			meet[as[0].key+"|"+as[1].key]++
		}
	}
	var recs []rec
	seen := map[string]bool{}
	for m, as := range byMatch {
		if len(as) != 2 || seen[as[0].key+"|"+as[1].key] {
			continue
		}
		p, r := gamesExcept(as[0], m, 3), gamesExcept(as[1], m, 20)
		if len(p) < 3 || len(r) < 5 {
			continue
		}
		seen[as[0].key+"|"+as[1].key] = true
		raw := func(rs []Row) [][]float64 {
			out := make([][]float64, len(rs))
			for i, g := range rs {
				out[i] = vec64(g.Vector)
			}
			return out
		}
		fp, _ := s.scorer.Fingerprint(s.transform(raw(r))...)
		sc, _ := s.scorer.Score(s.transform(raw(p)), fp)
		recs = append(recs, rec{as[0], as[1], sc.Cosine, meet[as[0].key+"|"+as[1].key], false})
	}
	hi, hiMany := 0, 0
	for _, r := range recs {
		if r.cos >= 0.8 {
			hi++
			if r.meetings >= 3 {
				hiMany++
			}
		}
	}
	many := 0
	for _, r := range recs {
		if r.meetings >= 3 {
			many++
		}
	}
	fmt.Printf("opponent pairs: %d; met >=3 times: %d; cos>=0.80: %d, of which met >=3 times: %d\n", len(recs), many, hi, hiMany)
	for _, r := range recs {
		if r.cos >= 0.8 {
			fmt.Printf("  %s (%s %s mmr %d, %d games) vs %s (%s %s mmr %d, %d games): cos %.3f, met %d times\n", r.a.key, r.a.games[0].Name, r.a.race, r.a.maxMMR, len(r.a.games), r.b.key, r.b.games[0].Name, r.b.race, r.b.maxMMR, len(r.b.games), r.cos, r.meetings)
		}
	}
}

func featIdx(name string) int {
	for i, n := range featNames {
		if n == name {
			return i
		}
	}
	panic(name)
}

func runBotProbe(w *world) {
	keys := map[string]bool{"bn:11047061": true, "bn:700701909": true, "bn:704214452": true, "bn:1487636242": true, "bn:1584825": true, "bn:1523561285": true, "bn:12129641": true, "bn:1466843561": true, "bn:702282833": true, "bn:823840289": true}
	cols := []string{"apm", "eapm", "redundancy", "hk_per_min", "hk_sel_assign_ratio", "ici_frac_0", "ici_p50", "sel_size_mean", "chats_per_min"}
	type agg struct {
		sum []float64
		n   int
	}
	grp := map[string]*agg{"suspected bots": {make([]float64, len(cols)), 0}, "other strangers": {make([]float64, len(cols)), 0}, "catalog pros": {make([]float64, len(cols)), 0}}
	for _, a := range w.accounts {
		g := ""
		switch {
		case keys[a.key]:
			g = "suspected bots"
		case a.class == "stranger":
			g = "other strangers"
		case a.class == "catalog":
			g = "catalog pros"
		default:
			continue
		}
		for _, r := range a.games {
			for i, c := range cols {
				grp[g].sum[i] += float64(r.Vector[featIdx(c)])
			}
			grp[g].n++
		}
	}
	fmt.Printf("%-16s", "group")
	for _, c := range cols {
		fmt.Printf(" %12s", c)
	}
	fmt.Println()
	for _, g := range []string{"suspected bots", "other strangers", "catalog pros"} {
		fmt.Printf("%-16s", g)
		for i := range cols {
			fmt.Printf(" %12.3f", grp[g].sum[i]/float64(grp[g].n))
		}
		fmt.Println()
	}
}
