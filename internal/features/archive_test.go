package features

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/icza/screp/repparser"
)

func TestIsArchiveTiming(t *testing.T) {
	cases := []struct {
		name       string
		human, odd int
		want       bool
	}{
		{"remastered: half the commands on odd frames", 10000, 5000, false},
		{"pre-remastered: no odd frames", 10000, 0, true},
		{"pre-remastered with a stray odd frame", 10000, 90, true},
		{"too few commands to tell", 200, 0, false},
	}
	for _, c := range cases {
		if got := IsArchiveTiming(c.human, c.odd); got != c.want {
			t.Errorf("%s: IsArchiveTiming(%d, %d) = %v, want %v", c.name, c.human, c.odd, got, c.want)
		}
	}
}

func TestExtractArchive(t *testing.T) {
	path := filepath.Join("testdata", fixtureReplays[1])
	r, err := repparser.ParseFileConfig(path, repparser.Config{Commands: true})
	if err != nil {
		t.Fatal(err)
	}
	modern, err := Extract(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, pf := range modern {
		if pf.Archive {
			t.Errorf("%s: a Remastered replay was detected as archive", pf.Name)
		}
		if slices.Equal(pf.Vector, pf.ArchiveVector) {
			t.Errorf("%s: rounding frames to even should change a Remastered replay's vector", pf.Name)
		}
	}

	for _, cmd := range r.Commands.Cmds {
		cmd.BaseCmd().Frame &^= 1
	}
	old, err := Extract(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, pf := range old {
		if !pf.Archive {
			t.Errorf("%s: an even-frames-only replay was not detected as archive", pf.Name)
		}
		if !slices.Equal(pf.Vector, pf.ArchiveVector) {
			t.Errorf("%s: an even-frames-only replay's archive vector should equal its vector", pf.Name)
		}
	}
}
