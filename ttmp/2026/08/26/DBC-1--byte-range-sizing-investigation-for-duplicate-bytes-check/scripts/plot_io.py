#!/usr/bin/env python3
"""Plot the per-stage blocking-I/O results for ticket DBC-1 (Step 2).

Reads bench-io-hot.csv and bench-io-cold.csv and writes:
  plot-06-io-blocked-time.png   stacked stage2/stage3 blocked time (hot + cold)
  plot-07-io-open-counts.png    open-call counts per stage vs byteRange
"""
import csv
import os
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt

HERE = os.path.dirname(os.path.abspath(__file__))
REF = os.path.join(HERE, "..", "reference")
os.makedirs(REF, exist_ok=True)


def load(path):
    with open(path) as f:
        return list(csv.DictReader(f))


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


hot = load(os.path.join(HERE, "bench-io-hot.csv"))
cold = load(os.path.join(HERE, "bench-io-cold.csv"))

# ---------------------------------------------------------------------------
# Plot 6: stacked blocked time (stage2 + stage3), hot and cold
# ---------------------------------------------------------------------------
fig, axes = plt.subplots(1, 2, figsize=(13, 5), sharey=False)
for ax, rows, title in [(axes[0], hot, "hot (page cache warm)"),
                        (axes[1], cold, "cold (pages evicted)")]:
    br = [to_int(r["byte_range"]) for r in rows]
    s2 = [to_float(r["stage2_io_ms"]) for r in rows]
    s3 = [to_float(r["stage3_io_ms"]) for r in rows]
    ax.bar(br, s2, width=0.08, label="Stage 2 blocked (first-N-bytes opens)",
           color="darkorange", align="center")
    ax.bar(br, s3, bottom=s2, width=0.08, label="Stage 3 blocked (full-hash opens)",
           color="seagreen", align="center")
    ax.set_xscale("log")
    ax.set_xlabel("byteRange  [log scale]")
    ax.set_ylabel("wall time blocked in I/O syscalls (ms)")
    ax.set_title(f"Blocking I/O time by stage — {title}")
    ax.axvline(10, color="red", ls=":", lw=2, label="byteRange=10")
    ax.grid(True, which="both", ls=":", alpha=0.4, axis="y")
    ax.legend(fontsize=8)
save(fig, "plot-06-io-blocked-time.png")

# ---------------------------------------------------------------------------
# Plot 7: open-call counts per stage vs byteRange (hot)
# ---------------------------------------------------------------------------
fig, ax = plt.subplots(figsize=(9, 5))
br = [to_int(r["byte_range"]) for r in hot]
s2o = [to_int(r["stage2_opens"]) for r in hot]
s3o = [to_int(r["stage3_opens"]) for r in hot]
ax.plot(br, s2o, "o-", color="darkorange", lw=2, ms=6,
        label="Stage 2 opens (every size-grouped file)")
ax.plot(br, s3o, "s-", color="seagreen", lw=2, ms=6,
        label="Stage 3 opens (candidate files only)")
ax.set_xscale("log")
ax.set_yscale("log")
ax.set_xlabel("byteRange  [log scale]")
ax.set_ylabel("openat() call count  [log scale]")
ax.set_title("Blocking open() calls per stage: Stage 2 is constant, byteRange only trims Stage 3")
ax.axvline(10, color="red", ls=":", lw=2, label="byteRange=10")
ax.grid(True, which="both", ls=":", alpha=0.4)
ax.legend()
save(fig, "plot-07-io-open-counts.png")

print("done")
