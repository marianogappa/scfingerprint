package main

import (
	"fmt"
	"math"
	"sort"
)

func cosineV(a, b []float64) float64 {
	d, na, nb := 0.0, 0.0, 0.0
	for i := range a {
		d += a[i] * b[i]
		na += a[i] * a[i]
		nb += b[i] * b[i]
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return d / math.Sqrt(na*nb)
}

// normParts recomputes the scorer's z-norm and t-norm halves for one probe/target.
func (s *system) normParts(probe, target []float64) (cos, zn, tn, tMean, tStd float64) {
	c := s.art.CohortNorm
	k := s.art.K
	cos = cosineV(probe, target)
	for i := 0; i < c.NumCohort; i++ {
		zn += (cos - c.ZNormMeans[i]) / c.ZNormStds[i]
	}
	zn /= float64(c.NumCohort)
	var ts []float64
	for i := 0; i < c.NumCohort; i++ {
		ts = append(ts, cosineV(probe, c.CohortVectors[i*k:(i+1)*k]))
	}
	for _, x := range ts {
		tMean += x
	}
	tMean /= float64(len(ts))
	for _, x := range ts {
		tStd += (x - tMean) * (x - tMean)
	}
	tStd = math.Sqrt(tStd / float64(len(ts)))
	tn = (cos - tMean) / tStd
	return
}

func runNorms(w *world, s *system) {
	for _, n := range []int{1, 3} {
		for _, pool := range []struct {
			name string
			accs []*account
		}{{"strangers", append(strangerPool(w, "cal"), strangerPool(w, "test")...)}, {"catalog (own entry)", catalogPool(w)}} {
			var tStds, tMeans, zns, tns, coss []float64
			for _, a := range pool.accs {
				for _, win := range windows(a, n) {
					raw := make([][]float64, len(win))
					for i, g := range win {
						raw[i] = vec64(g.Vector)
					}
					wv, err := s.scorer.Fingerprint(s.transform(raw)...)
					must(err)
					best, bi := math.Inf(-1), 0
					for i, p := range s.projs {
						if pool.name != "strangers" {
							if s.ids[i] == a.label {
								bi = i
							}
							continue
						}
						if c := cosineV(wv, p); c > best {
							best, bi = c, i
						}
					}
					cos, zn, tn, tm, ts := s.normParts(wv, s.projs[bi])
					tStds, tMeans, zns, tns, coss = append(tStds, ts), append(tMeans, tm), append(zns, zn), append(tns, tn), append(coss, cos)
				}
			}
			q := func(xs []float64, p float64) float64 {
				c := append([]float64(nil), xs...)
				sort.Float64s(c)
				return c[int(p*float64(len(c)-1))]
			}
			fmt.Printf("n=%d %-20s probes=%5d  cos p50 %.3f p99 %.3f | cohort cos mean p50 %.3f | cohort cos std p5 %.3f p50 %.3f | znorm p50 %.2f p99 %.2f | tnorm p50 %.2f p99 %.2f\n",
				n, pool.name, len(coss), q(coss, .5), q(coss, .99), q(tMeans, .5), q(tStds, .05), q(tStds, .5), q(zns, .5), q(zns, .99), q(tns, .5), q(tns, .99))
		}
	}
}
