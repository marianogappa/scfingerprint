package main

import (
	"fmt"
	"sort"
)

func accountsOf(w *world, class string) []*account {
	var out []*account
	for _, a := range w.accounts {
		if a.class == class {
			out = append(out, a)
		}
	}
	return out
}

// runFinal compares the shipped screpdb/verdict tiers with fixed cosine
// thresholds on every population, one row per evidence count.
func runFinal(w *world) {
	shipped := newSystemShipped()
	cos := newSystemShipped()
	cos.cosMode, cos.name = true, "cosine"
	taus := []float64{0.75, 0.80, 0.82, 0.85}
	pops := []struct {
		name string
		accs []*account
	}{
		{"TEST strangers", strangerPool(w, "test")},
		{"non-catalog pros", accountsOf(w, "otherpro")},
		{"ShieldBattery", accountsOf(w, "sb")},
		{"bots (excluded above)", accountsOf(w, "bot")},
		{"catalog (unseen games)", catalogPool(w)},
	}
	for _, n := range []int{1, 3, 5, 10} {
		fmt.Printf("\nn=%d\n%-24s %6s  %-20s %-20s", n, "population", "probes", "shipped screpdb high+", "shipped verdict lead+")
		for _, t := range taus {
			fmt.Printf(" %-20s", fmt.Sprintf("cosine>=%.2f", t))
		}
		fmt.Println()
		for _, p := range pops {
			sh := scoreAll(shipped, p.accs, n)
			cs := scoreAll(cos, p.accs, n)
			isCat := p.name == "catalog (unseen games)"
			count := func(ok func(i int) bool) string {
				k := 0
				for i := range sh {
					if ok(i) {
						k++
					}
				}
				return pct(k, len(sh))
			}
			hi := count(func(i int) bool { f := flagsOf(sh[i].o); return f.high && (!isCat || sh[i].correct) })
			ld := count(func(i int) bool { f := flagsOf(sh[i].o); return f.lead && (!isCat || sh[i].correct) })
			fmt.Printf("%-24s %6d  %-20s %-20s", p.name, len(sh), hi, ld)
			for _, t := range taus {
				fmt.Printf(" %-20s", count(func(i int) bool { return cs[i].z >= t && (!isCat || cs[i].correct) }))
			}
			fmt.Println()
			if isCat {
				hi := count(func(i int) bool { f := flagsOf(sh[i].o); return f.high && !sh[i].correct })
				ld := count(func(i int) bool { f := flagsOf(sh[i].o); return f.lead && !sh[i].correct })
				fmt.Printf("%-24s %6d  %-20s %-20s", "  catalog, WRONG label", len(sh), hi, ld)
				for _, t := range taus {
					fmt.Printf(" %-20s", count(func(i int) bool { return cs[i].z >= t && !cs[i].correct }))
				}
				fmt.Println()
			}
		}
	}
}

func runSBList(w *world) {
	cos := newSystemShipped()
	cos.cosMode = true
	for _, n := range []int{3, 10} {
		for _, x := range scoreAll(cos, accountsOf(w, "sb"), n) {
			second := 0.0
			if len(x.o.results) > 1 {
				second = x.o.results[1].Z
			}
			fmt.Printf("n=%-2d %-20s %-3s games=%-4d top=%-12s cos=%.3f second=%.3f\n", n, x.acc.key, modalRace(x.games), len(x.acc.games), x.top, x.z, second)
		}
	}
}

func runHubs(w *world) {
	shipped := newSystemShipped()
	cos := newSystemShipped()
	cos.cosMode = true
	accs := append(strangerPool(w, "cal"), strangerPool(w, "test")...)
	for _, n := range []int{1, 3} {
		sh, cs := scoreAll(shipped, accs, n), scoreAll(cos, accs, n)
		hs, hc := map[string]int{}, map[string]int{}
		ts, tc := 0, 0
		for i := range sh {
			if flagsOf(sh[i].o).high {
				hs[sh[i].top]++
				ts++
			}
			if cs[i].z >= 0.75 {
				hc[cs[i].top]++
				tc++
			}
		}
		top := func(m map[string]int, tot int) string {
			type kv struct {
				k string
				v int
			}
			var xs []kv
			for k, v := range m {
				xs = append(xs, kv{k, v})
			}
			sort.Slice(xs, func(i, j int) bool { return xs[i].v > xs[j].v })
			out := fmt.Sprintf("%d flags, %d labels:", tot, len(xs))
			for i, x := range xs {
				if i >= 6 {
					break
				}
				out += fmt.Sprintf(" %s %d", x.k, x.v)
			}
			return out
		}
		fmt.Printf("n=%d %d probes\n  shipped screpdb high+: %s\n  cosine>=0.75:          %s\n", n, len(sh), top(hs, ts), top(hc, tc))
	}
}
