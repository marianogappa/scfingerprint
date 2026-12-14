# Open-set evaluation: false positives on non-catalog players

**Bottom line:** shipped scfingerprint flags about **1 in 15 random ladder players** as a catalog pro, and more games don't help. Most of that comes from one scoring step (t-norm), not from missing training data. Scoring by raw cosine, with thresholds measured on amateurs, cuts stranger false flags **~10×** at 3+ games and keeps 80–94% recall.

All numbers below are measured, with 95% Wilson intervals. Tooling: `internal/cmd/openset` (uncommitted).

## Data

No new downloads were needed. Every local 1v1 ladder replay has **two** players, and the side nobody labelled is an open-set probe.

| Source | Replays |
|---|---|
| `corpus/` plus the four `screpharvest` harvests (incl. MMR-stratified `tiers`) | 39,298 |
| ShieldBattery sample from the previous session | 490 |

That gives **50,283 player-games**. Accounts are keyed by Blizzard aurora id and labelled from the registry, `pros_merged.json`, cwal `proName`, and catalog enrollment manifests.

| Class | Accounts | Games | Notes |
|---|---|---|---|
| Strangers (unlabelled) | 5,030 | ~32k | 2,346 with ≥3 games; MMR from <1,000 to 2,700 |
| Bots (no hotkeys, >30% same-frame commands) | 127 | — | Reported separately |
| Non-catalog pros | 36 | 1,854 | |
| Catalog pros | 102 accounts / all 82 ids | ~10k held-out | Enrollment games removed |
| ShieldBattery | 221 | 724 | |

**Splits.** Accounts are hashed into train 40% / cal 20% / test 40%. Thresholds are tuned on cal and reported on test. Strangers who were in the shipped training corpus are excluded. Catalog recall uses only games outside the shipped training corpus.

**Parity.** The harness reproduces `MatchMany` exactly: 300 of 300 probes matched on label, z, SearchFPR and identity bar.

**Contamination check.** Some "strangers" could be unlabelled pro alts. A stranger who played *against* a pro, or in another game *at the same time*, provably isn't that pro.
- Flagged stranger→pro pairs are provably distinct **22% / 33% / 50%** of the time (n=1/3/10).
- Random pairs are provably distinct **26%** of the time.
- So flags are no more likely than random pairs to be alts. The false positives are real.

## Findings

### 1. Shipped false-positive rate on strangers is ~5–7% and flat in evidence

All 5,157 unlabelled accounts:

| n games | screpdb high+ | verdict Lead+ | verdict Strong | screpdb confirmed |
|---|---|---|---|---|
| 1 | 5.74% [5.41–6.09] | 4.59% | 0.00% | 0.00% |
| 3 | 5.61% [5.09–6.19] | 4.31% | 3.38% [2.98–3.84] | 0.46% |
| 10 | 5.63% [4.64–6.81] | 4.54% | 3.85% [3.04–4.86] | 0.06% |
| 20 | 5.46% [3.95–7.50] | 4.21% | 3.43% [2.28–5.14] | 0.00% |

- Rates are the same across race and MMR band, including accounts under 1,600 MMR.
- Non-catalog pros are flagged 8–10% of the time.
- ShieldBattery n≥3 is 17–27%, but that is a handful of accounts.
- The headline METHODOLOGY numbers (0.05% EER, 1-in-1,000) were measured with other catalog pros as impostors. They do not describe this use.

**Why more games don't help.** Calibration re-standardizes the impostor distribution to N(0,1) at every evidence bucket. Averaging more games removes noise, but a stranger who resembles a pro keeps resembling them, and that resemblance is a person-level fact. So the false-positive rate at a fixed z cannot fall with n; only recall rises.

**Hubs.** Shuttle is top-1 in 8.8% of stranger probes; a fair share is 1.2%. Gunwook, ggaemo, Motive and Prime follow.

### 2. Root cause: t-norm inflates amateurs

z is the average of z-norm and t-norm.
- **z-norm** is an affine function of cosine, so it preserves the cosine ranking.
- **t-norm** divides by the spread of the probe's cosines against 30 pro cohort fingerprints.

Amateurs sit far from every pro: their fingerprint norm averages 26.7 vs 16.8 for pros, and their cohort-cosine spread is small (5th percentile 0.056 vs 0.091 for pros). Dividing by that small spread turns a modest cosine into a huge z:
- Stranger t-norm: p99 = **9.7**.
- A genuine pro's own t-norm: median **5.0**.
- Worst case: a 2,186-MMR Protoss stranger scores **z 15.8** against Motive.

| Score (shipped model) | TPR at 1% stranger FPR, n=1 / 3 / 10 |
|---|---|
| Calibrated z (shipped) | 15% / 20% / 33% |
| **Raw cosine** | **72% / 86% / 95%** |

These are threshold-free comparisons on the test set. The 0.1% column is too noisy at this test size to rank on.

### 3. False flags rest on one habit; true matches don't

Decomposing the cosine into per-feature terms for flagged claims:

| | Top-1 feature share | Top-3 share | Top group share | Median z after removing top group | Still ≥ fpr_1e3 |
|---|---|---|---|---|---|
| False flags | 42–47% | 73–82% | 61–67% | 2.1–2.5 | 4–8% |
| True flags | 16–18% | 33–35% | 29–30% | 4.4–4.8 | 46–61% |

- False flags' top group is usually a single hotkey slot, most often **hotkey 1**, then hotkey 9.
- True flags spread across hotkey transitions and command bigrams.
- This confirms the DaD.444 → Shuttle mechanism at scale.

### 4. Domain shift and crowding

- 17 of the 150 selected features have a stranger mean ≥1 pro-std away, mostly rhythm (`ici_frac_ge24` +2.6, `ici_hist_9` +2.4, `ici_p90` +1.9).
- In the whitened space, different-account amateur pairs reach cosine ≥0.75 **10× as often** as pro pairs (0.31% vs 0.03%).
- The pro-trained whitening resolves pros well and amateurs poorly.

### 5. `Same()` is the weakest path

Bots excluded. Opponents in the same game are different people.

| n | Pair kind | Shipped Strong | cos ≥0.80 | cos ≥0.85 |
|---|---|---|---|---|
| 3 | Opponents | **10.9%** [7.3–16.1] | 1.6% | 1.0% |
| 3 | Random same-race strangers | 1.7% | 0.9% | 0.0% |
| 3 | Pro, same account | 96.9% | 85.4% | 71.9% |
| 5 | Opponents | 11.3% | 2.0% | 1.3% |
| 5 | Pro, same account | 97.8% | 92.3% | 84.6% |

- With bots included, opponent Strong was 21–24%. Bot accounts (`gajae-ai`, `AI-PIuto`, `GENESISMIND` …) are near-identical to each other (cosine 0.95–0.99).
- Pro vs their own *other* account is low under every method: ~30% same-race and 5–10% off-race. Either cwal labels are noisy or alts are played differently; this is unresolved.

### 6. ShieldBattery cases

Under cosine:
- DaD.444 → Shuttle scores 0.52–0.66, and loveljj 0.66. Neither is flagged.
- The positive controls survive: `dewalt` → Dewalt 0.89, `by.larva` → Larva 0.81.
- **jk890202 → Shuttle scores 0.94–0.97 in every window**, with the runner-up at about 0.4. That is the level of a pro's own held-out games (median 0.945 at n=10). The evidence is consistent with jk890202 being Shuttle; I cannot confirm it.

## Mitigations

All rows use test strangers (bots excluded) and catalog games no model saw.

### Fixed cosine thresholds vs shipped tiers

| n | Population | Shipped screpdb high+ | Shipped verdict Lead+ | cos ≥0.80 | cos ≥0.82 |
|---|---|---|---|---|---|
| 1 | Strangers FPR | 6.37% | 5.10% | **0.15%** [0.08–0.29] | **0.12%** |
| 1 | Catalog recall | 75.7% | 74.0% | 47.5% | 40.8% |
| 3 | Strangers FPR | 7.06% | 5.48% | **0.49%** [0.26–0.93] | 0.43% |
| 3 | Catalog recall | 85.7% | 85.5% | 81.4% | 77.4% |
| 10 | Strangers FPR | 7.77% | 6.36% | **0.71%** [0.19–2.54] | 0.71% |
| 10 | Catalog recall | 93.7% | 94.4% | 94.0% | 93.0% |

Other populations at cos ≥0.80:
- Non-catalog pros: 2.1% / 1.6% / 0.6% FPR (n=1/3/10).
- Bots: 0 flags.
- Misidentification (catalog pro flagged as another pro): 0.5–1.4%, unchanged from shipped.

### Other mitigations tried

All on held-out data.

| Mitigation | Result |
|---|---|
| **Raw cosine + amateur-calibrated threshold** | **Best.** Dominates z at every operating point. |
| Retrain on pros + TRAIN-fold strangers with ≥5 games (807 identities) | Cosine recall ≈ unchanged (n=1/3/10 at cal-0.1%: 46/77/92% vs 41/77/91%). z gets *worse*. |
| Same retrain, `Same()` opponents | cos ≥0.85: 0.0% / 0.7% (n=3/5) vs shipped 1.0% / 1.3%, with similar recall (75% / 84%). Small samples and the intervals overlap, so this is not significant. |
| Race gating (race sub-means only) | No better at 1%; worse recall at 0.1% (22% vs 40% at n=1). Drop. |
| Identity nulls measured on amateurs (z − p95) | No gain over plain cosine. |
| Leave-top-group-out score | Worse score than cosine. Useful as an explanation. |
| Margin over runner-up as score | Worse than cosine. The margin path to Strong is part of the problem. |
| Bot filter (hotkeys < 5/min and >30% same-frame) | 127 accounts. Bots barely hit pros, but they poison `Same()`. |

## On the corpus-size decision

The decision was right for the wrong reason.
- Adding amateurs to **training** changes little for 1:N search.
- Amateurs were missing from **calibration and evaluation**, and that is what hid a 5–7% false-positive rate. The pro-vs-pro gates (EER, TPR@1e-3) cannot see this failure.
- The earlier "enlarged retrain got worse" reading was also on z, which t-norm distorts.

## Recommended changes

1. **Score with cosine (or z-norm only) and drop t-norm.** Calibrate operating points on a held-out stranger set, and report per-search open-set FPR rather than Šidák-from-pro-impostors.
2. **Re-tier from measured rates.**
   - Lead: cos ≥0.80 (n=1: 0.15% FPR, 48% recall).
   - Strong: cos ≥0.80 and n≥3 (0.5% FPR, 81% recall).
   - Remove the margin path to Strong.
   - screpdb's `fingerprintTier` should use the same table instead of `fpr_1e3`, which is ~8% across 82 entries.
3. **Reject bot-like input** before matching.
4. **Demote `Same()`** to Lead-only until amateur-vs-amateur discrimination improves. Even cos ≥0.85 with 5 games misfires on 1.3% of opponent pairs.
5. **Add an open-set CI gate.** Stranger FPR at each operating point, on a fixed held-out stranger split derived from opponents already in `corpus/`.
6. **Optional:** show "rests mostly on habit X" when one feature group carries over 50% of a claim's cosine.

## What shipped

- **Bots refused** via screpdb's `botdetect`, ported verbatim. 134 bot accounts found, 123 of them also caught by the independent feature heuristic; 0 pro accounts flagged. Refused: 93% of single bot games, 98–100% at 3+ games.
- **Cosine scoring, calibrated on strangers.** t-norm, the identity bars and the margin path are gone.
- **Bars chosen without the test set.**
  - Tables were built on the train fold only, and the bars were chosen on the cal fold.
  - Catalog claim: stranger rate ≤0.3%. Cal fold result: 0.46 / 0.22 / 0.25 / 0.55% flagged vs 59 / 82 / 86 / 92% recall at n = 1 / 3 / 5 / 10.
  - `Same` lead: pair rate ≤0.1%, calibrated on real opponents. Cal fold result: 1.3% of opponents vs 98% of same-account pairs.
- **Shipped tables** are built on train+cal. Test fold, reported once:

| n | Strangers flagged, old (screpdb high+) | Strangers flagged, new | Pros named, old | Pros named, new |
|---|---|---|---|---|
| 1 | 6.59% | 0.41% (9 accounts) | 75.2% | 58.0% |
| 3 | 7.17% | 1.02% (6 accounts) | 83.2% | 80.9% |
| 5 | 7.47% | 1.49% (6 accounts) | 87.0% | 86.1% |
| 10 | 8.25% | 2.22% (5 accounts) | 90.5% | 91.8% |

- **The remaining stranger flags are probably not strangers.** 5 of the 7 accounts named at 3+ games are 2,400–2,700 MMR and match their pro on 8/9 to 24/24 probes at similarity 0.90–0.99. None is provably someone else.
- **Other pros' accounts:** 18–20% → 1.6–6.7% flagged.
- **`Same`, opponents:** old strong 10.9% → new lead 0.37% (n=3) / 0.40% (n=5). Among accounts outside the training corpus: 2.5% / 2.9% (2 of 81 / 68).
- Reproduce with `openset calibrate`, `openset sweep`, `openset release` and `openset flagged`.

## Plan for METHODOLOGY.md

- Add an **"Open-set error rates"** section with the table above. Name the stranger population, the splits, the bot exclusion and the distinctness check.
- Rewrite **"What the numbers mean"**:
  - `fpr_1e3` is per comparison against other pros, not against the public.
  - "3+ games = high confidence" is not true for strangers under z scoring.
- Move the pro-vs-pro EER/TPR figures under a heading that says they are **closed-set**.
- Add limitations:
  - Amateurs are more crowded than pros, so `Same()` between two amateurs is unreliable.
  - Bots exist on the ladder and must be filtered.
  - Cross-account recall for the same pro is low (~30%).
- Once the scorer changes, replace the operating-point text with the measured per-search open-set rates and their intervals.
