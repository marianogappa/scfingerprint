package main

import (
	"fmt"
	"math"
	"sort"
)

func runShift(w *world, s *system) {
	a := s.art
	var str [][]float64
	var proAcc, strAcc []*account
	for _, acc := range w.accounts {
		switch {
		case acc.class == "catalog" || (acc.inTrain && acc.class != "sb"):
			proAcc = append(proAcc, acc)
		case acc.class == "stranger" && !acc.inTrain:
			strAcc = append(strAcc, acc)
			for _, g := range acc.games {
				str = append(str, vec64(g.Vector))
			}
		}
	}
	type fs struct {
		name        string
		shift, var_ float64
		sel         bool
	}
	selected := map[int]bool{}
	for _, i := range a.SelectedIndices {
		selected[i] = true
	}
	var out []fs
	for j := range featNames {
		m, v := 0.0, 0.0
		for _, x := range str {
			z := (x[j] - a.Means[j]) / a.Stds[j]
			m += z
			v += z * z
		}
		m /= float64(len(str))
		v = v/float64(len(str)) - m*m
		out = append(out, fs{featNames[j], m, v, selected[j]})
	}
	sort.Slice(out, func(i, j int) bool { return math.Abs(out[i].shift) > math.Abs(out[j].shift) })
	fmt.Printf("DOMAIN SHIFT: stranger games (%d) standardized with the shipped pro means/stds\n", len(str))
	nBig := 0
	for _, f := range out {
		if f.sel && math.Abs(f.shift) >= 1 {
			nBig++
		}
	}
	fmt.Printf("selected features whose stranger mean is >=1 pro-std away: %d of %d\n", nBig, a.K)
	for i, f := range out[:15] {
		fmt.Printf("  %2d %-22s mean %+6.2f  var %6.2f  selected=%v  group=%s\n", i+1, f.name, f.shift, f.var_, f.sel, featureGroup(f.name))
	}

	// Crowding: how alike are different people's 5-game fingerprints?
	crowd := func(accs []*account, label string) {
		var fps [][]float64
		for _, acc := range accs {
			if len(acc.games) < 10 {
				continue
			}
			raw := make([][]float64, 5)
			for i := 0; i < 5; i++ {
				raw[i] = vec64(acc.games[i].Vector)
			}
			fp, err := s.scorer.Fingerprint(s.transform(raw)...)
			must(err)
			fps = append(fps, fp)
		}
		var cs []float64
		for i := range fps {
			for j := i + 1; j < len(fps); j++ {
				cs = append(cs, cosineV(fps[i], fps[j]))
			}
		}
		sort.Float64s(cs)
		q := func(p float64) float64 { return cs[int(p*float64(len(cs)-1))] }
		nrm := 0.0
		for _, f := range fps {
			nrm += norm(f)
		}
		fmt.Printf("%-10s accounts=%4d pairs=%7d  cross-person cosine p50 %.3f p99 %.3f p99.9 %.3f  frac>=0.75 %.4f  mean |fp| %.2f\n", label, len(fps), len(cs), q(.5), q(.99), q(.999), float64(len(cs)-sort.SearchFloat64s(cs, 0.75))/float64(len(cs)), nrm/float64(len(fps)))
	}
	fmt.Printf("\nCROWDING in the whitened space (5-game fingerprints of different accounts):\n")
	crowd(proAcc, "pros")
	crowd(strAcc, "strangers")
}
