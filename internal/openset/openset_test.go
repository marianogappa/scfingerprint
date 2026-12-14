package openset

import (
	"math"
	"testing"
)

func TestTailRate(t *testing.T) {
	var scores []float64
	for i := 0; i < 1000; i++ {
		scores = append(scores, float64(i)/1000)
	}
	tl := NewTail(scores, 0.1, 10)
	if len(tl.Top) != 100 || tl.N != 1000 {
		t.Fatalf("kept %d of %d", len(tl.Top), tl.N)
	}
	cases := []struct {
		score, want float64
	}{
		{2, 1.0 / 1001},
		{0.999, 2.0 / 1001},
		{0.95, 51.0 / 1001},
		{0.5, 1},
	}
	for _, c := range cases {
		if got := tl.Rate(c.score); math.Abs(got-c.want) > 1e-12 {
			t.Errorf("Rate(%v) = %v, want %v", c.score, got, c.want)
		}
	}
}

func TestEmbeddedTablesAreMeasured(t *testing.T) {
	for name, load := range map[string]func() (*Table, error){"modern": Modern, "archive": Archive} {
		tb, err := load()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, k := range BucketKeys {
			b := tb.Buckets[k]
			if b.Search.N < 1000 || b.Pair.N < 1000 {
				t.Errorf("%s bucket %s: only %d search and %d pair samples", name, k, b.Search.N, b.Pair.N)
			}
		}
		if len(tb.Catalog) == 0 || tb.ModelTag == "" {
			t.Errorf("%s: table does not say what it was calibrated for", name)
		}
	}
}

func TestComparisonSearchRateGrowsWithCatalog(t *testing.T) {
	tb, err := Modern()
	if err != nil {
		t.Fatal(err)
	}
	cos := tb.Bucket(3).Comparison.Top[0]
	if tb.ComparisonSearchRate(cos, 3, 200) <= tb.ComparisonSearchRate(cos, 3, 10) {
		t.Fatal("a larger catalog must report a larger search rate")
	}
}
