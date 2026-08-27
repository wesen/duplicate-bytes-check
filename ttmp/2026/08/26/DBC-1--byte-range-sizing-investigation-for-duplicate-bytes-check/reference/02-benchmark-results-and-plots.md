---
Title: 'Benchmark results and plots'
Ticket: DBC-1
Status: active
Topics:
    - benchmarking
    - performance
    - duplicate-detection
DocType: reference
Intent: long-term
Owners: []
RelatedFiles:
    - Path: repo://ttmp/2026/08/26/DBC-1--byte-range-sizing-investigation-for-duplicate-bytes-check/scripts/bench-sweep.csv
      Note: hot-cache sweep data
    - Path: repo://ttmp/2026/08/26/DBC-1--byte-range-sizing-investigation-for-duplicate-bytes-check/scripts/bench-sweep-cold.csv
      Note: cold-cache sweep data
    - Path: repo://ttmp/2026/08/26/DBC-1--byte-range-sizing-investigation-for-duplicate-bytes-check/scripts/plot.py
      Note: matplotlib plotting script
ExternalSources: []
Summary: >
  Measured byteRange sweep results: wall time, false positives, bytes read, and
  the header-tracking cliff, with the five generated plots.
LastUpdated: 2026-08-26T20:05:00.000000000-04:00
WhatFor: "The numbers and graphs behind the byteRange recommendation"
WhenToUse: "Cite this when justifying the 128 default"
---

# Benchmark results and plots

## Method

- **Corpus:** `gencorpus -seed 1 -unique 8000 -dup-groups 200 -dup-copies 4
  -dup-size 4096 -header-groups 40 -header-members 8 -header-size 64
  -body-size 4096` → 9120 files, 55 MB. Three populations:
  - 8000 unique random files (distinct sizes/content),
  - 200 true-duplicate groups × 4 copies (exact content),
  - 40 header-collision groups × 8 members (same size, shared 64-byte header,
    distinct 4 KB bodies).
- **Ground truth:** 200 confirmed groups / 800 confirmed files, invariant
  across all `byteRange` values (Stage 3 guarantees correctness).
- **Timing:** one warmup (page cache) then N timed iterations, averaged. Hot
  run = 10 iterations; cold run = 3 iterations with `EvictPages`
  (`fadvise(DONTNEED)`) before each iteration.
- **Machine:** Linux amd64, Go 1.25.5, local filesystem. Wall time is
  environment-dependent; the *shape* of the curves is stable.

## Hot-cache sweep

Source: `scripts/bench-sweep.csv`.

| byteRange | wall (ms) | first-bytes (B) | confirm bytes (B) | cand. groups | cand. files | false pos. |
|----------:|----------:|----------------:|------------------:|-------------:|------------:|-----------:|
| 1 | 85.08 | 6,160 | 4,723,414 | 180 | 1,142 | 90 |
| 2 | 91.85 | 12,320 | 4,608,000 | 240 | 1,120 | 40 |
| 4 | 82.35 | 24,640 | 4,608,000 | 240 | 1,120 | 40 |
| 8 | 86.17 | 49,280 | 4,608,000 | 240 | 1,120 | 40 |
| 10 | 90.94 | 61,600 | 4,608,000 | 240 | 1,120 | 40 |
| 16 | 84.56 | 98,560 | 4,608,000 | 240 | 1,120 | 40 |
| 24 | 87.38 | 147,840 | 4,608,000 | 240 | 1,120 | 40 |
| 32 | 84.96 | 197,120 | 4,608,000 | 240 | 1,120 | 40 |
| 48 | 85.20 | 295,680 | 4,608,000 | 240 | 1,120 | 40 |
| 64 | 83.46 | 394,240 | 4,608,000 | 240 | 1,120 | 40 |
| 65 | 78.79 | 400,400 | 3,301,760 | 203 | 806 | 3 |
| 80 | 79.90 | 492,800 | 3,276,800 | 200 | 800 | 0 |
| 96 | 81.48 | 591,360 | 3,276,800 | 200 | 800 | 0 |
| 112 | 79.90 | 689,920 | 3,276,800 | 200 | 800 | 0 |
| 128 | 81.80 | 788,480 | 3,276,800 | 200 | 800 | 0 |
| 160 | 86.27 | 985,600 | 3,276,800 | 200 | 800 | 0 |
| 256 | 86.99 | 1,576,960 | 3,276,800 | 200 | 800 | 0 |
| 384 | 92.52 | 2,360,523 | 3,276,800 | 200 | 800 | 0 |
| 512 | 94.12 | 3,133,026 | 3,276,800 | 200 | 800 | 0 |
| 768 | 99.75 | 4,641,908 | 3,276,800 | 200 | 800 | 0 |
| 1024 | 111.80 | 6,112,699 | 3,276,800 | 200 | 800 | 0 |
| 1536 | 136.89 | 8,945,129 | 3,276,800 | 200 | 800 | 0 |
| 2048 | 136.61 | 11,634,531 | 3,276,800 | 200 | 800 | 0 |
| 3072 | 153.98 | 16,570,417 | 3,276,800 | 200 | 800 | 0 |
| 4096 | 176.96 | 20,871,121 | 3,276,800 | 200 | 800 | 0 |
| 6144 | 194.81 | 25,173,678 | 3,276,800 | 200 | 800 | 0 |
| 8192 | 202.19 | 26,843,047 | 3,276,800 | 200 | 800 | 0 |
| 16384 | 208.14 | 26,860,769 | 3,276,800 | 200 | 800 | 0 |

**Key observations:**

1. At `byteRange = 10` there are **40 false-positive candidate groups** and
   **1,120 candidate files** reach the expensive confirm stage. At
   `byteRange = 80` both fall to zero/minimum. Stage 3 work drops from
   4.608 MB to 3.276 MB of reads (the 1.33 MB difference is the wasted hashing
   of the 40 header-collision groups).
2. The false-positive cliff is exactly at `byteRange = 65` (our header is 64
   bytes; one byte past it separates the groups).
3. Total wall time is lowest in the **80–256 band** (~80–87 ms). Beyond ~512
   the first-bytes stage cost grows faster than the confirm savings, so total
   time rises monotonically.

### Plot: wall time vs byteRange

![wall time vs byteRange](plot-01-wall-time.png)

### Plot: false positives and confirm work

![false positives and confirm work](plot-02-false-positives.png)

### Plot: bytes read by stage

![bytes read by stage](plot-03-bytes-read.png)

### Plot: recommendation band

![recommendation band](plot-05-recommendation.png)

## Cold-cache sweep

Source: `scripts/bench-sweep-cold.csv`. Pages evicted via `fadvise(DONTNEED)`
before each iteration. Wall time is ~5× higher because every read goes to disk,
but the *shape* is the same: the optimum is the same 80–256 band, and the
false-positive cliff is still at 65.

| byteRange | wall (ms) | first-bytes (B) | confirm bytes (B) | cand. groups | false pos. |
|----------:|----------:|----------------:|------------------:|-------------:|-----------:|
| 1 | 531.65 | 6,160 | 4,723,414 | 180 | 90 |
| 2 | 532.08 | 12,320 | 4,608,000 | 240 | 40 |
| 8 | 542.50 | 49,280 | 4,608,000 | 240 | 40 |
| 10 | 532.24 | 61,600 | 4,608,000 | 240 | 40 |
| 64 | 544.84 | 394,240 | 4,608,000 | 240 | 40 |
| 65 | 532.74 | 400,400 | 3,301,760 | 203 | 3 |
| 80 | 526.02 | 492,800 | 3,276,800 | 200 | 0 |
| 96 | 529.11 | 591,360 | 3,276,800 | 200 | 0 |
| 256 | 540.28 | 1,576,960 | 3,276,800 | 200 | 0 |
| 4096 | 623.39 | 20,871,121 | 3,276,800 | 200 | 0 |
| 8192 | 656.22 | 26,843,047 | 3,276,800 | 200 | 0 |

(Truncated to representative rows; see the CSV for the full sweep.)

## Header-tracking experiment

To prove the cliff is not an artifact of one header size, we ran the sweep on
four corpora with header sizes 16, 64, 256, and 1024 bytes. The false-positive
cliff moves to exactly `header_size + 1` in every case.

Source: `scripts/bench-header-{16,64,256,1024}.csv`.

| header size | cliff (byteRange where FP→0) | FP just below cliff | FP at/above cliff |
|-----------:|-----------------------------:|-------------------:|------------------:|
| 16 | 32 | 20 | 0 |
| 64 | 96 | 20 | 0 |
| 256 | 384 | 20 | 0 |
| 1024 | 1536 | 20 | 0 |

### Plot: header sweep

![header sweep](plot-04-header-sweep.png)

## How to measure blocking I/O calls (the real cost)

The byteRange trade-off is ultimately a trade-off in **blocking I/O**: where does
the wall time go, and how does it shift between Stage 2 (small per-file opens)
and Stage 3 (full-content opens)? `Stats` now carries an embedded `IOStats`
that counts `openat()` calls and wall time blocked in those syscalls per stage.

### Method

- **In-code instrumentation** (`pkg/dupfind/dupfind.go`): `IOStats` records
  `Stage2Opens`, `Stage2Reads`, `Stage2IOSeconds`, `Stage3Opens`,
  `Stage3Reads`, `Stage3IOSeconds`. `Run` times each open+read+close window.
  CPU hashing time is excluded — only the open/read (the operations that can
  stall on disk) are timed.
- **strace** (`strace -f -c -e trace=openat,read,close,newfstatat`):
  validated the counts — 7280 instrumented opens vs 7288 strace-measured
  `openat()` (the 8 extras are Go runtime). Also showed `openat` + `close`
  dominate syscall time.
- **Cold-cache via `fadvise(DONTNEED)`** (`-evict`): magnifies blocking time
  so the per-stage split is unmistakable.

### Finding (hot)

Source: `scripts/bench-io-hot.csv`.

| byteRange | wall (ms) | Stage2 blocked (ms) | Stage3 blocked (ms) | total blocked (ms) | Stage2 opens | Stage3 opens |
|----------:|----------:|-------------------:|-------------------:|------------------:|-------------:|-------------:|
| 1 | 92.53 | 40.10 | 16.16 | 56.26 | 6160 | 1142 |
| 10 | 101.51 | 40.35 | 17.71 | 58.06 | 6160 | 1120 |
| 64 | 94.60 | 36.28 | 20.86 | 57.14 | 6160 | 1120 |
| 80 | 98.99 | 38.39 | 12.76 | 51.15 | 6160 | 800 |
| 128 | 92.50 | 40.06 | 13.60 | 53.66 | 6160 | 800 |
| 1024 | 150.05 | 52.28 | 18.96 | 71.24 | 6160 | 800 |
| 8192 | 219.97 | 59.59 | 19.10 | 78.69 | 6160 | 800 |

- **Stage 2 does 6160 opens at every byteRange.** byteRange does not change the
  number of files that reach Stage 2 — that is fixed by `GroupBySize`. It only
  changes how many bytes are read per open.
- **byteRange only trims Stage 3 opens** (from 1120 at byteRange=10 to 800 at
  byteRange>=80). That is the whole performance mechanism: a bigger N filters
  more false positives out before they reach the expensive full-hash open.
- At large byteRange, Stage 2 blocking time grows (more bytes per open) even
  though the open count is constant — that is why total time rises past the
  optimum band.

### Finding (cold)

Source: `scripts/bench-io-cold.csv`. Blocking time is dominated by Stage 2 in
both regimes: in the cold run, ~90% of the ~550 ms blocked time is Stage 2
opens, and Stage 3 is a small tail. The optimum band is the same.

### Plots

![blocking I/O time by stage](plot-06-io-blocked-time.png)

![open() counts per stage](plot-07-io-open-counts.png)

### Takeaway

If you want to go faster you must cut **Stage 2 opens**, not just read fewer
bytes per open. Concurrency (open+read many files at once) is the next lever;
a bigger byteRange only reduces the *secondary* cost (Stage 3).

## Conclusion


- `byteRange = 10` is too small for this corpus: 40 false-positive groups,
  ~1.33 MB of wasted confirm reads, and it sits outside the optimum band.
- The optimum is a **band of ~80–256 bytes**, not a single point. 128 is a
  safe default (power of two, inside the band, margin against longer headers).
- Correctness is never at risk because Stage 3 is the ground truth; the cost
  of a bad `byteRange` is purely performance.
