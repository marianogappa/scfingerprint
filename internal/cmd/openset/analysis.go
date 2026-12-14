package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/marianogappa/scfingerprint/internal/dataset"
	"github.com/marianogappa/scfingerprint/internal/scoring"
)

type account struct {
	key     string
	class   string // catalog | otherpro | stranger | sb
	label   string // catalog id when class==catalog
	race    string // modal race
	maxMMR  int
	inTrain bool
	fold    int
	games   []Row // chronological, enrollment games removed for catalog accounts
}

type world struct {
	accounts []*account
	byKey    map[string]*account
	catalog  map[string]bool
}

var repoCorpus = os.Getenv("HOME") + "/Code/go/src/github.com/marianogappa/scfingerprint/corpus"
var harvestDir = os.Getenv("HOME") + "/Code/go/src/github.com/marianogappa/screpharvest"

func fold(key string) int {
	h := fnv.New32a()
	h.Write([]byte(key))
	return int(h.Sum32() % 10)
}

// split: folds 0-3 train, 4-5 cal, 6-9 test.
func splitOf(f int) string {
	switch {
	case f < 4:
		return "train"
	case f < 6:
		return "cal"
	}
	return "test"
}

func readJSONL(path string, fn func([]byte)) {
	f, err := os.Open(path)
	if err != nil {
		log.Printf("skip %s: %v", path, err)
		return
	}
	defer func() { _ = f.Close() }()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		fn(sc.Bytes())
	}
}

func normLabel(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func buildWorld(rowsPath string) *world {
	rows := loadRows(rowsPath)
	ids, _, err := dataset.LoadEmbedded()
	must(err)
	catalog := map[string]bool{}
	enrollMatch := map[string]string{}
	nameToID := map[string]string{}
	for _, id := range ids {
		catalog[id.ID] = true
		nameToID[normLabel(id.ID)] = id.ID
		for _, a := range id.Aliases {
			nameToID[normLabel(a.Name)] = id.ID
		}
		for _, m := range id.ReplayManifest {
			enrollMatch[strings.TrimSuffix(filepath.Base(m), ".rep")] = id.ID
		}
	}

	pro := map[int64]string{}
	addPro := func(a int64, name string) {
		if a == 0 || name == "" {
			return
		}
		if _, ok := pro[a]; !ok || nameToID[normLabel(name)] != "" {
			pro[a] = name
		}
	}
	var reg struct {
		Accounts []struct {
			Name     string `json:"name"`
			AuroraID int64  `json:"aurora_id"`
		} `json:"accounts"`
	}
	b, _ := os.ReadFile("internal/registry/registry.json")
	must(json.Unmarshal(b, &reg))
	for _, a := range reg.Accounts {
		addPro(a.AuroraID, a.Name)
	}
	for _, p := range []string{repoCorpus + "/pros_merged.json", harvestDir + "/pros_merged.json"} {
		var m map[string][]int64
		if b, err := os.ReadFile(p); err == nil && json.Unmarshal(b, &m) == nil {
			for name, as := range m {
				for _, a := range as {
					addPro(a, name)
				}
			}
		}
	}
	for _, p := range []string{repoCorpus + "/identities.jsonl", harvestDir + "/harvest/identities.jsonl", harvestDir + "/harvest-2026-10/identities.jsonl", harvestDir + "/harvest-shuttle/identities.jsonl"} {
		readJSONL(p, func(l []byte) {
			var id struct {
				AuroraID int64  `json:"auroraId"`
				ProName  string `json:"proName"`
				Handles  []struct {
					ProName string `json:"proName"`
					ProID   string `json:"proId"`
				} `json:"handles"`
			}
			if json.Unmarshal(l, &id) != nil {
				return
			}
			addPro(id.AuroraID, id.ProName)
			for _, h := range id.Handles {
				addPro(id.AuroraID, h.ProName)
				addPro(id.AuroraID, h.ProID)
			}
		})
	}
	for _, r := range rows {
		addPro(r.Aurora, r.ProName)
	}

	// Accounts whose games enrolled a catalog identity belong to it.
	enrollCount := map[int64]map[string]int{}
	for _, r := range rows {
		if id, ok := enrollMatch[r.MatchID]; ok && r.Aurora != 0 {
			if enrollCount[r.Aurora] == nil {
				enrollCount[r.Aurora] = map[string]int{}
			}
			enrollCount[r.Aurora][id]++
		}
	}
	for a, m := range enrollCount {
		for id, c := range m {
			if c >= 5 {
				addPro(a, id)
			}
		}
	}

	trainAcc := map[int64]bool{}
	readJSONL(repoCorpus+"/replays.jsonl", func(l []byte) {
		var r struct {
			AuroraID int64 `json:"auroraId"`
		}
		if json.Unmarshal(l, &r) == nil {
			trainAcc[r.AuroraID] = true
		}
	})

	w := &world{byKey: map[string]*account{}, catalog: catalog}
	for _, r := range rows {
		a, ok := w.byKey[r.Key]
		if !ok {
			a = &account{key: r.Key, fold: fold(r.Key), inTrain: trainAcc[r.Aurora]}
			switch name, isPro := pro[r.Aurora]; {
			case r.Source == "sb":
				a.class = "sb"
			case isPro && nameToID[normLabel(name)] != "":
				a.class, a.label = "catalog", nameToID[normLabel(name)]
			case isPro:
				a.class, a.label = "otherpro", name
			default:
				a.class = "stranger"
			}
			w.byKey[r.Key] = a
			w.accounts = append(w.accounts, a)
		}
		if r.MMR > a.maxMMR {
			a.maxMMR = r.MMR
		}
		if a.class == "catalog" && enrollMatch[r.MatchID] != "" {
			continue
		}
		a.games = append(a.games, r)
	}
	for _, a := range w.accounts {
		sort.SliceStable(a.games, func(i, j int) bool {
			if a.games[i].TS != a.games[j].TS {
				return a.games[i].TS < a.games[j].TS
			}
			return a.games[i].MatchID < a.games[j].MatchID
		})
		rc := map[string]int{}
		for _, g := range a.games {
			rc[g.Race]++
		}
		best := -1
		for _, r := range []string{"P", "T", "Z", "R"} {
			if rc[r] > best {
				a.race, best = r, rc[r]
			}
		}
	}
	hk, f0 := featIdx("hk_per_min"), featIdx("ici_frac_0")
	var both, onlyDetect, onlyHeur, humansFlagged int
	for _, a := range w.accounts {
		if len(a.games) == 0 {
			continue
		}
		detected, heur := 0, 0
		for _, g := range a.games {
			if g.Bot {
				detected++
			}
			if g.Vector[hk] < 5 && g.Vector[f0] > 0.3 {
				heur++
			}
		}
		isBot, isHeur := detected*2 >= len(a.games), heur*2 > len(a.games)
		switch {
		case isBot && isHeur:
			both++
		case isBot:
			onlyDetect++
		case isHeur:
			onlyHeur++
		}
		if isBot && (a.class == "catalog" || a.class == "otherpro") {
			humansFlagged++
		}
		if isBot && (a.class == "stranger" || a.class == "sb") {
			a.class = "bot"
		}
	}
	log.Printf("bots (screpdb botdetect, majority of games): %d; also caught by the feature heuristic: %d; heuristic-only: %d; pro accounts flagged as bots: %d",
		both+onlyDetect, both, onlyHeur, humansFlagged)
	sort.Slice(w.accounts, func(i, j int) bool { return w.accounts[i].key < w.accounts[j].key })
	return w
}

func vec64(v []float32) []float64 {
	out := make([]float64, len(v))
	for i, x := range v {
		out[i] = float64(x)
	}
	return out
}

func mmrBand(m int) string {
	switch {
	case m == 0:
		return "unknown"
	case m < 1600:
		return "<1600"
	case m < 2000:
		return "1600-1999"
	case m < 2300:
		return "2000-2299"
	}
	return ">=2300"
}

// wilson returns the 95% Wilson interval for k successes in n trials.
func wilson(k, n int) (float64, float64) {
	if n == 0 {
		return 0, 1
	}
	z := 1.96
	p := float64(k) / float64(n)
	den := 1 + z*z/float64(n)
	c := (p + z*z/(2*float64(n))) / den
	h := z * math.Sqrt(p*(1-p)/float64(n)+z*z/(4*float64(n)*float64(n))) / den
	return math.Max(0, c-h), math.Min(1, c+h)
}

func pct(k, n int) string {
	if n == 0 {
		return "      -        "
	}
	lo, hi := wilson(k, n)
	return fmt.Sprintf("%5.2f%% [%.2f-%.2f]", 100*float64(k)/float64(n), 100*lo, 100*hi)
}

func runAnalysis(name string, args []string) {
	w := buildWorld(args[0])
	switch name {
	case "census":
		census(w)
	case "baseline":
		s, err := scoring.NewFromEmbedded()
		must(err)
		evalSystem(w, newSystem("shipped", s), args[1:])
	case "proof":
		runProof(w, newSystemShipped(), loadRows(args[0]))
	case "norms":
		runNorms(w, newSystemShipped())
	case "same":
		runSame(w, newSystemShipped())
	case "shift":
		runShift(w, newSystemShipped())
	case "final":
		runFinal(w)
	case "sblist":
		runSBList(w)
	case "oppaudit":
		runOppAudit(w)
	case "botprobe":
		runBotProbe(w)
	case "hubs":
		runHubs(w)
	case "oppdist":
		runOppDist(w)
	case "flagged":
		runFlagged(w, args[0])
	case "release":
		runRelease(w)
	case "calibrate":
		runCalibrate(w, args[1], args[2:]...)
	case "sweep":
		runSweep(w, args[1], args[2])
	case "explain":
		runExplain(w, newSystemShipped())
	default:
		runExperiment(name, w, args[1:])
	}
}

func census(w *world) {
	type key struct{ class, split string }
	accs, games := map[key]int{}, map[key]int{}
	ge := map[string]map[int]int{}
	for _, a := range w.accounts {
		k := key{a.class, splitOf(a.fold)}
		accs[k]++
		games[k] += len(a.games)
		if ge[a.class] == nil {
			ge[a.class] = map[int]int{}
		}
		for _, n := range []int{1, 3, 5, 10, 20} {
			if len(a.games) >= n {
				ge[a.class][n]++
			}
		}
	}
	for _, c := range []string{"catalog", "otherpro", "stranger", "sb"} {
		fmt.Printf("%-9s", c)
		for _, sp := range []string{"train", "cal", "test"} {
			fmt.Printf("  %s: %5d accts %6d games", sp, accs[key{c, sp}], games[key{c, sp}])
		}
		fmt.Printf("  | accts with >=1/3/5/10/20 games: %d/%d/%d/%d/%d\n", ge[c][1], ge[c][3], ge[c][5], ge[c][10], ge[c][20])
	}
	cat := map[string]int{}
	for _, a := range w.accounts {
		if a.class == "catalog" {
			cat[a.label] += len(a.games)
		}
	}
	fmt.Printf("catalog identities with held-out games: %d of %d\n", len(cat), len(w.catalog))
	bands := map[string]int{}
	inTrain := 0
	for _, a := range w.accounts {
		if a.class == "stranger" && len(a.games) >= 3 {
			bands[mmrBand(a.maxMMR)]++
			if a.inTrain {
				inTrain++
			}
		}
	}
	fmt.Printf("strangers with >=3 games by max MMR: %v; of them in the training corpus: %d\n", bands, inTrain)
}
