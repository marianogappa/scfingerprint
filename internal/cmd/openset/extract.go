package main

import (
	"bufio"
	"encoding/gob"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/marianogappa/scfingerprint/internal/features"
)

type Row struct {
	MatchID   string
	Source    string
	Key       string
	Aurora    int64
	Toon      string
	BattleTag string
	Name      string
	Race      string
	MMR       int
	ProName   string
	TS        int64
	DurMin    float64
	Vector    []float32
	Archive   []float32
	Bot       bool
}

type side struct {
	aurora    int64
	toon      string
	battleTag string
	race      string
	mmr       int
	proName   string
}

type replayJob struct {
	matchID string
	source  string
	path    string
	ts      int64
	sides   map[int64]side
}

type manifestRow struct {
	MatchID      string  `json:"matchId"`
	File         string  `json:"file"`
	Timestamp    int64   `json:"timestamp"`
	AuroraID     int64   `json:"auroraId"`
	Toon         string  `json:"toon"`
	BattleTag    string  `json:"battleTag"`
	Race         string  `json:"race"`
	MMR          int     `json:"mmr"`
	ProName      *string `json:"proName"`
	OppAuroraID  int64   `json:"oppAuroraId"`
	OppToon      string  `json:"oppToon"`
	OppBattleTag string  `json:"oppBattleTag"`
	OppRace      string  `json:"oppRace"`
	OppMMR       int     `json:"oppMmr"`
	OppProName   *string `json:"oppProName"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func mergeSide(m map[int64]side, s side) {
	if s.aurora == 0 {
		return
	}
	old, ok := m[s.aurora]
	if !ok {
		m[s.aurora] = s
		return
	}
	if old.toon == "" {
		old.toon = s.toon
	}
	if old.mmr == 0 {
		old.mmr = s.mmr
	}
	if old.proName == "" {
		old.proName = s.proName
	}
	if old.battleTag == "" {
		old.battleTag = s.battleTag
	}
	m[s.aurora] = old
}

func loadManifests(sources []string, jobs map[string]*replayJob) {
	for _, spec := range sources {
		parts := strings.SplitN(spec, "=", 2)
		name, manifest := parts[0], parts[1]
		base := filepath.Dir(manifest)
		f, err := os.Open(manifest)
		if err != nil {
			log.Fatal(err)
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<24)
		n := 0
		for sc.Scan() {
			var r manifestRow
			if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
				continue
			}
			j, ok := jobs[r.MatchID]
			if !ok {
				p := filepath.Join(base, r.File)
				if _, err := os.Stat(p); err != nil {
					continue
				}
				j = &replayJob{matchID: r.MatchID, source: name, path: p, ts: r.Timestamp, sides: map[int64]side{}}
				jobs[r.MatchID] = j
			}
			mergeSide(j.sides, side{r.AuroraID, r.Toon, r.BattleTag, r.Race, r.MMR, str(r.ProName)})
			mergeSide(j.sides, side{r.OppAuroraID, r.OppToon, r.OppBattleTag, r.OppRace, r.OppMMR, str(r.OppProName)})
			n++
		}
		_ = f.Close()
		log.Printf("%s: %d manifest rows, %d unique replays so far", name, n, len(jobs))
	}
}

func raceLetter(r string) string {
	if r == "" {
		return ""
	}
	return strings.ToUpper(r[:1])
}

func resolve(j *replayJob, pfs []features.PlayerFeatures) map[int64]features.PlayerFeatures {
	out := map[int64]features.PlayerFeatures{}
	used := map[byte]bool{}
	var pending []side
	for _, s := range j.sides {
		found := false
		for _, pf := range pfs {
			if s.toon != "" && pf.Name == s.toon && !used[pf.PlayerID] {
				out[s.aurora], used[pf.PlayerID], found = pf, true, true
				break
			}
		}
		if !found {
			pending = append(pending, s)
		}
	}
	for _, s := range pending {
		var cands []features.PlayerFeatures
		for _, pf := range pfs {
			if !used[pf.PlayerID] && raceLetter(pf.Race) == raceLetter(s.race) {
				cands = append(cands, pf)
			}
		}
		if len(cands) == 1 {
			out[s.aurora], used[cands[0].PlayerID] = cands[0], true
		}
	}
	return out
}

func toF32(v []float64) []float32 {
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = float32(x)
	}
	return out
}

func runExtract(out string, sources []string, sbDirs []string) {
	jobs := map[string]*replayJob{}
	loadManifests(sources, jobs)
	var list []*replayJob
	for _, j := range jobs {
		list = append(list, j)
	}
	for _, d := range sbDirs {
		files, _ := filepath.Glob(filepath.Join(d, "*.rep"))
		for _, f := range files {
			id := "SB:" + filepath.Base(f)
			if _, ok := jobs[id]; ok {
				continue
			}
			jobs[id] = &replayJob{matchID: id, source: "sb", path: f}
			list = append(list, jobs[id])
		}
	}
	sort.Slice(list, func(a, b int) bool { return list[a].matchID < list[b].matchID })
	log.Printf("extracting %d replays", len(list))

	var mu sync.Mutex
	var rows []Row
	sem := make(chan struct{}, runtime.NumCPU())
	var wg sync.WaitGroup
	var done, failed, unresolved int
	for _, j := range list {
		wg.Add(1)
		sem <- struct{}{}
		go func(j *replayJob) {
			defer wg.Done()
			defer func() { <-sem }()
			pfs, err := features.ExtractFile(j.path)
			var local []Row
			if err == nil && len(pfs) == 2 {
				dur := float64(pfs[0].Frames) / 1428.6
				if j.source == "sb" {
					for _, pf := range pfs {
						local = append(local, Row{MatchID: j.matchID, Source: "sb", Key: "sb:" + strings.ToLower(pf.Name), Name: pf.Name, Race: raceLetter(pf.Race), DurMin: dur, Vector: toF32(pf.Vector), Archive: toF32(pf.ArchiveVector), Bot: pf.Bot})
					}
				} else {
					res := resolve(j, pfs)
					for a, pf := range res {
						s := j.sides[a]
						local = append(local, Row{MatchID: j.matchID, Source: j.source, Key: "bn:" + itoa(a), Aurora: a, Toon: s.toon, BattleTag: s.battleTag, Name: pf.Name, Race: raceLetter(pf.Race), MMR: s.mmr, ProName: s.proName, TS: j.ts, DurMin: dur, Vector: toF32(pf.Vector), Archive: toF32(pf.ArchiveVector), Bot: pf.Bot})
					}
				}
			}
			mu.Lock()
			done++
			if err != nil || len(pfs) != 2 {
				failed++
			} else if j.source != "sb" && len(local) < 2 {
				unresolved++
			}
			rows = append(rows, local...)
			if done%2000 == 0 {
				log.Printf("%d/%d replays, %d rows", done, len(list), len(rows))
			}
			mu.Unlock()
		}(j)
	}
	wg.Wait()
	sort.Slice(rows, func(a, b int) bool {
		if rows[a].MatchID != rows[b].MatchID {
			return rows[a].MatchID < rows[b].MatchID
		}
		return rows[a].Key < rows[b].Key
	})
	log.Printf("%d rows; %d replays not 1v1/failed; %d with an unresolved side", len(rows), failed, unresolved)
	f, err := os.Create(out)
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	w := bufio.NewWriter(f)
	if err := gob.NewEncoder(w).Encode(rows); err != nil {
		log.Fatal(err)
	}
	must(w.Flush())
}
