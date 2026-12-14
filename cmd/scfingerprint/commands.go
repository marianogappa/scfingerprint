package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"

	"github.com/icza/screp/repparser"
	scfingerprint "github.com/marianogappa/scfingerprint"
	"github.com/marianogappa/scfingerprint/internal/dataset"
	"github.com/marianogappa/scfingerprint/internal/fingerprint"
	"github.com/marianogappa/scfingerprint/internal/hygiene"
	"github.com/marianogappa/scfingerprint/internal/scoring"
	"github.com/marianogappa/scfingerprint/internal/verdict"
)

const syntheticBanner = `
╔══════════════════════════════════════════════════════════════════╗
║  WARNING: model trained on SYNTHETIC data; scores are not       ║
║  meaningful. See docs/METHODOLOGY.md for details.               ║
╚══════════════════════════════════════════════════════════════════╝
`

// warnIfSynthetic prints the banner (suppressed below the default verbosity;
// the JSON carries model_is_synthetic regardless) and enforces --strict.
func warnIfSynthetic(isSynthetic, strict bool, verbosity int) int {
	if !isSynthetic {
		return -1
	}
	if verbosity >= 0 {
		fmt.Fprint(os.Stderr, syntheticBanner)
	}
	if strict {
		fmt.Fprintln(os.Stderr, "error: --strict is set and the model is synthetic; refusing to continue")
		return exitError
	}
	return -1
}

// parseAll parses flags interleaved with positional arguments (Go's flag
// package stops at the first positional), returning the positionals.
func parseAll(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return positional, nil
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
}

func cmdMatch(args []string) int {
	fs := flag.NewFlagSet("match", flag.ContinueOnError)
	dir := fs.String("dir", "", "directory of replays for multi-game evidence")
	name := fs.String("name", "", "select the player by name")
	playerID := fs.Int("player", -1, "select the player by slot ID")
	minZ := fs.Float64("min-z", 2.0, "minimum calibrated z-score to report")
	minConfidence := fs.String("min-confidence", dataset.ConfidenceHigh, "minimum dataset confidence tier (confirmed/high/candidate)")
	strict := fs.Bool("strict", false, "exit with error if the model is synthetic")
	noRegistry := fs.Bool("no-registry", false, "do not cross-check account names against the built-in identity map")
	var out outputOpts
	addOutputFlags(fs, &out, true)
	positional, err := parseAll(fs, args)
	if err != nil {
		return exitError
	}
	bar, err := parseMinVerdict(out.minVerdict)
	if err != nil {
		return fail(err)
	}
	verb := out.verbosity()
	pal := newPalette(colorEnabled(out.noColor))

	lib, err := scfingerprint.BuiltinDataset(*minConfidence)
	if err != nil {
		return fail(err)
	}
	if code := warnIfSynthetic(lib.ModelIsSynthetic(), *strict, verb); code >= 0 {
		return code
	}

	// The identity map is a second, independent opinion on who each account
	// name belongs to. It is reported next to the verdict and never folded
	// into it, so the fingerprint's call is identical either way.
	var matchOpts []scfingerprint.Option
	if !*noRegistry {
		reg, err := scfingerprint.BuiltinRegistry()
		if err != nil {
			return fail(err)
		}
		matchOpts = append(matchOpts, scfingerprint.WithRegistry(reg))
	}
	if lib.Len() == 0 {
		return fail(fmt.Errorf("built-in dataset is empty at confidence tier %q", *minConfidence))
	}
	libs := &eraLibs{modern: lib, minConfidence: *minConfidence}

	paths, err := collectReplays(*dir, positional)
	if err != nil {
		return fail(err)
	}
	obs, err := extractAll(paths)
	if err != nil {
		return fail(err)
	}

	var reports []playerReport

	if *dir != "" || *name != "" || *playerID >= 0 {
		// One identity across many games.
		sel, err := selectObs(obs, *name, *playerID)
		if err != nil {
			return fail(err)
		}
		archive := anyArchive(sel)
		games := make([]scfingerprint.PlayerGame, len(sel))
		files := make([]string, len(sel))
		for i, o := range sel {
			games[i] = scfingerprint.PlayerGame{Vector: o.vector(archive), Race: o.pf.Race, Toon: o.pf.Name, Bot: o.pf.Bot}
			files[i] = o.file
		}
		db, err := libs.forEra(archive)
		if err != nil {
			return fail(err)
		}
		results, err := scfingerprint.MatchMany(games, db, append(matchOpts, scfingerprint.WithMinZ(*minZ))...)
		v, err := matchVerdict(results, err, *minZ)
		if err != nil {
			return fail(err)
		}
		label := *name
		if label == "" {
			label = sel[0].pf.Name
		}
		r := playerReport{Player: label, Games: len(sel), Verdict: v, Matches: results, Archive: archive}
		r.setFiles(files)
		reports = append(reports, r)
	} else {
		// Every player of one replay, one game each.
		for _, o := range obs {
			archive := o.pf.Archive
			db, err := libs.forEra(archive)
			if err != nil {
				return fail(err)
			}
			results, err := scfingerprint.MatchMany(
				[]scfingerprint.PlayerGame{{Vector: o.vector(archive), Race: o.pf.Race, Toon: o.pf.Name, Bot: o.pf.Bot}},
				db, append(matchOpts, scfingerprint.WithMinZ(*minZ))...)
			v, err := matchVerdict(results, err, *minZ)
			if err != nil {
				return fail(err)
			}
			r := playerReport{Player: o.pf.Name, Games: 1, Verdict: v, Matches: results, Archive: archive}
			r.setFiles([]string{o.file})
			reports = append(reports, r)
		}
	}

	for _, r := range reports {
		renderMatchReport(os.Stderr, pal, verb, bar, r)
	}
	if verb >= 2 {
		renderRunMeta(os.Stderr, pal, fmt.Sprintf("catalog size: %d (min confidence: %s)", lib.Len(), *minConfidence))
		fmt.Fprintln(os.Stderr)
	}
	if verb >= 0 {
		renderScale(os.Stderr, pal)
		renderHints(os.Stderr, pal, "the full candidate table", true)
	}

	if stdoutWantsJSON(out.jsonForce || out.jsonl) {
		if out.jsonl {
			printJSONLines(reports)
		} else {
			printJSON(reports)
		}
	}

	for _, r := range reports {
		if verdictRank[r.Verdict] >= verdictRank[bar] {
			return exitOK
		}
	}
	return exitNoMatch
}

// eraLibs hands out the catalog for a probe's era, loading the archive one
// only when a pre-Remastered game shows up.
type eraLibs struct {
	modern, archive *scfingerprint.Dataset
	minConfidence   string
}

func (l *eraLibs) forEra(archive bool) (*scfingerprint.Dataset, error) {
	if !archive {
		return l.modern, nil
	}
	if l.archive == nil {
		db, err := scfingerprint.BuiltinArchiveDataset(l.minConfidence)
		if err != nil {
			return nil, err
		}
		l.archive = db
	}
	return l.archive, nil
}

func reportVerdict(matches []scfingerprint.MatchResult, minZ float64) string {
	return verdict.Match(matches, minZ)
}

// matchVerdict turns a refused bot into its own verdict rather than an error,
// so one bot in a replay does not stop the other players being matched.
func matchVerdict(matches []scfingerprint.MatchResult, err error, minZ float64) (string, error) {
	if errors.Is(err, scfingerprint.ErrBotPlayer) {
		return verdictBot, nil
	}
	if err != nil {
		return "", err
	}
	return reportVerdict(matches, minZ), nil
}

func cmdSame(args []string) int {
	fs := flag.NewFlagSet("same", flag.ContinueOnError)
	a := fs.String("a", "", "directory or .rep file for side A")
	b := fs.String("b", "", "directory or .rep file for side B")
	nameA := fs.String("name-a", "", "select side A's player by name")
	nameB := fs.String("name-b", "", "select side B's player by name")
	strict := fs.Bool("strict", false, "exit with error if the model is synthetic")
	var out outputOpts
	addOutputFlags(fs, &out, false)
	if err := fs.Parse(args); err != nil {
		return exitError
	}
	if *a == "" || *b == "" {
		return fail(fmt.Errorf("both --a and --b are required"))
	}
	bar, err := parseMinVerdict(out.minVerdict)
	if err != nil {
		return fail(err)
	}
	verb := out.verbosity()
	pal := newPalette(colorEnabled(out.noColor))

	scorer, err := scoring.NewFromEmbedded()
	if err != nil {
		return fail(err)
	}
	if code := warnIfSynthetic(scorer.IsSynthetic(), *strict, verb); code >= 0 {
		return code
	}

	sideObs := func(path, name string) ([]gameObs, error) {
		dir, files := "", []string(nil)
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			dir = path
		} else {
			files = []string{path}
		}
		paths, err := collectReplays(dir, files)
		if err != nil {
			return nil, err
		}
		obs, err := extractAll(paths)
		if err != nil {
			return nil, err
		}
		return selectObs(obs, name, -1)
	}

	obsA, err := sideObs(*a, *nameA)
	if err != nil {
		return fail(fmt.Errorf("side A: %w", err))
	}
	obsB, err := sideObs(*b, *nameB)
	if err != nil {
		return fail(fmt.Errorf("side B: %w", err))
	}
	archive := anyArchive(obsA) || anyArchive(obsB)
	toGames := func(sel []gameObs) []scfingerprint.PlayerGame {
		games := make([]scfingerprint.PlayerGame, len(sel))
		for i, o := range sel {
			games[i] = scfingerprint.PlayerGame{Vector: o.vector(archive), Race: o.pf.Race, Toon: o.pf.Name, Bot: o.pf.Bot}
		}
		return games
	}
	var sameOpts []scfingerprint.Option
	if archive {
		sameOpts = append(sameOpts, scfingerprint.WithArchiveModel())
	}

	v, err := scfingerprint.Same(toGames(obsA), toGames(obsB), sameOpts...)
	if err != nil {
		return fail(err)
	}
	report := sameReport{Tier: sameVerdict(v.FPR, v.EvidenceN), Verdict: v, Archive: archive}

	renderSameReport(os.Stderr, pal, verb, bar, report)
	if verb >= 0 {
		renderScale(os.Stderr, pal)
		renderHints(os.Stderr, pal, "the raw scores and operating points", false)
	}
	if stdoutWantsJSON(out.jsonForce) {
		printJSON(report)
	}

	if verdictRank[report.Tier] >= verdictRank[bar] {
		return exitOK
	}
	return exitNoMatch
}

func cmdEnroll(args []string) int {
	fs := flag.NewFlagSet("enroll", flag.ContinueOnError)
	label := fs.String("label", "", "identity label for the fingerprint (required)")
	dir := fs.String("dir", "", "directory of replays")
	name := fs.String("name", "", "select the player by name (defaults to --label)")
	out := fs.String("o", "", "output file (default: <label>.fingerprint.json)")
	skipGate := fs.Bool("skip-gate", false, "skip the self-consistency gate (not recommended)")
	strict := fs.Bool("strict", false, "exit with error if the model is synthetic")
	positional, err := parseAll(fs, args)
	if err != nil {
		return exitError
	}
	if *label == "" {
		return fail(fmt.Errorf("--label is required"))
	}

	enrollScorer, err := scoring.NewFromEmbedded()
	if err != nil {
		return fail(err)
	}
	if code := warnIfSynthetic(enrollScorer.IsSynthetic(), *strict, 0); code >= 0 {
		return code
	}

	paths, err := collectReplays(*dir, positional)
	if err != nil {
		return fail(err)
	}
	obs, err := extractAll(paths)
	if err != nil {
		return fail(err)
	}
	selName := *name
	if selName == "" {
		selName = *label
	}
	sel, err := selectObs(obs, selName, -1)
	if err != nil {
		// Fall back: label may not equal any in-game name; require explicit --name.
		return fail(fmt.Errorf("%w (use --name to select the in-game player name)", err))
	}

	games := make([]scfingerprint.PlayerGame, len(sel))
	for i, o := range sel {
		games[i] = scfingerprint.PlayerGame{Vector: o.pf.Vector, Race: o.pf.Race, Bot: o.pf.Bot}
	}
	fp, err := scfingerprint.Enroll(games, scfingerprint.Meta{Label: *label})
	if err != nil {
		return fail(err)
	}

	if !*skipGate {
		score, err := fp.SelfConsistencyGate()
		if err != nil {
			return fail(fmt.Errorf("%w (re-check the games belong to one person, or pass --skip-gate)", err))
		}
		fmt.Fprintf(os.Stderr, "self-consistency: %.3f (pass)\n", score)
	}

	blob, err := fp.MarshalString()
	if err != nil {
		return fail(err)
	}
	outPath := *out
	if outPath == "" {
		outPath = *label + ".fingerprint.json"
	}
	if err := os.WriteFile(outPath, []byte(blob+"\n"), 0o644); err != nil {
		return fail(err)
	}
	fmt.Fprintf(os.Stderr, "wrote %s (%d games)\n", outPath, fp.N())
	return exitOK
}

func cmdExtract(args []string) int {
	fs := flag.NewFlagSet("extract", flag.ContinueOnError)
	asJSON := fs.Bool("json", true, "machine-readable output (always on for extract)")
	positional, err := parseAll(fs, args)
	if err != nil {
		return exitError
	}
	_ = asJSON
	paths, err := collectReplays("", positional)
	if err != nil {
		return fail(err)
	}
	type extracted struct {
		File    string                       `json:"file"`
		Players []scfingerprint.PlayerVector `json:"players"`
	}
	var out []extracted
	for _, path := range paths {
		r, err := repparser.ParseFileConfig(path, repparser.Config{Commands: true})
		if err != nil {
			return fail(err)
		}
		pvs, err := scfingerprint.Extract(r)
		if err != nil {
			return fail(err)
		}
		out = append(out, extracted{File: path, Players: pvs})
	}
	data, _ := json.MarshalIndent(out, "", " ")
	fmt.Println(string(data))
	return exitOK
}

func cmdDatasetVerify(args []string) int {
	fs := flag.NewFlagSet("dataset verify", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "emit JSON on stdout even when it is a terminal")
	replayMeta := fs.String("replay-metadata", "", "corpus/replays.jsonl, to also check which Battle.net account each enrolment's replays came from")
	if err := fs.Parse(args); err != nil {
		return exitError
	}

	db, err := dataset.NewDefaultDataset(nil, dataset.ConfidenceCandidate)
	if err != nil {
		return fail(err)
	}
	var fps []*fingerprint.Fingerprint
	fps = append(fps, db.Fingerprints()...)

	findings, err := hygiene.VerifyCatalog(fps, db.Scorer(), hygiene.DefaultThresholds())
	if err != nil {
		return fail(err)
	}

	// Account-level gates, which the behavioural ones cannot see: one
	// account enrolled twice looks perfectly self-consistent, because it is.
	accountEvidence, err := collectAccountEvidence(db.Identities(), *replayMeta)
	if err != nil {
		return fail(err)
	}
	findings = append(findings, hygiene.VerifyAccounts(accountEvidence)...)

	blocking := 0
	for _, f := range findings {
		if f.Blocking() {
			blocking++
		}
	}

	fmt.Fprintf(os.Stderr, "verified %d identities\n", db.Len())
	if blocking == 0 {
		fmt.Fprintln(os.Stderr, "catalog is clean")
	}
	for _, f := range findings {
		score := ""
		if !math.IsNaN(f.Score) && f.Score != 0 {
			score = fmt.Sprintf(" (%.3f)", f.Score)
		}
		fmt.Fprintf(os.Stderr, "FINDING [%s] %v%s: %s\n", f.Kind, f.Labels, score, f.Message)
	}
	if stdoutWantsJSON(*asJSON) {
		if findings == nil {
			findings = []hygiene.Finding{}
		}
		printJSON(findings)
	}
	if blocking > 0 {
		return exitNoMatch
	}
	return exitOK
}
