// Package openset calibrates scores against players who are not in the
// catalog. A score only means something next to how often a stranger reaches
// it, so every rate this package reports is measured on non-catalog ladder
// accounts (bots excluded), never inferred from catalog players scoring
// against each other.
package openset

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"sort"
)

// Tail is the upper end of a score distribution: N scores were measured and
// Top holds the highest of them, descending. Rates are only reported inside
// the stored tail; below it a score is too common to quote a rate for.
type Tail struct {
	N   int       `json:"n"`
	Top []float64 `json:"top"`
}

// Rate is the share of measured strangers scoring at least score, as
// (k+1)/(N+1) so that a score above every stranger still reports a rate
// rather than zero. It returns 1 when score is below the stored tail.
func (t Tail) Rate(score float64) float64 {
	if t.N == 0 || len(t.Top) == 0 || score < t.Top[len(t.Top)-1] {
		return 1
	}
	k := sort.Search(len(t.Top), func(i int) bool { return t.Top[i] < score })
	return float64(k+1) / float64(t.N+1)
}

// NewTail keeps the top fraction of scores (at least minKeep of them).
func NewTail(scores []float64, fraction float64, minKeep int) Tail {
	s := append([]float64(nil), scores...)
	sort.Sort(sort.Reverse(sort.Float64Slice(s)))
	keep := int(math.Ceil(fraction * float64(len(s))))
	if keep < minKeep {
		keep = minKeep
	}
	if keep > len(s) {
		keep = len(s)
	}
	for i := range s[:keep] {
		s[i] = math.Round(s[i]*1e5) / 1e5
	}
	return Tail{N: len(s), Top: s[:keep]}
}

// Bucket is the calibration for one evidence count.
type Bucket struct {
	// Search: each stranger probe's best cosine over the whole catalog.
	Search Tail `json:"search"`
	// Comparison: a stranger probe's cosine against one catalog entry.
	Comparison Tail `json:"comparison"`
	// Pair: a stranger probe's cosine against another stranger's fingerprint.
	Pair Tail `json:"pair"`
	// Mean and Std of Comparison, so a cosine can be expressed as a z.
	Mean float64 `json:"mean"`
	Std  float64 `json:"std"`
	// PairMean and PairStd do the same for Pair.
	PairMean float64 `json:"pair_mean"`
	PairStd  float64 `json:"pair_std"`
}

// Table is the calibration for one model and catalog.
type Table struct {
	ModelTag string            `json:"model_tag"`
	Catalog  []string          `json:"catalog"`
	Source   string            `json:"source"`
	Buckets  map[string]Bucket `json:"buckets"`
}

// BucketKeys are the evidence buckets, matching the scorer's.
var BucketKeys = []string{"1", "2", "3", "5", "8+"}

// BucketSizes are the probe sizes each bucket is measured at.
var BucketSizes = map[string]int{"1": 1, "2": 2, "3": 3, "5": 5, "8+": 8}

// BucketFor maps an evidence count to its bucket: the nearest lower one.
func BucketFor(n int) string {
	switch {
	case n <= 1:
		return "1"
	case n == 2:
		return "2"
	case n < 5:
		return "3"
	case n < 8:
		return "5"
	}
	return "8+"
}

// Bucket returns the calibration for n games.
func (t *Table) Bucket(n int) Bucket { return t.Buckets[BucketFor(n)] }

// SearchRate is how often a stranger's best match in the calibrated catalog
// scores at least cos, with n games of evidence. Only valid when searching
// exactly the catalog the table was built on; see ComparisonSearchRate.
func (t *Table) SearchRate(cos float64, n int) float64 { return t.Bucket(n).Search.Rate(cos) }

// ComparisonSearchRate is the family-wise rate for a catalog of size other
// than the calibrated one: a measured per-comparison stranger rate, Šidák
// corrected for catalogSize entries.
func (t *Table) ComparisonSearchRate(cos float64, n, catalogSize int) float64 {
	p := t.Bucket(n).Comparison.Rate(cos)
	if p >= 1 {
		return 1
	}
	if catalogSize <= 1 {
		return p
	}
	return 1 - math.Pow(1-p, float64(catalogSize))
}

// PairRate is how often two different strangers, the smaller side holding n
// games, score at least cos.
func (t *Table) PairRate(cos float64, n int) float64 { return t.Bucket(n).Pair.Rate(cos) }

// Z expresses a catalog-comparison cosine in standard deviations above a
// typical stranger's.
func (t *Table) Z(cos float64, n int) float64 {
	b := t.Bucket(n)
	return (cos - b.Mean) / math.Max(b.Std, 1e-12)
}

// PairZ is Z for a stranger-vs-stranger comparison.
func (t *Table) PairZ(cos float64, n int) float64 {
	b := t.Bucket(n)
	return (cos - b.PairMean) / math.Max(b.PairStd, 1e-12)
}

// MatchesCatalog reports whether labels is exactly the calibrated catalog.
func (t *Table) MatchesCatalog(labels []string) bool {
	if len(labels) != len(t.Catalog) {
		return false
	}
	a := append([]string(nil), labels...)
	sort.Strings(a)
	for i := range a {
		if a[i] != t.Catalog[i] {
			return false
		}
	}
	return true
}

// Validate checks every bucket is present and measured.
func (t *Table) Validate() error {
	for _, k := range BucketKeys {
		b, ok := t.Buckets[k]
		if !ok || b.Search.N == 0 || b.Comparison.N == 0 || b.Pair.N == 0 || b.Std <= 0 || b.PairStd <= 0 {
			return fmt.Errorf("openset: bucket %s missing or unmeasured", k)
		}
	}
	return nil
}

//go:embed modern.json
var modernJSON []byte

//go:embed archive.json
var archiveJSON []byte

// Modern is the calibration for the modern model and catalog.
func Modern() (*Table, error) { return parse(modernJSON) }

// Archive is the calibration for the archive model and catalog.
func Archive() (*Table, error) { return parse(archiveJSON) }

func parse(b []byte) (*Table, error) {
	var t Table
	if err := json.Unmarshal(b, &t); err != nil {
		return nil, fmt.Errorf("openset: %w", err)
	}
	if err := t.Validate(); err != nil {
		return nil, err
	}
	return &t, nil
}
