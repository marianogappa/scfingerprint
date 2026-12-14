# Methodology and honest limitations

scfingerprint identifies StarCraft: Brood War players by **how** they play,
not what they're named. This document explains how it works, what the numbers
mean, what it has demonstrably done, and — just as importantly — what it
cannot do. Trust in a tool like this is earned through transparency, so we
prefer under-claiming to over-claiming; if anything here reads as an
over-claim, [file an issue](../../../issues).

## How it works

### What a fingerprint measures

Every command a player issues in a replay is timestamped. From one player's
command stream, we extract a **360-dimensional feature vector** of behavioral
rates and timings — never map, position, or strategy content:

- **Hotkey habits**: which control groups (0–9) the player assigns and
  selects, how often, the ratio of selects to assigns, double-tap rates, and
  which groups they bind in their first five assignments of a game (early-game
  muscle memory).
- **Command loops**: a 10×10 matrix of "what command class follows what" —
  e.g. some players cycle select → hotkey → right-click in a tight loop,
  others interleave production checks. Also transitions between hotkey groups
  (does 1 → 2 → 3 or 1 → 1 → 2 dominate?).
- **Rhythm**: the distribution of gaps between consecutive commands — median,
  percentiles, a fine histogram, the modal gap, burst-run lengths, and gap
  medians conditioned on which command pair is being executed.
- **Micro-timings**: how long after assigning a hotkey the player first
  selects it; the gap inside a double-tap; selection sizes; how far apart
  consecutive positioned commands land.
- **Tempo**: APM, effective APM, redundancy, APM by game phase.

Example: two Zerg players can build the same units on the same map with the
same build order and still differ completely here — one binds hatcheries on
4/5/6 and army on 1/2 with a 190ms double-tap gap; the other binds army on
1/2/3, checks production by clicking, and has a distinctive 3-command burst
cadence. Those habits are muscle memory: they survive name changes, account
switches, and usually even race switches.

### How two players are compared

1. **Standardize** each feature using means/stds from a training corpus.
2. **Select** the 150 most identity-discriminative features (F-ratio:
   between-player variance over within-player variance).
3. **Whiten** with the within-player covariance (shrinkage-regularized), so
   that correlated habits don't double-count and every direction of remaining
   variation is equally informative.
4. **Cosine similarity** between the whitened vectors. A player's
   *fingerprint* is the mean of their whitened per-game vectors.
5. **Bots are refused first.** Each game runs through the same bot detector
   screpdb uses (`internal/botdetect`: same-frame command share, select→order
   bursts, far coordinate jumps, sustained APM above 900). Bot games are left
   out, and a player at least half of whose games are a bot's is refused with
   `ErrBotPlayer`. On the open-set corpus it flagged 134 ladder accounts, and
   no pro account.
6. **Calibrate against strangers, not against pros.** The cosine is compared
   with how thousands of non-catalog ladder accounts score, per evidence
   bucket (1, 2, 3, 5, 8+ games). The tables live in `internal/openset`,
   built by `go run ./internal/cmd/openset calibrate`.

Earlier versions cohort-normalized the cosine (z-norm plus t-norm against 30
pros). That looked excellent on pros, but t-norm divides by how spread out a
probe's scores against the cohort are, and amateurs' scores are tightly
bunched, so t-norm inflated every amateur. It was the main cause of a 5–7%
false-positive rate on ordinary ladder players
([OPEN_SET_EVALUATION.md](OPEN_SET_EVALUATION.md)). Raw cosine, calibrated on
strangers, does not have that failure.

## What the numbers mean

A result is always **a similarity, a games-of-evidence count and a measured
false-positive rate**, never a bare yes/no.

- **`SearchFPR`** (1:N) is how often a player who is *not* in the catalog
  scores at least this high against someone in it, with this many games. It
  is measured, not modelled: the share of held-out non-catalog ladder
  accounts that reached the score. `1.0` means "too common to quote".
- **`FPR`** (1:1, `Same`) is the same for two different players, measured on
  ladder opponents (two accounts that met in a game are two people, and they
  share rating, region and era, which makes them the hard case).
- **Tiers.** A 1:N result is a *lead* when strangers reach its score at most
  3 times in 1,000, and *strong* when that holds on 3+ games. A 1:1 result
  is a *lead* at 1 in 1,000, and is never strong.
- **`Z`** expresses the cosine in standard deviations above a typical
  stranger. It is for display and the `--min-z` filter, not for decisions.

### Open-set error rates

Measured on the held-out test fold: accounts that took no part in training,
calibration or choosing the bars. Rates are per probe, 95% Wilson intervals.

| Games | Strangers named as a pro | Pros named correctly | Pros given the wrong name |
|---|---|---|---|
| 1 | 0.41% [0.29–0.60] (lead only) | 58% (lead only) | 2.1% |
| 3 | 1.02% [0.70–1.50] | 81% | 2.7% |
| 5 | 1.49% [0.99–2.25] | 86% | 2.1% |
| 10 | 2.22% [1.33–3.70] | 92% | 1.2% |

- The stranger rates are an **upper bound**. They come from 5–9 accounts, and
  5 of the 7 named at 3+ games play at 2,400–2,700 MMR and match the same pro
  on nearly every probe (similarity 0.90–0.99). They are probably
  unregistered alts. None could be proven to be someone else.
- Before this change the same probes flagged 6.6–8.3% of strangers (screpdb's
  "high" tier) and 4.6–6.4% as strong.
- `Same`, 3+ games on the smaller side: 0.4% of opponent pairs reach a lead
  (2.5–2.9% among accounts outside the training corpus, 2 of 68–81 pairs).
  The same account is recognised 95–99% of the time.

## Model provenance: shipped vs validated
## Model provenance: shipped vs validated

The EER and TPR numbers cited above were measured on a model trained on a
**real pro 1v1 ladder corpus** during the research spike. The model artifact
currently **shipped in the binary** (`model/artifact.json`) was trained on
**synthetic data** — it exercises the full pipeline but its scores carry no
real-world meaning.

Every model artifact records its provenance (corpora, train date, git SHA).
The library and CLI surface this:

- `Artifact.IsSynthetic()` / `Scorer.IsSynthetic()` — programmatic check.
- `MatchResult.ModelIsSynthetic` / `Verdict.ModelIsSynthetic` — set on every
  result so downstream tools (e.g. screpdb) can suppress or label synthetic-
  backed suggestions.
- The CLI prints a prominent banner on stderr whenever the embedded model is
  synthetic, and `--strict` makes it exit with an error.
- CI blocks release tags when the embedded artifact is synthetic
  (`TestEmbeddedArtifactIsNotSynthetic`).

The gap will close when the real model is committed. Until then, treat all
CLI output as structurally valid but numerically meaningless.

## Validated results (closed set: pros against pros)

From the research spike (~2,900 1v1 ladder replays across 23 identities, plus
~1,000 casual team-game replays):

- **Found real smurf pairs in the wild**: `MBU_Shine ≡ wG_Shine` and
  `58BoJi4485 ≡ IllIllIlllIIIII` surfaced as cross-identity matches and were
  confirmed.
- **Cross-corpus re-identification**: a pro (`HM_sSak`) enrolled from 1v1
  ladder games was identified playing casual team games in an unrelated
  replay collection at z = +7.6, where the null distribution's 99th
  percentile is +4.1.
- The catalog's worst failure was also instructive: one wrongly-merged
  two-person enrollment (self-consistency 0.44 vs the genuine ~0.96) produced
  an entire corpus's false-positive tail. That is why every enrollment now
  passes a self-consistency gate and the dataset ships with hygiene tooling.
- Self-consistency is measured **per race** when an enrollment spans two or
  more races with enough games each. A pro who splits a season between races
  has two style clusters, so the mixed measure reads them as two humans: Shine
  scores 0.801 mixed but 0.969 race-aware, and enrolling on the mixed number
  alone would have rejected a clean identity. Contamination fails both — an
  account whose games do not cohere *within* a single race stays out.

## Honest limitations

- **Single games are leads, never strong.** Strangers resemble some pro in a
  single game far more often than across several.
- **Ordinary players resemble each other more than pros do** (about 10× more
  crowded in the scoring space), which is why `Same` between two amateurs is
  capped at a lead.
- **The same pro on two accounts is hard to link** when the accounts are on
  different races: the style is race-specific.
- **The stranger population is ladder players** from the local corpus and
  screpharvest. Other populations (team games, other servers) are not
  measured.

- **Enrollment needs games, but not many.** Fingerprints stabilize around ~30+
  enrollment games. Below that, expect noisier scores; the format tracks its
  own game count so you can judge. Above it they stop moving: sweeping an
  enrollment cap from 20 games to no cap at all over 230 labels leaves n=3 EER
  flat at 0.0109 and n=1 EER within 0.0002, so the catalog caps enrollment at
  60 games per player and spends the corpus budget on breadth instead. Rerun
  it with `eval -max-enroll-games`.
- **Short games underperform.** Games under ~5 minutes carry less signal;
  sub-4-minute games are measurably worse (a rush that ends at 3:30 barely
  exercises anyone's habits).
- **Cross-era drift is untested.** We have not yet measured whether a 2020
  fingerprint still matches the same person in 2026. Temporal stability is
  tracked as future work.
- **Domain shift is real.** A model fit on 1v1 ladder degraded on 8-player
  team games (EER 1.19% locally-fit vs 6.4% cross-fit). Mixed-domain training
  and local refitting mitigate; treat cross-domain z-scores with extra
  skepticism.
- **FPR 10⁻⁴ is not certified.** Our impostor pools are large enough to
  measure 1-in-1,000 confidently; the 1-in-10,000 numbers rest on a handful
  of tail events and are reported as estimates only.
- **Deliberate mimicry is unstudied.** All results are against players being
  themselves. Someone consciously retraining their hotkey layout and rhythm
  to imitate another player — or to shed their own profile — has not been
  tested and should be assumed possible.
- **The catalog is the weakest link.** Most false positives in practice come
  from contaminated enrollments (two people merged under one identity), not
  from the matcher. Hygiene gates reduce this; they do not make it zero.
- **The identity map is not measured, and is not evidence.** The shipped
  registry of pro name ↔ aurora id ↔ battle tag ↔ toons
  (`scfingerprint whois`, `WithRegistry`) is a name lookup. It has no
  calibration, no operating points and no error rate, because accounts get
  shared, sold, lent to a friend and renamed, and a shipped snapshot is stale
  the day after it ships. It never enters a score and must never be quoted as
  confirming one. Where it disagrees with a fingerprint, report the
  disagreement rather than picking a side: it points at a shared or sold
  account, or a stale entry, and either way the honest answer is that two
  independent opinions differ.

## Ethics and public claims

A match is a **probabilistic lead, never proof**. Before making any public
claim about a person, remember:

- Behavioral similarity has base rates. In a 1:N search over a large catalog,
  *someone* will look similar eventually; that is what operating points
  quantify and why evidence counts matter.
- Practice partners, siblings, and students of the same coach can share
  habits. Co-occurrence (two names in the same game) disproves identity;
  nothing in this tool *proves* it.
- Recommended language for public claims:
  - ✅ "Fingerprint analysis of N games matches X at the 1-in-1,000 operating
    point; treating as the same player pending confirmation."
  - ❌ "The tool proved X is Y."
  - ❌ "The account is registered to X, so it is X." The identity map is a
    name lookup with no error rate; it corroborates a fingerprint at best and
    substitutes for one never.
- Accusations of ghosting/smurfing affect real people's reputations. Use
  multi-game evidence, check the alias against co-occurrence, prefer 1:1
  verification framing, and give the accused the numbers you'd want shown if
  it were you.

## Corpus

The labeled replay corpus lives under [`corpus/`](../corpus/) — 10,684 replays,
~880 MB. The replay files are **not in git**: at that size they exhaust Git
LFS's free tier, so they are published as GitHub release assets under their own
`corpus-vN` tags. A clone contains no replay data at all. To download it:

```bash
go run ./internal/cmd/fetch-corpus
```

Attribution manifests (`replays.jsonl`, `identities.jsonl`,
`pros_merged.json`) are committed as regular git objects — they are what make
the replays labeled rather than anonymous. Two further committed files tie a
commit to its data: `corpus-source.json` names the release assets that
reproduce it, and `corpus-manifest.json` records a SHA-256 hash of every replay
file. `fetch-corpus` checks the archive against the first and every extracted
replay against the second, so a corpus that verifies is bit-identical to the
one the published numbers were computed on.

Most of it — 7,935 replays across 231 players — is filtered from a
~23,951-replay harvest (CWAL.gg, 2025–2026) to players with ≥20 games, capped
at 50 most-recent per player. The remainder is 343 non-ladder replays and 2,406
harvest replays backfilled so that every fingerprint in the catalog is
re-derivable from this repository alone. See
[corpus/README.md](../corpus/README.md) for provenance and verification
instructions.

## Reproducibility

Everything above is re-derivable: replays are the source of truth, feature
extraction is versioned and append-only, the training pipeline is
deterministic (same inputs → byte-identical model artifact), and the
evaluation harness (`internal/eval/`, with CI regression gates) recomputes EER/TPR
tables from any labeled corpus. See the [README](../README.md) for the
package map.

The catalog is re-derivable on the same terms. Every replay behind a shipped
fingerprint has a hash in `corpus-manifest.json` and a `replays.jsonl` row
naming the account that played it, which is what lets `extract-corpus` label it
again; `TestCorpusBacksEveryFingerprint` fails if either goes missing. Row order
is a total order over (account, start time, replay), so re-running extraction
over an unchanged corpus reproduces the fingerprint bytes and not merely the
same identity — the non-ladder replays share one no-timestamp sentinel, and
without the final tiebreak their games landed in different chronological
blocks on each run.
