package main

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strings"

	"github.com/marianogappa/scfingerprint/internal/verdict"
)

var evidenceNs = []int{1, 3, 5, 10, 20}

const maxWindowsPerAccount = 8

type probeRec struct {
	acc   *account
	n     int
	games []Row
	o     outcome
}

func windows(a *account, n int) [][]Row {
	var out [][]Row
	for start := 0; start+n <= len(a.games) && len(out) < maxWindowsPerAccount; start += n {
		out = append(out, a.games[start:start+n])
	}
	return out
}

func modalRace(games []Row) string {
	rc := map[string]int{}
	for _, g := range games {
		rc[g.Race]++
	}
	best, bc := "", -1
	for _, r := range []string{"P", "T", "Z", "R"} {
		if rc[r] > bc {
			best, bc = r, rc[r]
		}
	}
	return best
}

func runProbes(w *world, s *system, split string, classes map[string]bool) []probeRec {
	var recs []probeRec
	for _, a := range w.accounts {
		if !classes[a.class] || (split != "all" && splitOf(a.fold) != split) {
			continue
		}
		for _, n := range evidenceNs {
			for _, win := range windows(a, n) {
				vs := make([][]float64, len(win))
				for i, g := range win {
					vs[i] = s.prep(vec64(g.Vector))
				}
				recs = append(recs, probeRec{acc: a, n: n, games: win, o: s.match(s.transform(vs), modalRace(win))})
			}
		}
	}
	return recs
}

type flags struct {
	op3, high, confirmed, lead, strong bool
}

func flagsOf(o outcome) flags {
	if len(o.results) == 0 {
		return flags{}
	}
	t := o.results[0]
	return flags{
		op3:       t.ops["fpr_1e3"],
		high:      o.tier != "",
		confirmed: o.tier == "confirmed",
		lead:      o.verdict == verdict.Lead || o.verdict == verdict.Strong,
		strong:    o.verdict == verdict.Strong,
	}
}

func isCorrect(w *world, s *system, r probeRec) bool {
	if len(r.o.results) == 0 || r.acc.class != "catalog" {
		return false
	}
	return normLabel(r.o.results[0].Label) == normLabel(labelFor(s, r.acc.label))
}

func labelFor(s *system, id string) string {
	for i, x := range s.ids {
		if x == id {
			return s.labels[i]
		}
	}
	return id
}

type tally struct{ n, op3, high, confirmed, lead, strong, correct int }

func (t *tally) add(f flags) {
	t.n++
	if f.op3 {
		t.op3++
	}
	if f.high {
		t.high++
	}
	if f.confirmed {
		t.confirmed++
	}
	if f.lead {
		t.lead++
	}
	if f.strong {
		t.strong++
	}
}

func printHeader(title string) {
	fmt.Printf("\n%s\n%-22s %6s  %-22s %-22s %-22s %-22s %-22s\n", title, "group", "probes", "top clears fpr_1e3", "screpdb high+", "screpdb confirmed", "verdict lead+", "verdict strong")
}

func printTally(name string, t tally) {
	fmt.Printf("%-22s %6d  %-22s %-22s %-22s %-22s %-22s\n", name, t.n, pct(t.op3, t.n), pct(t.high, t.n), pct(t.confirmed, t.n), pct(t.lead, t.n), pct(t.strong, t.n))
}

func evalSystem(w *world, s *system, args []string) {
	split := "test"
	if len(args) > 0 {
		split = args[0]
	}
	report(w, s, split)
}

type summary struct {
	strangerFP map[int]tally // false flags, per n
	catalogTP  map[int]tally // correct-and-flagged, per n
	catalogMis map[int]tally // wrong-label-and-flagged, per n
}

func report(w *world, s *system, split string) summary {
	recs := runProbes(w, s, split, map[string]bool{"stranger": true, "otherpro": true, "catalog": true, "sb": true})
	fmt.Printf("=== system %s, split %s, %d probes\n", s.name, split, len(recs))
	sum := summary{map[int]tally{}, map[int]tally{}, map[int]tally{}}

	printHeader("STRANGERS (unlabelled ladder accounts; every flag is a false positive)")
	for _, n := range evidenceNs {
		var t tally
		for _, r := range recs {
			if r.acc.class == "stranger" && r.n == n {
				t.add(flagsOf(r.o))
			}
		}
		sum.strangerFP[n] = t
		printTally(fmt.Sprintf("n=%d", n), t)
	}
	printHeader("STRANGERS, one probe per account (first window)")
	for _, n := range evidenceNs {
		var t tally
		seen := map[string]bool{}
		for _, r := range recs {
			if r.acc.class == "stranger" && r.n == n && !seen[r.acc.key] {
				seen[r.acc.key] = true
				t.add(flagsOf(r.o))
			}
		}
		printTally(fmt.Sprintf("n=%d", n), t)
	}
	printHeader("OTHER LABELLED PROS (not in catalog; every flag is a false positive)")
	for _, n := range evidenceNs {
		var t tally
		for _, r := range recs {
			if r.acc.class == "otherpro" && r.n == n {
				t.add(flagsOf(r.o))
			}
		}
		printTally(fmt.Sprintf("n=%d", n), t)
	}
	printHeader("SHIELDBATTERY accounts (prior sample; every flag is a false positive)")
	for _, n := range evidenceNs {
		var t tally
		for _, r := range recs {
			if r.acc.class == "sb" && r.n == n {
				t.add(flagsOf(r.o))
			}
		}
		printTally(fmt.Sprintf("n=%d", n), t)
	}
	printHeader("CATALOG PROS, held-out games: flagged AND correct label (true positives)")
	for _, n := range evidenceNs {
		var tp, mis tally
		correct := 0
		for _, r := range recs {
			if r.acc.class != "catalog" || r.n != n {
				continue
			}
			f := flagsOf(r.o)
			if isCorrect(w, s, r) {
				correct++
				tp.add(f)
				mis.n++
			} else {
				tp.n++
				mis.add(f)
			}
		}
		tp.correct = correct
		sum.catalogTP[n], sum.catalogMis[n] = tp, mis
		printTally(fmt.Sprintf("n=%d (rank1 %.1f%%)", n, 100*float64(correct)/math.Max(1, float64(tp.n))), tp)
	}
	printHeader("CATALOG PROS, held-out games: flagged with a WRONG label (misidentification)")
	for _, n := range evidenceNs {
		printTally(fmt.Sprintf("n=%d", n), sum.catalogMis[n])
	}

	for _, n := range []int{1, 3, 10} {
		printHeader(fmt.Sprintf("STRANGERS n=%d by race / max MMR / in training corpus", n))
		groups := map[string]*tally{}
		for _, r := range recs {
			if r.acc.class != "stranger" || r.n != n {
				continue
			}
			f := flagsOf(r.o)
			for _, g := range []string{"race " + modalRace(r.games), "mmr " + mmrBand(r.acc.maxMMR), fmt.Sprintf("inTrain=%v", r.acc.inTrain)} {
				if groups[g] == nil {
					groups[g] = &tally{}
				}
				groups[g].add(f)
			}
		}
		var keys []string
		for k := range groups {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			printTally(k, *groups[k])
		}
	}

	fmt.Printf("\nHUBS: catalog entries named in stranger false flags (screpdb high+ / verdict lead+), all n\n")
	hubHigh, hubLead, hubTop := map[string]int{}, map[string]int{}, map[string]int{}
	total := 0
	for _, r := range recs {
		if r.acc.class != "stranger" {
			continue
		}
		total++
		if len(r.o.results) > 0 {
			hubTop[r.o.results[0].Label]++
		}
		f := flagsOf(r.o)
		if f.high {
			hubHigh[r.o.results[0].Label]++
		}
		if f.lead {
			hubLead[r.o.results[0].Label]++
		}
	}
	type kv struct {
		k    string
		a, b int
		c    int
	}
	var hubs []kv
	for k := range hubTop {
		hubs = append(hubs, kv{k, hubHigh[k], hubLead[k], hubTop[k]})
	}
	sort.Slice(hubs, func(i, j int) bool { return hubs[i].a+hubs[i].b > hubs[j].a+hubs[j].b })
	fmt.Printf("%-16s %8s %8s %14s (of %d stranger probes; fair share of top-1 = %.1f%%)\n", "label", "high+", "lead+", "top-1 >=z2", total, 100.0/float64(len(s.labels)))
	for i, h := range hubs {
		if i >= 15 {
			break
		}
		fmt.Printf("%-16s %8d %8d %8d %5.1f%%\n", h.k, h.a, h.b, h.c, 100*float64(h.c)/float64(total))
	}
	if path := os.Getenv("OPENSET_DUMP"); path != "" {
		dumpProbes(path, recs)
	}
	return sum
}

func dumpProbes(path string, recs []probeRec) {
	f, err := os.Create(path)
	must(err)
	defer func() { _ = f.Close() }()
	for _, r := range recs {
		top, z, tier, v := "", 0.0, r.o.tier, r.o.verdict
		second := 0.0
		if len(r.o.results) > 0 {
			top, z = r.o.results[0].Label, r.o.results[0].Z
		}
		if len(r.o.results) > 1 {
			second = r.o.results[1].Z
		}
		var ids []string
		for _, g := range r.games {
			ids = append(ids, g.MatchID)
		}
		_, _ = fmt.Fprintf(f, "%s\t%s\t%s\t%d\t%s\t%d\t%s\t%.3f\t%.3f\t%s\t%s\t%s\n", r.acc.key, r.acc.class, r.acc.label, r.n, modalRace(r.games), r.acc.maxMMR, top, z, second, tier, v, strings.Join(ids, ","))
	}
}
