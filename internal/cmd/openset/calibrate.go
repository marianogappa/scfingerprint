package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"

	"github.com/marianogappa/scfingerprint/internal/dataset"
	"github.com/marianogappa/scfingerprint/internal/model"
	"github.com/marianogappa/scfingerprint/internal/openset"
	"github.com/marianogappa/scfingerprint/internal/scoring"
)

const (
	tailFraction  = 0.2
	compFraction  = 0.005
	tailMinKeep   = 200
	pairRefGames  = 20
	pairMinRef    = 5
	calWindowsMax = 8
)

// runCalibrate writes the open-set tables from the train and cal folds only;
// the test fold stays unseen for reporting.
func runCalibrate(w *world, outDir string, splits ...string) {
	if len(splits) == 0 {
		splits = []string{"train", "cal"}
	}
	use := map[string]bool{}
	for _, s := range splits {
		use[s] = true
	}
	var pool []*account
	for _, a := range w.accounts {
		if a.class == "stranger" && use[splitOf(a.fold)] {
			pool = append(pool, a)
		}
	}
	log.Printf("calibrating on %d non-bot stranger accounts (train+cal folds)", len(pool))
	for _, c := range []struct {
		file    string
		art     func() (*model.Artifact, error)
		catalog string
		archive bool
	}{
		{"modern.json", model.LoadEmbedded, dataset.CatalogModern, false},
		{"archive.json", model.LoadEmbeddedArchive, dataset.CatalogArchive, true},
	} {
		art, err := c.art()
		must(err)
		sc, err := scoring.New(art)
		must(err)
		_, fps, err := dataset.LoadEmbeddedCatalog(c.catalog)
		must(err)
		var labels []string
		var projs [][]float64
		for _, fp := range fps {
			p, err := fp.Projected(sc)
			must(err)
			projs = append(projs, p)
			labels = append(labels, fp.Meta.Label)
		}
		sort.Strings(labels)
		t := calibrateTable(sc, projs, pool, c.archive)
		t.ModelTag = sc.ModelTag()
		t.Catalog = labels
		t.Source = fmt.Sprintf("%d non-bot ladder accounts not linked to any pro (train+cal folds of the local corpus and screpharvest harvests)", len(pool))
		b, err := json.Marshal(t)
		must(err)
		must(os.WriteFile(filepath.Join(outDir, c.file), append(b, '\n'), 0o644))
		for _, k := range openset.BucketKeys {
			bk := t.Buckets[k]
			fmt.Printf("%s bucket %-2s search N=%5d comparison N=%7d pair N=%5d | cosine at search rate 1%% %.3f, 0.5%% %.3f, 0.1%% %.3f\n",
				c.file, k, bk.Search.N, bk.Comparison.N, bk.Pair.N, cosAtRate(bk.Search, 0.01), cosAtRate(bk.Search, 0.005), cosAtRate(bk.Search, 0.001))
			fmt.Printf("            pair cosine at rate 1%% %.3f\n", cosAtRate(bk.Pair, 0.01))
		}
	}
}

func cosAtRate(t openset.Tail, r float64) float64 {
	k := int(r*float64(t.N+1)) - 1
	if k < 0 || k >= len(t.Top) {
		return math.NaN()
	}
	return t.Top[k]
}

func gameVec(g Row, archive bool) []float64 {
	if archive {
		return vec64(g.Archive)
	}
	return vec64(g.Vector)
}

func fingerprintOf(sc *scoring.Scorer, games []Row, archive bool) []float64 {
	ws := make([][]float64, len(games))
	for i, g := range games {
		w, err := sc.Transform(gameVec(g, archive))
		must(err)
		ws[i] = w
	}
	fp, err := sc.Fingerprint(ws...)
	must(err)
	return fp
}

// calibrateTable measures, per evidence bucket, how stranger probes score
// against the catalog and against other strangers. The pair rate uses
// opponents, not random pairs: two players who actually meet share rating,
// region and era, which makes them the hard case Same must not confuse.
func calibrateTable(sc *scoring.Scorer, projs [][]float64, pool []*account, archive bool) *openset.Table {
	inPool := map[*account]bool{}
	byMatch := map[string][]*account{}
	for _, a := range pool {
		inPool[a] = true
		for _, g := range a.games {
			byMatch[g.MatchID] = append(byMatch[g.MatchID], a)
		}
	}
	var matchIDs []string
	for m, as := range byMatch {
		if len(as) == 2 && as[0] != as[1] {
			matchIDs = append(matchIDs, m)
		}
	}
	sort.Strings(matchIDs)
	type opp struct {
		probe, ref *account
		match      string
	}
	var opps []opp
	seen := map[[2]*account]bool{}
	for _, m := range matchIDs {
		as := byMatch[m]
		for _, d := range [][2]*account{{as[0], as[1]}, {as[1], as[0]}} {
			if !seen[d] {
				seen[d] = true
				opps = append(opps, opp{d[0], d[1], m})
			}
		}
	}

	t := &openset.Table{Buckets: map[string]openset.Bucket{}}
	for _, key := range openset.BucketKeys {
		n := openset.BucketSizes[key]
		var search, comp, pair []float64
		for _, a := range pool {
			for wi := 0; wi < calWindowsMax && (wi+1)*n <= len(a.games); wi++ {
				p := fingerprintOf(sc, a.games[wi*n:(wi+1)*n], archive)
				best := math.Inf(-1)
				for _, proj := range projs {
					c := cosineV(p, proj)
					comp = append(comp, c)
					best = math.Max(best, c)
				}
				search = append(search, best)
			}
		}
		for _, o := range opps {
			probe := gamesExcept(o.probe, o.match, len(o.probe.games))
			ref := gamesExcept(o.ref, o.match, pairRefGames)
			if len(ref) < pairMinRef {
				continue
			}
			rfp := fingerprintOf(sc, ref, archive)
			for wi := 0; wi < calWindowsMax && (wi+1)*n <= len(probe); wi++ {
				pair = append(pair, cosineV(fingerprintOf(sc, probe[wi*n:(wi+1)*n], archive), rfp))
			}
		}
		m, s := meanStdF(comp)
		pm, ps := meanStdF(pair)
		t.Buckets[key] = openset.Bucket{
			Search:     openset.NewTail(search, tailFraction, tailMinKeep),
			Comparison: openset.NewTail(comp, compFraction, tailMinKeep),
			Pair:       openset.NewTail(pair, tailFraction, tailMinKeep),
			Mean:       round5(m), Std: round5(s), PairMean: round5(pm), PairStd: round5(ps),
		}
	}
	return t
}

func round5(x float64) float64 { return math.Round(x*1e5) / 1e5 }

func meanStdF(xs []float64) (float64, float64) {
	m := 0.0
	for _, x := range xs {
		m += x
	}
	m /= float64(len(xs))
	v := 0.0
	for _, x := range xs {
		v += (x - m) * (x - m)
	}
	return m, math.Sqrt(v / float64(len(xs)))
}
