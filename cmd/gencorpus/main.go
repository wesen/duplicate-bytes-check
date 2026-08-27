// Command gencorpus builds a synthetic, reproducible file corpus with known
// duplication structure so the byteRange sweep has something realistic to
// measure. The corpus has three populations that stress different byteRange
// values:
//
//   - true duplicates: exact copies of the same content (same size, same bytes).
//   - unique files: random content, distinct (collision-free at any byteRange).
//   - header-collision files: files that share a long common header but differ
//     later in the body. These are the files that PUNISH small byteRange: a
//     small byteRange groups them as candidate duplicates (false positives),
//     forcing expensive full-content hashes; a byteRange past the header
//     separates them cheaply.
//
// Usage:
//
//	gencorpus -root <dir> -seed 1 -unique 8000 -dup-groups 200 -dup-copies 4 \
//	          -header-groups 40 -header-size 64 -body-size 4096
package main

import (
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
)

func main() {
	root := flag.String("root", "", "output corpus root (created if missing)")
	seed := flag.Int64("seed", 1, "RNG seed for reproducibility")
	unique := flag.Int("unique", 8000, "number of unique random files")
	dupGroups := flag.Int("dup-groups", 200, "number of true-duplicate groups")
	dupCopies := flag.Int("dup-copies", 4, "copies per true-duplicate group")
	dupSize := flag.Int("dup-size", 4096, "size of each true-duplicate file")
	headerGroups := flag.Int("header-groups", 40, "number of header-collision groups")
	headerMembers := flag.Int("header-members", 8, "files per header-collision group (distinct bodies, shared header)")
	headerSize := flag.Int("header-size", 64, "shared header length")
	bodySize := flag.Int("body-size", 4096, "per-file body length after the header")
	flag.Parse()

	if *root == "" {
		fmt.Fprintln(os.Stderr, "gencorpus: -root is required")
		os.Exit(2)
	}
	if err := os.MkdirAll(*root, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	rng := rand.New(rand.NewSource(*seed))
	total := 0

	// Unique random files.
	udir := filepath.Join(*root, "unique")
	_ = os.MkdirAll(udir, 0o755)
	for i := 0; i < *unique; i++ {
		buf := make([]byte, 256+rng.Intn(8192))
		rng.Read(buf)
		if err := os.WriteFile(filepath.Join(udir, fmt.Sprintf("u_%05d.bin", i)), buf, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		total++
	}

	// True-duplicate groups.
	ddir := filepath.Join(*root, "dups")
	_ = os.MkdirAll(ddir, 0o755)
	for g := 0; g < *dupGroups; g++ {
		buf := make([]byte, *dupSize)
		rng.Read(buf)
		for c := 0; c < *dupCopies; c++ {
			if err := os.WriteFile(filepath.Join(ddir, fmt.Sprintf("d_%04d_%02d.bin", g, c)), buf, 0o644); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			total++
		}
	}

	// Header-collision groups: shared header, distinct bodies.
	hdir := filepath.Join(*root, "headers")
	_ = os.MkdirAll(hdir, 0o755)
	for g := 0; g < *headerGroups; g++ {
		header := make([]byte, *headerSize)
		rng.Read(header)
		// Every member shares the same header but gets a distinct body of the
		// SAME length, so they all share the same size too. This is the worst
		// case for small byteRange: size matches AND first-N bytes match.
		for m := 0; m < *headerMembers; m++ {
			body := make([]byte, *bodySize)
			rng.Read(body)
			full := append(append([]byte{}, header...), body...)
			if err := os.WriteFile(filepath.Join(hdir, fmt.Sprintf("h_%04d_%02d.bin", g, m)), full, 0o644); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			total++
		}
	}

	fmt.Fprintf(os.Stderr, "gencorpus: wrote %d files under %s (seed=%d)\n", total, *root, *seed)
}
