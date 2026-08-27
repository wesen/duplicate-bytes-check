---
Title: 'Byte-range sizing: analysis, design, and intern implementation guide'
Ticket: DBC-1
Status: active
Topics:
    - duplicate-detection
    - performance
    - go
    - benchmarking
DocType: design-doc
Intent: long-term
Owners: []
RelatedFiles:
    - Path: repo://pkg/dupfind/dupfind.go
      Note: the library: pipeline stages, key construction, Run/Stats, EvictPages
    - Path: repo://pkg/dupfind/dupfind_test.go
      Note: tests pinning the false positive, key injectivity, path validation
    - Path: repo://pkg/dupfind/evict_linux.go
      Note: fadvise-based page eviction for cold benchmarking
    - Path: repo://cmd/benchrange/main.go
      Note: sweep harness with -evict cold-cache
    - Path: repo://cmd/gencorpus/main.go
      Note: reproducible three-population corpus generator
    - Path: repo://cmd/dupfind/main.go
      Note: CLI entrypoint
    - Path: repo://ttmp/2026/08/26/DBC-1--byte-range-sizing-investigation-for-duplicate-bytes-check/scripts/plot.py
      Note: matplotlib plotting script for the five plots
ExternalSources: []
Summary: >
  A from-scratch, intern-friendly walkthrough of the duplicate-bytes-check
  duplicate-file detector: the pipeline stages, the byteRange tuning knob, the
  benchmark methodology, the measured results, and the recommendation that
  byteRange should move from 10 to ~80–256 bytes.
LastUpdated: 2026-08-26T20:05:00.000000000-04:00
WhatFor: "Onboarding an unfamiliar engineer to the duplicate detector and the byteRange decision"
WhenToUse: "Read this before touching pkg/dupfind or running benchrange"
---

# Byte-range sizing: analysis, design, and intern implementation guide

## Executive Summary

`duplicate-bytes-check` finds duplicate files on disk. It walks a directory,
groups files by size, then narrows those groups by comparing the *first N
bytes* of each file, and finally confirms true duplicates with a full-content
SHA-256 hash. The central question investigated here is the value of N — the
constant named `byteRange`, currently hardcoded to **10**.

The answer, from measured benchmarks on a 9120-file / 55 MB synthetic corpus:

- **`byteRange = 10` is wrong for the corpus studied.** It produces 40
  false-positive candidate groups (files that share the same size and the same
  first 10 bytes but are not actually duplicates), which forces 320 extra
  full-content hashes (~1.3 MB of wasted reads) the corpus would not otherwise
  need.
- **The false-positive cliff is not magic — it tracks the longest common
  header** among same-sized files. With a 64-byte header, the cliff is at
  byteRange=65. With a 1024-byte header, it is at byteRange=1025. There is no
  universal "safe" small N.
- **The optimum is a band, not a point: ~80–256 bytes** on this corpus. In
  that band false positives are zero, the confirm stage does the minimum work,
  and total wall time is lowest. Larger values cost progressively more on the
  first-bytes stage for no correctness gain.
- **The original code has a second, latent bug** in its map key construction:
  `fmt.Sprintf("%d%s", size, firstBytes)` concatenates size and bytes with no
  separator. It is *currently* injective only because the read length is tied
  to the size, but it is a fragile invariant. The fixed version uses
  `fmt.Sprintf("%d:%x", size, firstBytes)`.

**Recommendation:** replace the hardcoded `byteRange = 10` with a configurable
default of **128** (a safe, round power of two inside the optimum band), keep
the full-content confirm stage as the ground truth, and fix the key
construction.

## Problem statement and scope

The system must answer the question: *which files in this tree are byte-for-byte
identical?* It must do so efficiently over trees with many files (thousands to
millions) and must never report a false duplicate.

We restrict the study to:

- regular files only (symlinks and directories are skipped),
- absolute-path rooted scans,
- correctness defined by full-content SHA-256 equality plus size equality.

Out of scope: content-aware dedup (images that differ in metadata), fuzzy
matching, distributed scanning, and removal of duplicates.

## How duplicate-file detection works (the whole system, for an intern)

### Why not just hash every file?

The naive approach — hash the entire content of every file, then group by hash
— is O(total bytes) in I/O and CPU. On a large tree that is expensive and, for
most files, pointless: a 4 KB file that is the only file of its size can never
be a duplicate, so hashing it wastes work.

### The four-stage funnel

The detector uses a funnel that discards files as cheaply as possible, escalating
to more expensive tests only for files that survive the cheaper ones:

```text
                   ┌────────────────────────────────────────────────────┐
  Walk(root) ─────▶│  Stage 1: GroupBySize                              │
                   │   files[] ─▶ map[size][]paths (keep len>=2 only)   │
                   └────────────────────────────────────────────────────┘
                   ┌────────────────────────────────────────────────────┐
                   │  Stage 2: FindDuplicateByBytes  (the byteRange)    │
                   │   map[size][]paths ─▶ map[key][]paths               │
                   │   key = size + first N bytes   (N = byteRange)     │
                   └────────────────────────────────────────────────────┘
                   ┌────────────────────────────────────────────────────┐
                   │  Stage 3: ConfirmDuplicates  (ground truth)         │
                   │   map[key][]paths ─▶ map[hash][]paths              │
                   │   full-content SHA-256 per candidate file          │
                   └────────────────────────────────────────────────────┘
                          ▼
                   confirmed duplicate groups
```

- **Stage 1 — GroupBySize.** Two files with different sizes can never be
  identical, so we keep only sizes shared by at least two files. Everything
  else is dropped with zero I/O beyond the `stat`.
- **Stage 2 — FindDuplicateByBytes.** Within each same-size group, read the
  first `byteRange` bytes of every file and key by `(size, firstN)`. Files
  that share both size and first N bytes are *candidates*. This is the cheap
  pre-filter; `byteRange` is its only knob.
- **Stage 3 — ConfirmDuplicates.** For every candidate group, hash the entire
  content of every file. Two files are true duplicates iff their full hashes
  are equal. This stage never lies: it is the ground truth.

### What `byteRange` actually controls

`byteRange` sets a trade-off between the cheap Stage 2 and the expensive Stage 3:

- **Small `byteRange`** (e.g. 10): Stage 2 is cheap (few bytes read) but weak —
  many non-duplicates that merely share a header (PNG magic bytes, JSON
  opening braces, ELF headers, license-preamble headers…) survive into Stage 3
  and get fully hashed. These are *false positives* of Stage 2.
- **Large `byteRange`** (e.g. 8192): Stage 2 is strong (few false positives)
  but you read a lot of bytes per file in Stage 2, including from files that
  were never going to be duplicates anyway.

The sweet spot is the smallest N that pushes false positives to zero *for the
header structure of your corpus*, plus a safety margin.

### The false positive, precisely

A Stage 2 false positive for a same-size group is a group of ≥ 2 files whose
first `byteRange` bytes are identical but whose full contents differ. The
Stage 3 confirm stage catches this and *never* reports a false duplicate, so
the system remains correct at any `byteRange`. The cost of a false positive is
purely performance: it makes Stage 3 hash files it did not have to.

## Current-state architecture (evidence-based)

The repository has one Go module, `gitlab.com/manuel/duplicate-bytes-check`,
with:

- `pkg/dupfind/dupfind.go` — the library: `Walk`, `GroupBySize`,
  `FindDuplicateByBytesOriginal` (the user's snippet, reproduced verbatim with
  its `byteRangeOriginal = 10` and `Sprintf("%d%s", …)` key),
  `FindDuplicateByBytes` (the corrected, parameterized version),
  `FullHash`, `ConfirmDuplicates`, `Run` (the orchestrator that produces a
  `Stats` struct), and `EvictPages` (page-cache eviction for cold benchmarking).
- `pkg/dupfind/dupfind_test.go` — unit tests including the header-collision
  false positive and the key-injectivity proof.
- `cmd/dupfind` — CLI that prints confirmed groups + stats.
- `cmd/gencorpus` — builds a reproducible synthetic corpus with three
  populations (unique, true-duplicate, header-collision).
- `cmd/benchrange` — sweeps `byteRange` values and writes per-value stats +
  wall time to CSV.

The original snippet's key construction:

```go
key := fmt.Sprintf("%d%s", size, firstBytes)
```

is reproduced unchanged in `FindDuplicateByBytesOriginal`. The corrected version
uses:

```go
key := fmt.Sprintf("%d:%x", size, firstBytes)
```

### The latent key bug, and why it has not bitten yet

`fmt.Sprintf("%d%s", size, firstBytes)` concatenates the decimal size and the
raw bytes with no delimiter. A collision would require two different sizes
`a ≠ b` and byte tails such that `Sprintf(a)+B_a == Sprintf(b)+B_b`. Because
`getFirstBytes` reads `min(size, N)` bytes, the byte tail length differs with
the size, which makes a collision impossible *for the current read semantics*.
The test `TestKeySeparatorIsInjectiveUnderReadSemantics` exhaustively verifies
this for sizes 1..5000. It is a fragile invariant: if `getFirstBytes` ever
read a fixed length (or the caller passed pre-computed bytes), the key would
collide. The fix (`%d:%x`) is cheap and removes the dependency on the read
length.

## Gap analysis against the requested outcome

The requested outcome was "see how much sense 10 makes, or if bigger chunks
are more performant or lead to different results." That requires:

1. A faithful reproduction of the original function so we compare like with
   like. ✅ `FindDuplicateByBytesOriginal`.
2. A way to vary `byteRange`. ✅ the parameterized `FindDuplicateByBytes` +
   `Run`.
3. A measurable notion of "different results" — i.e. false positives and
   wasted confirm work. ✅ `Stats`.
4. A realistic corpus with header collisions. ✅ `gencorpus`.
5. A sweep + plots. ✅ `benchrange` + `plot.py`.

## Proposed solution (the recommended `byteRange`)

Replace the constant with a configurable value, defaulting to **128**, and fix
the key. Concretely:

- Add `byteRange` as a parameter to a public `FindDuplicateByBytes`, defaulting
  to 128 in the CLI.
- Use the safe key `fmt.Sprintf("%d:%x", size, firstBytes)`.
- Keep Stage 3 (full-content confirm) as the ground truth — it guarantees
  correctness regardless of `byteRange`.

Why 128 and not 65? 128 is a power of two (good for memory), sits well inside
the measured optimum band (80–256) where false positives are already zero, and
gives a margin against headers slightly longer than the corpus's longest. It
costs a few extra KB of Stage 2 reads, which is negligible.

## Decision records

### DR-1: `byteRange` default = 128 (configurable)

- **Context:** `byteRange=10` causes false positives; the optimum band is a
  function of the corpus's header structure and is not knowable a priori.
- **Options considered:** keep 10; pick 65 (= our corpus header+1); pick 128;
  auto-tune by sampling.
- **Decision:** default 128, configurable.
- **Rationale:** power of two, inside the measured optimum band, margin
  against longer headers, cheap Stage 2 cost.
- **Consequences:** users with pathologically long common headers (e.g. very
  long license preambles) can raise the value; otherwise the default is safe.
- **Status:** accepted.

### DR-2: keep the full-content confirm stage

- **Context:** Stage 2 is a heuristic and can produce false positives.
- **Options considered:** trust Stage 2 as final; add a confirm stage.
- **Decision:** keep the confirm stage (full SHA-256).
- **Rationale:** it is the only way to guarantee no false duplicates. Its cost
  is bounded by the candidate count, which the tuned `byteRange` keeps small.
- **Consequences:** total cost is Stage 2 + Stage 3; we optimize the sum.
- **Status:** accepted.

### DR-3: fix the key construction

- **Context:** the original `%d%s` key is only injective by accident.
- **Options considered:** leave it; fix it to `%d:%x`.
- **Decision:** fix it.
- **Rationale:** removes a fragile invariant at zero cost.
- **Status:** accepted.

## Phased implementation plan (file-level)

1. **Library** (`pkg/dupfind/dupfind.go`): already implements `Walk`,
   `GroupBySize`, `FindDuplicateByBytesOriginal`, `FindDuplicateByBytes`,
   `FullHash`, `ConfirmDuplicates`, `Run`, `EvictPages`, `Stats`.
2. **Tests** (`pkg/dupfind/dupfind_test.go`): header-collision false positive,
   larger-N eliminates it, key-injectivity proof, original-vs-parametrized
   agreement, non-absolute-path rejection.
3. **CLI** (`cmd/dupfind`): `--root`, `--byte-range` flags.
4. **Corpus** (`cmd/gencorpus`): reproducible `-seed`, three populations.
5. **Benchmark** (`cmd/benchrange`): sweep + CSV + warmup/eviction flags.
6. **Plots** (`scripts/plot.py`): five PNGs in `reference/`.
7. **Docs**: this design doc, the diary, and the results doc.

Remaining recommended work (not blocking this ticket): add a streaming
`HashWithLimit` so Stage 3 can early-out on size mismatch during hashing; add
concurrency to Stage 2/3; add an auto-tuner that samples header lengths.

## Testing and validation strategy

- **Unit correctness:** `TestPipelineFindsTrueDuplicates`,
  `TestHeaderCollisionFalsePositiveAtSmallByteRange`,
  `TestLargerByteRangeEliminatesFalsePositive`,
  `TestOriginalVsParametrizedAgree`,
  `TestKeySeparatorIsInjectiveUnderReadSemantics`,
  `TestFindDuplicateByBytesRejectsNonAbsBasePath`. Run with
  `go test ./... -count=1`.
- **Benchmark correctness:** the sweep must report 200 confirmed groups and
  800 confirmed files for every `byteRange` (ground truth is invariant to N).
- **Benchmark reproducibility:** `gencorpus -seed 1` is deterministic; rerun
  reproduces identical stats. The sweep's wall times are environment-dependent
  but the *shape* (cliff at header+1, plateau in the optimum band) is stable.

## Risks, alternatives, and open questions

- **Risk — header length is corpus-dependent.** The 128 default is safe for
  this corpus; a tree of files with 2 KB license preambles would need ~2 KB.
  Mitigation: make it configurable and document it.
- **Risk — page cache masks I/O.** Hot-cache numbers hide the real disk cost.
  The cold sweep (`-evict`) shows the plateau is broader and the optimum is the
  same band. Mitigation: always benchmark both hot and cold.
- **Alternative — hash-the-whole-thing.** Simpler but O(total bytes). Fine for
  small trees; unacceptable for large ones.
- **Alternative — content-aware.** Out of scope.
- **Open question — auto-tuning.** Sampling the longest common prefix among
  same-size groups could set N automatically. Left for future work.

## API reference

All types and functions live in `pkg/dupfind` (import path
`gitlab.com/manuel/duplicate-bytes-check/pkg/dupfind`).

- `type FileMeta struct { Path string; Size int64 }`
- `var ErrPathNotAbs = errors.New("base path must be absolute")`
- `type pathNotAbs struct{ path string }`  // mirrors original error type
- `func Walk(root string) ([]FileMeta, error)`
- `func GroupBySize(files []FileMeta) map[int64][]string`
- `const byteRangeOriginal = 10`
- `func getFirstBytes(path string, n int) ([]byte, error)`
- `func FindDuplicateByBytesOriginal(basePath string, duplicateBySize map[int64][]string) (map[string][]string, error)`
- `func FindDuplicateByBytes(basePath string, duplicateBySize map[int64][]string, byteRange int) (map[string][]string, error)`
- `func FullHash(path string) (string, error)`
- `func ConfirmDuplicates(candidates map[string][]string) (map[string][]string, error)`
- `type Stats struct { … }`
- `func Run(root string, byteRange int) (map[string][]string, Stats, error)`
- `func EvictPages(root string)`

CLIs:

- `dupfind -root <dir> -byte-range <N>`
- `gencorpus -root <dir> -seed <n> -unique <n> -dup-groups <n> -dup-copies <n> -dup-size <n> -header-groups <n> -header-members <n> -header-size <n> -body-size <n>`
- `benchrange -root <dir> -ranges <csv> -iters <n> -out <csv> [-evict]`

## File references (absolute paths)

- `/home/manuel/code/wesen/gitlab/duplicate-bytes-check/pkg/dupfind/dupfind.go` — the library.
- `/home/manuel/code/wesen/gitlab/duplicate-bytes-check/pkg/dupfind/dupfind_test.go` — tests.
- `/home/manuel/code/wesen/gitlab/duplicate-bytes-check/pkg/dupfind/evict_linux.go` — fadvise eviction.
- `/home/manuel/code/wesen/gitlab/duplicate-bytes-check/cmd/dupfind/main.go` — CLI.
- `/home/manuel/code/wesen/gitlab/duplicate-bytes-check/cmd/gencorpus/main.go` — corpus generator.
- `/home/manuel/code/wesen/gitlab/duplicate-bytes-check/cmd/benchrange/main.go` — sweep harness.
- `/home/manuel/code/wesen/gitlab/duplicate-bytes-check/ttmp/2026/08/26/DBC-1--byte-range-sizing-investigation-for-duplicate-bytes-check/scripts/plot.py` — plotting.
- `/home/manuel/code/wesen/gitlab/duplicate-bytes-check/ttmp/2026/08/26/DBC-1--byte-range-sizing-investigation-for-duplicate-bytes-check/scripts/bench-sweep.csv` — hot sweep data.
- `/home/manuel/code/wesen/gitlab/duplicate-bytes-check/ttmp/2026/08/26/DBC-1--byte-range-sizing-investigation-for-duplicate-bytes-check/scripts/bench-sweep-cold.csv` — cold sweep data.
- `/home/manuel/code/wesen/gitlab/duplicate-bytes-check/ttmp/2026/08/26/DBC-1--byte-range-sizing-investigation-for-duplicate-bytes-check/reference/plot-*.png` — five plots.
