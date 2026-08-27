// Command benchrange sweeps a list of byteRange values over a corpus and
// reports per-value pipeline stats + wall time, averaged over a number of
// iterations, as CSV. Output columns:
//
//	byte_range,wall_ms,first_bytes_read,bytes_read,files,size_groups,
//	candidate_groups,candidate_files,confirmed_groups,confirmed_files,
//	false_positives,wasted_full_hash_bytes,iterations
//
// To reduce page-cache noise we warm the cache with one iteration, then time
// the requested number of iterations. For cold-cache numbers drop the cache
// between runs (e.g. `echo 3 | sudo tee /proc/sys/vm/drop_caches`) per
// iteration.
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gitlab.com/manuel/duplicate-bytes-check/pkg/dupfind"
)

func main() {
	root := flag.String("root", "", "corpus root (absolute recommended)")
	ranges := flag.String("ranges", "1,2,4,8,10,16,32,64,128,256,512,1024,2048,4096,8192", "comma-separated byteRange values")
	iters := flag.Int("iters", 3, "timed iterations per byteRange (after 1 warmup)")
	out := flag.String("out", "bench.csv", "output CSV path")
	evict := flag.Bool("evict", false, "evict page cache before each timed iteration (cold-cache approximation)")
	flag.Parse()

	if *root == "" {
		fmt.Fprintln(os.Stderr, "benchrange: -root is required")
		os.Exit(2)
	}
	abs, err := filepath.Abs(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	values, err := parseRanges(*ranges)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	f, err := os.Create(*out)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()
	w := csv.NewWriter(f)
	defer w.Flush()

	header := []string{
		"byte_range", "wall_ms", "first_bytes_read", "bytes_read",
		"files", "size_groups", "candidate_groups", "candidate_files",
		"confirmed_groups", "confirmed_files", "false_positives",
		"wasted_full_hash_bytes", "iterations",
	}
	if err := w.Write(header); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	for _, br := range values {
		// Warmup (untimed) to populate the page cache.
		if _, _, err := dupfind.Run(abs, br); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		var ms float64
		var st dupfind.Stats
		for i := 0; i < *iters; i++ {
			if *evict {
				dupfind.EvictPages(abs)
			}
			t0 := time.Now()
			_, s, err := dupfind.Run(abs, br)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			ms += float64(time.Since(t0).Microseconds()) / 1000.0
			st = s
		}
		avg := ms / float64(*iters)
		row := []string{
			strconv.Itoa(br),
			fmt.Sprintf("%.3f", avg),
			strconv.FormatInt(st.FirstBytesRead, 10),
			strconv.FormatInt(st.BytesRead, 10),
			strconv.Itoa(st.NumFiles),
			strconv.Itoa(st.NumSizeGroups),
			strconv.Itoa(st.NumCandidates),
			strconv.Itoa(st.NumCandidateFiles),
			strconv.Itoa(st.NumConfirmedGroups),
			strconv.Itoa(st.NumConfirmedFiles),
			strconv.Itoa(st.FalsePositives),
			strconv.FormatInt(st.WastedFullHashBytes, 10),
			strconv.Itoa(*iters),
		}
		if err := w.Write(row); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "byte_range=%-6d wall=%.2fms candGroups=%d candFiles=%d falsePos=%d firstBytes=%d bytesRead=%d\n",
			br, avg, st.NumCandidates, st.NumCandidateFiles, st.FalsePositives, st.FirstBytesRead, st.BytesRead)
	}
}

func parseRanges(s string) ([]int, error) {
	parts := strings.Split(s, ",")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		v, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return nil, fmt.Errorf("invalid range %q: %w", p, err)
		}
		if v < 1 {
			return nil, fmt.Errorf("range %d must be >= 1", v)
		}
		out = append(out, v)
	}
	return out, nil
}
