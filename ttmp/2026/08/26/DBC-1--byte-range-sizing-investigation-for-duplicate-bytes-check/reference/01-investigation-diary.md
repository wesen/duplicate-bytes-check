---
Title: 'Investigation diary'
Ticket: DBC-1
Status: active
Topics:
    - duplicate-detection
    - performance
    - benchmarking
DocType: reference
Intent: long-term
Owners: []
RelatedFiles:
    - Path: repo://pkg/dupfind/dupfind.go
      Note: library: pipeline stages, Run/Stats, key construction
    - Path: repo://pkg/dupfind/dupfind_test.go
      Note: tests for the false positive and key injectivity
    - Path: repo://cmd/benchrange/main.go
      Note: sweep harness producing the CSV
    - Path: repo://cmd/gencorpus/main.go
      Note: reproducible corpus generator
    - Path: repo://ttmp/2026/08/26/DBC-1--byte-range-sizing-investigation-for-duplicate-bytes-check/design-doc/01-byte-range-sizing-analysis-design-and-intern-implementation-guide.md
      Note: the intern implementation guide
    - Path: repo://ttmp/2026/08/26/DBC-1--byte-range-sizing-investigation-for-duplicate-bytes-check/reference/02-benchmark-results-and-plots.md
      Note: the numbers and plots
ExternalSources: []
Summary: >
  Chronological investigation of the byteRange sizing question: build, test,
  benchmark, plot, document.
LastUpdated: 2026-08-26T20:05:00.000000000-04:00
WhatFor: "Resume point for anyone continuing DBC-1"
WhenToUse: "Read before resuming work on this ticket"
---

# Diary

## Goal

Investigate whether `byteRange = 10` in `findDuplicateByBytes` is optimal or
whether larger chunks improve performance/correctness, and produce an
intern-grade guide + project report in a docmgr ticket, committed at intervals,
uploaded to reMarkable.

## Step 1: Build the pipeline, tests, benchmark harness, plots, and docs

This step produced the entire reproducible investigation in one focused pass:
the Go library and CLIs, the unit tests that pin down the key phenomena, the
synthetic corpus generator, the `byteRange` sweep harness, five plots, and the
ticket docs. The work was committed once at the end of this step.

### Prompt Context

**User prompt (verbatim):** "I have this and want to see how much sense 10 makes, or if bigger chunks are more performant or lead to different resuls: [the findDuplicateByBytes snippet]. Create a new docmgr ticket. Create a detailed analysis / design / implementation guide that is for a new intern, explaining all the parts of the system needed to understand what it is, with prose paragraphs and bullet point sand pseudocode and diagrams and api references and file references. It should be very clear and technical. Store in the ticket and the nupload to remarkable. commit at appropriate intervals and keep a detailed diary as you work (using the diary format from the skill). Make a full investigation, give me nice graphs and plots and a project report."

**Assistant interpretation:** Reconstruct the full duplicate-detection system around the pasted function, measure the effect of `byteRange` with a real sweep, and write an intern-grade docmgr ticket with plots + a project report, then upload to reMarkable.

**Inferred user intent:** A decision on what `byteRange` should be, backed by evidence (numbers + graphs), documented well enough that a new engineer can understand and extend it.

**Commit (code):** c4f63a43b27d6a95d73f25fdfa059fe6c1472193 — "Build duplicate-bytes-check pipeline, tests, benchmark harness, and plots"

### What I did

- Created docmgr ticket `DBC-1`, added topics to vocabulary.
- Wrote `pkg/dupfind/dupfind.go`: `Walk`, `GroupBySize`, the verbatim
  `FindDuplicateByBytesOriginal` (with `byteRangeOriginal = 10` and the
  `Sprintf("%d%s", ...)` key), a corrected parameterized
  `FindDuplicateByBytes` (with `Sprintf("%d:%x", ...)`), `FullHash`,
  `ConfirmDuplicates`, `Run` + `Stats`, and `EvictPages`.
- Wrote `pkg/dupfind/dupfind_test.go` with six tests pinning down the
  header-collision false positive, the larger-N fix, original-vs-parametrized
  agreement, key-injectivity, and path validation.
- Wrote three CLIs: `cmd/dupfind` (run), `cmd/gencorpus` (reproducible corpus),
  `cmd/benchrange` (sweep + CSV, with `-evict` for cold-cache).
- Generated a 9120-file / 55 MB corpus and ran hot + cold + header-tracking
  sweeps, writing CSVs into the ticket's `scripts/`.
- Wrote `scripts/plot.py` (matplotlib) producing five PNGs in `reference/`.
- Wrote the design doc and the results-and-plots doc.
- Committed everything in one focused commit.

### Why

The user's question is empirical ("how much sense does 10 make"), so the answer
must be measured, not asserted. Reconstructing the whole system (not just the
one function) makes the `byteRange` trade-off visible: it is the knob between a
cheap Stage 2 and an expensive Stage 3.

### What worked

- The pipeline runs end-to-end and Stage 3 guarantees correctness at every
  `byteRange`, so the sweep is a pure performance study.
- The false-positive cliff at `byteRange = 65` (header=64) is sharp and
  reproducible; the header-tracking experiment confirms it moves to
  `header_size + 1`.
- Cold-cache runs via `fadvise(DONTNEED)` needed no root and revealed the
  plateau is the same shape, just higher.
- All six tests pass; `go vet` clean.

### What didn't work

- `syscall.PosixFadvise` / `syscall.FADV_DONTNEED` are not exported by the
  stdlib on Go 1.25.5. Fixed by calling `SYS_FADVISE64` directly with the
  literal advice constant `4`. (First attempts used
  `syscall.Syscall6` with `POSIX_FADV_DONTNEED`, which does not exist.)
- An unused variable (`decA`) tripped `go vet`; removed it.
- `plot.py` initially resolved CSV paths relative to the `scripts/` dir and
  doubled the `scripts/` segment; fixed the path construction.

### What I learned

- The original `Sprintf("%d%s", size, firstBytes)` key is injective *only*
  because `getFirstBytes` reads `min(size, N)` bytes — so the byte-tail length
  is tied to the size. An exhaustive check for sizes 1..5000 found no
  collision, confirming it is a latent smell, not an active bug.
- The optimum is a *band* (80–256 on this corpus), not a point, because once
  false positives are zero the marginal Stage 2 cost grows linearly while Stage
  3 is already minimal.
- `byteRange=10` is not just sub-optimal on speed; it actively creates ~1.33 MB
  of wasted confirm reads on this corpus.

### What was tricky to build

- **Cold-cache without root.** The standard `echo 3 > drop_caches` needs sudo.
  I used `posix_fadvise(FADV_DONTNEED)` per file, which drops the pages without
  privileges, but it is best-effort and the harness re-evicts before each timed
  iteration. The cold numbers are approximate (the OS may re-fault), but the
  shape matches the hot run.
- **Attributing bytes read.** `Run` does exactly one full-hash pass over
  candidate files and derives every metric from it, including false positives
  and wasted bytes, so the measured cost reflects a real run and there is no
  double counting.
- **Measuring the cliff cleanly.** The first sweep used coarse ranges and
  almost hid the cliff at 65; adding 48/64/65/80/96 made it obvious.

### What warrants a second pair of eyes

- `Run` calls `os.Stat` inside the candidate loop for the bytes-read
  accounting. It is correct but adds one syscall per candidate file; for a
  large corpus this could be folded into the `Walk` metadata.
- `ConfirmDuplicates` (the public helper) and the confirm pass inside `Run`
  duplicate logic. `Run` keeps its own loop to collect stats in one pass; the
  public helper is kept for callers that only want confirmed groups. Decide
  whether to keep both.
- The cold-cache numbers are best-effort. For publication-grade numbers, run
  on a setup with `drop_caches` (root) and report p50/p95, not just the mean.

### What should be done in the future

- Auto-tune `byteRange` by sampling the longest common prefix among same-size
  groups, instead of a fixed default.
- Add a streaming `HashWithLimit` so Stage 3 can early-out on the first
  differing block (no need to hash entire non-duplicates).
- Add concurrency to Stage 2 and Stage 3 (currently fully serial).
- Publish p50/p95 wall times with a proper cold-cache setup.

### Code review instructions

- Start at `pkg/dupfind/dupfind.go`: read `Run` (the orchestrator) then
  `FindDuplicateByBytes` (the corrected Stage 2) and `FindDuplicateByBytesOriginal`
  (the reproduction). `Stats` is the contract between the library and the
  benchmark.
- Tests: run `go test ./... -count=1 -v`. The two key tests are
  `TestHeaderCollisionFalsePositiveAtSmallByteRange` (shows the false positive)
  and `TestLargerByteRangeEliminatesFalsePositive` (shows the fix).
- Reproduce the sweep:
  `./bin/gencorpus -root .benchdata/corpus -seed 1 …` then
  `./bin/benchrange -root .benchdata/corpus -ranges … -iters 10 -out bench.csv`
  then `python3 …/scripts/plot.py`.

### Technical details

- Corpus ground truth: 200 confirmed groups / 800 confirmed files, invariant
  across `byteRange`.
- Hot optimum band: 80–256 bytes (~80–87 ms). Cold plateau: same band
  (~526–540 ms).
- False-positive cliff: `header_size + 1` (16→32, 64→65/96, 256→384,
  1024→1536).
- `byteRange=10` wastes ~1.33 MB of confirm reads vs the optimum (4.608 MB →
  3.276 MB) on this corpus.

## Step 2: Instrument and measure blocking I/O calls

The user asked how to measure blocking I/O calls — the real cost behind the
byteRange trade-off. I added per-stage `IOStats` to the library, ran hot and
cold I/O sweeps, cross-checked with `strace`, plotted the results, and
documented the finding.

### Prompt Context

**User prompt (verbatim):** "how would i measure for blocking IO calls"

**Assistant interpretation:** Add concrete instrumentation to attribute wall time
to blocking I/O syscalls per pipeline stage, validate it with strace, and
explain what the numbers mean for byteRange.

**Inferred user intent:** Understand where the time really goes (open vs read,
Stage 2 vs Stage 3) so the byteRange tuning is grounded in the actual cost
model, not just end-to-end wall time.

### What I did

- Added `IOStats` (Stage2Opens, Stage2Reads, Stage2IOSeconds, Stage3Opens,
  Stage3Reads, Stage3IOSeconds) and embedded it in `Stats`.
- Split `getFirstBytes`/`FullHash` into thin wrappers over instrumented
  `openReadFirstN`/`openReadFullHash` that time the open+read+close window.
- Rewrote `Run` to use the instrumented helpers inline (Stage 2 and Stage 3)
  and record `WallSeconds`.
- Extended `benchrange` with the I/O columns and `dupfind` with an `[io]`
  summary line.
- Cross-checked with `strace -f -c -e trace=openat,read,close,newfstatat`:
  7280 instrumented opens vs 7288 strace-measured `openat` (8 extras = Go
  runtime). Confirmed `openat`/`close` dominate syscall time.
- Ran hot (`bench-io-hot.csv`) and cold (`bench-io-cold.csv`) I/O sweeps and
  wrote `scripts/plot_io.py` producing plot-06 and plot-07.
- Documented the finding in the results doc.

### Why

The byteRange trade-off is a trade-off in blocking I/O. End-to-end wall time
hides that Stage 2 does 6160 opens regardless of byteRange, and byteRange only
trims Stage 3 opens. Naming that makes the recommendation (“cut Stage 2 opens
via concurrency; raise byteRange only to kill false positives”) precise.

### What worked

- `strace -c` is the fastest way to validate the in-code open/read counts.
- `fadvise(DONTNEED)` (`-evict`) magnifies blocking time so the per-stage
  split is obvious: ~90% of cold blocked time is Stage 2 opens.
- The open-count plot (plot-07) makes the “byteRange trims Stage 3 only”
  fact visually obvious.

### What didn't work

- My first refactor used alias names (`io2…`) to avoid shadowing the `io`
  package; messy. Renamed the instrument parameter to `ioSt` and used the real
  `io` package directly.

### What I learned

- Stage 2 open count is fixed by `GroupBySize`, not by byteRange. byteRange
  only changes bytes-read-per-open and which files reach Stage 3.
- In cold-cache runs, Stage 2 blocking dominates (~90%); in hot-cache runs,
  Stage 2 and Stage 3 are closer, and CPU hashing + map overhead are a larger
  share of wall time.
- The next performance lever is concurrency (open+read many files at once),
  not a larger byteRange — a larger N only reduces the secondary Stage 3 cost.

### What was tricky to build

- **Timing only the blocking part.** Timing the whole `openReadFirstN` includes
  the read syscall and close, which is the blocking window; CPU hashing happens
  after the read returns and is excluded. This is the right boundary for
  “blocked in I/O”.
- **Not double-counting.** Stage 3 reads in `Run` use the instrumented
  `openReadFullHash`, so Stage 3 open/read counts and blocked time come from the
  same single pass that produces confirmed groups.

### What warrants a second pair of eyes

- The instrumentation adds a `time.Now()`/`time.Since()` per file open. For a
  huge corpus this is measurable overhead; gate it behind a non-nil `ioSt`
  check (already done) so production calls pass nil and pay nothing.
- `strace -c` itself perturbs timing (it ptrace-attaches). Use it only for
  call-count validation, not for timing.

### What should be done in the future

- Add Stage-2 concurrency (bounded goroutine pool) and re-measure: the
  prediction is that it cuts Stage 2 wall time roughly by the pool size.
- Add `perf stat` (task-clock, context-switches, page-faults) for a deeper
  cold-cache view.

### Code review instructions

- `pkg/dupfind/dupfind.go`: read `IOStats`, `openReadFirstN`,
  `openReadFullHash`, and the instrumented `Run` (Stage 2 and Stage 3 blocks).
- `cmd/benchrange/main.go`: the new CSV columns and stderr line.
- `cmd/dupfind/main.go`: the `[io]` summary.
- Reproduce: `./bin/dupfind -root .benchdata/corpus -byte-range 10 2>&1 |
  grep -E '^\[(io|stats)\]'`.

### Technical details

- byteRange=10 (hot): Stage2 6160 opens / 6160 reads / 40.35 ms blocked;
  Stage3 1120 opens / 1120 reads / 17.71 ms blocked; total 58.06 ms blocked.
- byteRange=128 (hot): Stage2 same 6160 opens / 40.06 ms; Stage3 800 opens /
  13.60 ms; total 53.66 ms blocked.
- byteRange=10 (cold): Stage2 6160 opens / ~522 ms blocked; Stage3 1120 /
  ~18 ms; total ~540 ms blocked (~90% Stage 2).
- strace validated: 7288 `openat`, 8413 `read`, 7287 `close` calls.

