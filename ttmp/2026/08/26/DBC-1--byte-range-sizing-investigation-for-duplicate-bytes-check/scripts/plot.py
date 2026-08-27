#!/usr/bin/env python3
"""Plot the byteRange sweep results for ticket DBC-1.

Reads the CSVs produced by cmd/benchrange and writes PNG plots into the
ticket's reference/ directory (next to the results doc).
"""
import csv
import os
import sys
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
import numpy as np

TICKET = os.path.dirname(os.path.abspath(__file__))
REF = os.path.join(TICKET, "..", "reference")
os.makedirs(REF, exist_ok=True)


def load(path):
    rows = []
    with open(path) as f:
        for r in csv.DictReader(f):
            rows.append(r)
    return rows


def to_int(s):
    return int(float(s))


def to_float(s):
    return float(s)


def save(fig, name):
    out = os.path.join(REF, name)
    fig.tight_layout()
    fig.savefig(out, dpi=130)
    print("wrote", out)
    plt.close(fig)


# ---------------------------------------------------------------------------
# Plot 1: wall time vs byteRange (hot + cold)
# ---------------------------------------------------------------------------
hot = load(os.path.join(TICKET, "bench-sweep.csv"))
cold = load(os.path.join(TICKET, "bench-sweep-cold.csv"))

fig, ax = plt.subplots(figsize=(9, 5))
ax.plot([to_int(r["byte_range"]) for r in hot], [to_float(r["wall_ms"]) for r in hot],
        "o-", label="hot (page cache warm)", lw=2, ms=5)
ax.plot([to_int(r["byte_range"]) for r in cold], [to_float(r["wall_ms"]) for r in cold],
        "s-", label="cold (pages evicted)", lw=2, ms=5)
ax.axvline(10, color="red", ls=":", lw=2, label="byteRange=10 (current)")
ax.set_xscale("log")
ax.set_xlabel("byteRange (leading bytes read)  [log scale]")
ax.set_ylabel("wall time per run (ms, avg of N iters)")
ax.set_title("End-to-end pipeline wall time vs byteRange")
ax.grid(True, which="both", ls=":", alpha=0.5)
ax.legend()
save(fig, "plot-01-wall-time.png")

# ---------------------------------------------------------------------------
# Plot 2: false positives + candidate files vs byteRange (hot)
# ---------------------------------------------------------------------------
fig, ax1 = plt.subplots(figsize=(9, 5))
br = [to_int(r["byte_range"]) for r in hot]
fp = [to_int(r["false_positives"]) for r in hot]
cf = [to_int(r["candidate_files"]) for r in hot]
ax1.plot(br, fp, "o-", color="crimson", lw=2, ms=5, label="false-positive candidate groups")
ax1.set_xlabel("byteRange  [log scale]")
ax1.set_ylabel("false-positive candidate groups", color="crimson")
ax1.tick_params(axis="y", labelcolor="crimson")
ax1.set_xscale("log")
ax2 = ax1.twinx()
ax2.plot(br, cf, "s--", color="steelblue", lw=2, ms=5, label="candidate files (reach full hash)")
ax2.set_ylabel("candidate files (confirm-stage work)", color="steelblue")
ax2.tick_params(axis="y", labelcolor="steelblue")
ax1.axvline(10, color="red", ls=":", lw=2)
ax1.set_title("Correctness cost of small byteRange: false positives & confirm work")
ax1.grid(True, which="both", ls=":", alpha=0.5)
save(fig, "plot-02-false-positives.png")

# ---------------------------------------------------------------------------
# Plot 3: bytes read breakdown vs byteRange (hot)
# ---------------------------------------------------------------------------
fig, ax = plt.subplots(figsize=(9, 5))
fb = [to_int(r["first_bytes_read"]) / 1e6 for r in hot]
br2 = [to_int(r["bytes_read"]) / 1e6 for r in hot]
ax.plot(br, fb, "o-", color="darkorange", lw=2, ms=5, label="first-bytes stage (read N per size-grouped file)")
ax.plot(br, br2, "s-", color="seagreen", lw=2, ms=5, label="confirm stage (full hash of candidate files)")
ax.set_xscale("log")
ax.set_xlabel("byteRange  [log scale]")
ax.set_ylabel("bytes read (MB)")
ax.set_title("Where the work goes: first-bytes stage vs confirm stage")
ax.grid(True, which="both", ls=":", alpha=0.5)
ax.axvline(10, color="red", ls=":", lw=2, label="byteRange=10")
ax.legend()
save(fig, "plot-03-bytes-read.png")

# ---------------------------------------------------------------------------
# Plot 4: header sweep — false positives vs byteRange, one line per header size
# ---------------------------------------------------------------------------
fig, ax = plt.subplots(figsize=(9, 5))
for H in (16, 64, 256, 1024):
    rows = load(os.path.join(TICKET, f"bench-header-{H}.csv"))
    ax.plot([to_int(r["byte_range"]) for r in rows],
            [to_int(r["false_positives"]) for r in rows],
            "o-", lw=2, ms=5, label=f"header size = {H} B")
    # mark the header size
    ax.axvline(H, color=ax.get_lines()[-1].get_color(), ls=":", alpha=0.5)
ax.set_xscale("log")
ax.set_xlabel("byteRange  [log scale]")
ax.set_ylabel("false-positive candidate groups")
ax.set_title("The false-positive cliff tracks the longest common header")
ax.grid(True, which="both", ls=":", alpha=0.5)
ax.legend()
save(fig, "plot-04-header-sweep.png")

# ---------------------------------------------------------------------------
# Plot 5: combined decision chart (wall time hot, annotated optimum)
# ---------------------------------------------------------------------------
fig, ax = plt.subplots(figsize=(9, 5))
ax.plot(br, [to_float(r["wall_ms"]) for r in hot], "o-", lw=2, ms=5, color="black")
# shade optimum band 80..256
ax.axvspan(80, 256, color="green", alpha=0.15, label="optimum band (80–256 B)")
ax.axvline(10, color="red", ls=":", lw=2, label="byteRange=10 (current)")
ax.set_xscale("log")
ax.set_xlabel("byteRange  [log scale]")
ax.set_ylabel("wall time (ms, hot cache)")
ax.set_title("Recommendation: byteRange ~80–256 beats 10 on speed AND correctness")
ax.grid(True, which="both", ls=":", alpha=0.5)
ax.legend()
save(fig, "plot-05-recommendation.png")

print("done")
