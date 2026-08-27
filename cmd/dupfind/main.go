// Command dupfind runs the full duplicate-detection pipeline on a directory
// and prints the confirmed duplicate groups.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"gitlab.com/manuel/duplicate-bytes-check/pkg/dupfind"
)

func main() {
	root := flag.String("root", ".", "directory to scan (absolute recommended)")
	byteRange := flag.Int("byte-range", 10, "number of leading bytes to read in the first-bytes stage")
	flag.Parse()

	abs, err := filepath.Abs(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	confirmed, st, err := dupfind.Run(abs, *byteRange)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	keys := make([]string, 0, len(confirmed))
	for k := range confirmed {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		group := confirmed[k]
		short := k
		if len(short) > 8 {
			short = short[:8]
		}
		fmt.Printf("group %s (%d files):\n", short, len(group))
		for _, p := range group {
			fmt.Printf("  %s\n", p)
		}
	}
	fmt.Fprintf(os.Stderr, "\n[stats] files=%d sizeGroups=%d candidates=%d candidateFiles=%d confirmedGroups=%d confirmedFiles=%d falsePositives=%d firstBytesRead=%d bytesRead=%d\n",
		st.NumFiles, st.NumSizeGroups, st.NumCandidates, st.NumCandidateFiles,
		st.NumConfirmedGroups, st.NumConfirmedFiles, st.FalsePositives,
		st.FirstBytesRead, st.BytesRead)
	fmt.Fprintf(os.Stderr, "[io]    stage2: %d opens / %d reads, %.3f ms blocked | stage3: %d opens / %d reads, %.3f ms blocked | total blocked: %.3f ms (wall %.3f ms)\n",
		st.Stage2Opens, st.Stage2Reads, st.Stage2IOSeconds*1000,
		st.Stage3Opens, st.Stage3Reads, st.Stage3IOSeconds*1000,
		st.TotalIOSeconds()*1000, st.WallSeconds*1000)
}
