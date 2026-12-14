package main

import (
	"fmt"
	"sort"
)

type interval struct {
	start, end int64
	match      string
}

// distinctness records, per catalog identity, every game its accounts played,
// so a stranger can be proven to be someone else: they faced the pro, or were
// in a different game at the same moment.
type distinctness struct {
	byLabel map[string][]interval
}

func newDistinctness(w *world, raw []Row) *distinctness {
	d := &distinctness{byLabel: map[string][]interval{}}
	for _, r := range raw {
		a := w.byKey[r.Key]
		if a == nil || a.class != "catalog" || r.TS == 0 {
			continue
		}
		d.byLabel[a.label] = append(d.byLabel[a.label], interval{r.TS, r.TS + int64(r.DurMin*60000), r.MatchID})
	}
	for k := range d.byLabel {
		iv := d.byLabel[k]
		sort.Slice(iv, func(i, j int) bool { return iv[i].start < iv[j].start })
	}
	return d
}

// provablyNot reports whether any game of acc proves it is not catalog id.
func (d *distinctness) provablyNot(acc *account, id string) bool {
	iv := d.byLabel[id]
	for _, g := range acc.games {
		if g.TS == 0 {
			continue
		}
		s, e := g.TS, g.TS+int64(g.DurMin*60000)
		i := sort.Search(len(iv), func(i int) bool { return iv[i].start >= e })
		for j := i - 1; j >= 0 && j >= i-50; j-- {
			if iv[j].match == g.MatchID || (iv[j].start < e && s < iv[j].end) {
				return true
			}
		}
	}
	return false
}

func runProof(w *world, s *system, raw []Row) {
	d := newDistinctness(w, raw)
	accs := append(strangerPool(w, "cal"), strangerPool(w, "test")...)
	idOf := map[string]string{}
	for i, l := range s.labels {
		idOf[l] = s.ids[i]
	}
	// Proof power: for random (stranger, identity) pairs, how often can we prove distinctness?
	prov, tot := 0, 0
	for i, a := range accs {
		if len(a.games) < 3 {
			continue
		}
		id := s.ids[i%len(s.ids)]
		tot++
		if d.provablyNot(a, id) {
			prov++
		}
	}
	fmt.Printf("proof power: random stranger/identity pairs (>=3 games) provably distinct: %s\n", pct(prov, tot))
	for _, n := range []int{1, 3, 10} {
		flagged, provable, accSeen := 0, 0, map[string]bool{}
		accFlag, accProv := 0, 0
		for _, x := range scoreAll(s, accs, n) {
			f := flagsOf(x.o)
			if !f.high && !f.lead {
				continue
			}
			flagged++
			p := d.provablyNot(x.acc, idOf[x.top])
			if p {
				provable++
			}
			k := x.acc.key + "|" + x.top
			if !accSeen[k] {
				accSeen[k] = true
				accFlag++
				if p {
					accProv++
				}
			}
		}
		fmt.Printf("n=%-2d flagged stranger probes (high+ or lead+): %d, provably a different person: %s; distinct (account, claimed pro) pairs: %d, provable: %s\n", n, flagged, pct(provable, flagged), accFlag, pct(accProv, accFlag))
	}
}
