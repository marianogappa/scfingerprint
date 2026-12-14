package botdetect

import (
	"path/filepath"
	"testing"

	"github.com/icza/screp/rep"
	"github.com/icza/screp/repparser"
)

func parse(t *testing.T, path string) *rep.Replay {
	t.Helper()
	r, err := repparser.ParseFileConfig(path, repparser.Config{Commands: true})
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return r
}

func playerID(t *testing.T, r *rep.Replay, name string) byte {
	t.Helper()
	for _, p := range r.Header.Players {
		if p.Name == name {
			return p.ID
		}
	}
	t.Fatalf("no player %q", name)
	return 0
}

// The fixtures are cwal.gg ladder games whose bot side cwal flags as a bot.
func TestDetectFlagsBots(t *testing.T) {
	cases := []struct {
		file, player string
		want         Signal
	}{
		{"all_signals_ComfyUI.rep", "ComfyUI", SignalSameFrame | SignalSelectOrderBursts | SignalFarJumps | SignalSustainedAPM},
		{"no_bursts_bcmzcvnmzxczmcv.rep", "bcmzcvnmzxczmcv", SignalSameFrame | SignalFarJumps},
		{"bursts_only_karinaangang.rep", "karinaangang", SignalSelectOrderBursts},
	}
	for _, c := range cases {
		t.Run(c.player, func(t *testing.T) {
			r := parse(t, filepath.Join("testdata", "bots", c.file))
			got := Detect(r.Commands.Cmds, int32(r.Header.Frames))
			if s := got[playerID(t, r, c.player)]; s != c.want {
				t.Fatalf("signals = %04b, want %04b", s, c.want)
			}
		})
	}
}

func TestDetectFlagsNoHumanFixture(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "features", "testdata", "*.rep"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no human fixtures: %v", err)
	}
	for _, f := range files {
		r := parse(t, f)
		for id, s := range Detect(r.Commands.Cmds, int32(r.Header.Frames)) {
			t.Errorf("%s: player %d flagged as bot (%04b)", f, id, s)
		}
	}
}
