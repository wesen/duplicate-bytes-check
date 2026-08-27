// Package dupfind implements a multi-stage duplicate-file detector.
//
// The pipeline is:
//
//	Walk(root)              -> []FileMeta{path,size}
//	GroupBySize(files)       -> map[size][]paths   (only sizes shared by >1 file)
//	FindDuplicateByBytes()  -> map[key][]paths    (same size + same first N bytes)
//	ConfirmDuplicates()     -> map[hash][]paths   (full-content hash, ground truth)
//
// The interesting tuning knob is the "first N bytes" stage: how many leading
// bytes should be read before two same-sized files are considered candidate
// duplicates and escalated to a full-content hash? That value is `byteRange`.
package dupfind

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// FileMeta is the minimal per-file record produced by Walk.
type FileMeta struct {
	Path string
	Size int64
}

// ErrPathNotAbs is returned when a caller passes a relative base path.
var ErrPathNotAbs = errors.New("base path must be absolute")

// pathNotAbs mirrors the error type used in the original snippet so that the
// reproduced behaviour stays byte-for-byte compatible.
type pathNotAbs struct{ path string }

func (e *pathNotAbs) Error() string { return fmt.Sprintf("path not absolute: %s", e.path) }

// Walk recursively lists regular files under root. It returns FileMeta for
// every regular file (symlinks and directories are skipped).
func Walk(root string) ([]FileMeta, error) {
	var files []FileMeta
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		// Skip symlinks and other non-regular files.
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		files = append(files, FileMeta{Path: path, Size: info.Size()})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return files, nil
}

// GroupBySize groups files by size and keeps only sizes that appear more than
// once. A unique size can never be a duplicate, so it is dropped early. The
// returned map is the input to FindDuplicateByBytes.
func GroupBySize(files []FileMeta) map[int64][]string {
	bySize := make(map[int64][]string)
	for _, f := range files {
		bySize[f.Size] = append(bySize[f.Size], f.Path)
	}
	for size, paths := range bySize {
		if len(paths) < 2 {
			delete(bySize, size)
		}
	}
	return bySize
}

// byteRangeOriginal is the hardcoded value from the user's original snippet.
const byteRangeOriginal = 10

// getFirstBytes reads the first n bytes of the file at path. If the file is
// shorter than n bytes it returns the whole file content (the hash stage will
// still distinguish it correctly because the size is part of the group key).
func getFirstBytes(path string, n int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	buf := make([]byte, n)
	// io.ReadFull returns io.ErrUnexpectedEOF when fewer than n bytes are read;
	// for our keying purposes that is fine, so trim the buffer to what we got.
	nr, err := io.ReadFull(f, buf)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return nil, err
	}
	return buf[:nr], nil
}

// FindDuplicateByBytesOriginal is a faithful reproduction of the user's
// original function. It uses the hardcoded byteRange=10 and the exact
// fmt.Sprintf("%d%s", size, firstBytes) key construction.
//
// It is kept verbatim (including its known separator-collision bug, see the
// design doc) so that tests can demonstrate the bug and benchmarks can compare
// against the fixed version.
func FindDuplicateByBytesOriginal(basePath string, duplicateBySize map[int64][]string) (map[string][]string, error) {
	if !filepath.IsAbs(basePath) {
		return nil, &pathNotAbs{path: basePath}
	}

	filesByBytes := make(map[string][]string)

	for size, paths := range duplicateBySize {
		for _, path := range paths {
			firstBytes, err := getFirstBytes(filepath.Join(basePath, path), byteRangeOriginal)
			if err != nil {
				return nil, err
			}

			// Create a unique key with size and first bytes, so we don't match
			// two files that have the same firstBytes but different size.
			//
			// BUG: this concatenation is unseparated. size=12 + bytes="3" yields
			// "123", which collides with size=1 + bytes="23". See design doc
			// section "Key construction".
			key := fmt.Sprintf("%d%s", size, firstBytes)

			files, ok := filesByBytes[key]
			if !ok {
				filesByBytes[key] = []string{path}
				continue
			}
			filesByBytes[key] = append(files, path)
		}
	}

	for firstBytes, paths := range filesByBytes {
		if len(paths) != 1 {
			continue
		}
		delete(filesByBytes, firstBytes)
	}

	return filesByBytes, nil
}

// FindDuplicateByBytes is the parameterized, corrected version. byteRange
// controls how many leading bytes are read. The key uses a safe separator so
// that size and bytes cannot be confused (see FindDuplicateByBytesOriginal for
// the bug this fixes).
func FindDuplicateByBytes(basePath string, duplicateBySize map[int64][]string, byteRange int) (map[string][]string, error) {
	if !filepath.IsAbs(basePath) {
		return nil, &pathNotAbs{path: basePath}
	}
	if byteRange < 1 {
		return nil, fmt.Errorf("byteRange must be >= 1, got %d", byteRange)
	}

	filesByBytes := make(map[string][]string)

	for size, paths := range duplicateBySize {
		for _, path := range paths {
			firstBytes, err := getFirstBytes(path, byteRange)
			if err != nil {
				return nil, err
			}
			// Safe key: hex-encode the bytes and separate size with ':' so the
			// size field cannot bleed into the byte field.
			key := fmt.Sprintf("%d:%x", size, firstBytes)

			files, ok := filesByBytes[key]
			if !ok {
				filesByBytes[key] = []string{path}
				continue
			}
			filesByBytes[key] = append(files, path)
		}
	}

	for key, paths := range filesByBytes {
		if len(paths) < 2 {
			delete(filesByBytes, key)
		}
	}

	return filesByBytes, nil
}

// EvictPages hints the kernel to drop cached pages for every regular file
// under root. It uses posix_fadvise(POSIX_FADV_DONTNEED) so it does NOT need
// root (unlike echo 3 > /proc/sys/vm/drop_caches). This lets the benchmark
// approximate a cold-cache run without privileges. Best-effort: errors are
// ignored because fadvise may fail on some filesystems.
func EvictPages(root string) {
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d == nil || d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		// Evict the whole file (length 0 => to end of file).
		_ = syscallPosixFadvise(f.Fd())
		f.Close()
		return nil
	})
}

// FullHash returns the hex-encoded SHA-256 of the entire file at path. This is
// the ground-truth stage: two files are true duplicates iff their full hash and
// size are equal.
func FullHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ConfirmDuplicates takes the candidate groups from FindDuplicateByBytes and
// resolves them to ground truth with a full-content hash. It returns only
// groups that are true duplicates (same size + same full hash).
func ConfirmDuplicates(candidates map[string][]string) (map[string][]string, error) {
	confirmed := make(map[string][]string)
	for _, paths := range candidates {
		if len(paths) < 2 {
			continue
		}
		byHash := make(map[string][]string)
		for _, path := range paths {
			h, err := FullHash(path)
			if err != nil {
				return nil, err
			}
			byHash[h] = append(byHash[h], path)
		}
		for h, group := range byHash {
			if len(group) < 2 {
				continue
			}
			confirmed[h] = append(confirmed[h], group...)
		}
	}
	return confirmed, nil
}

// Stats records per-stage accounting for one run. It lets the benchmark
// harness attribute time and work to each stage and count false positives.
type Stats struct {
	ByteRange           int     // N used in the first-bytes stage
	NumFiles            int     // total files walked
	NumSizeGroups       int     // sizes shared by >1 file
	NumCandidates       int     // groups surviving the first-bytes stage
	NumCandidateFiles   int     // files inside candidate groups
	NumConfirmedGroups  int     // true duplicate groups after full hash
	NumConfirmedFiles   int     // files inside confirmed groups
	FalsePositives      int     // candidate groups that failed full confirmation
	WastedFullHashBytes int64   // bytes read by the confirm stage on false-positive files
	FirstBytesRead      int64   // bytes read by the first-bytes stage
	BytesRead           int64   // first-bytes + full-hash bytes actually read
	WallSeconds         float64 // end-to-end wall time
}

// Run executes the full pipeline at a given byteRange and returns the
// confirmed duplicates plus accounting stats. It performs exactly one
// full-content hash pass over the candidate files and derives every metric
// (confirmed groups, false positives, bytes read) from that single pass so the
// measured cost reflects a real run.
func Run(root string, byteRange int) (map[string][]string, Stats, error) {
	var st Stats
	st.ByteRange = byteRange

	files, err := Walk(root)
	if err != nil {
		return nil, st, err
	}
	st.NumFiles = len(files)

	bySize := GroupBySize(files)
	st.NumSizeGroups = len(bySize)

	cands, err := FindDuplicateByBytes(root, bySize, byteRange)
	if err != nil {
		return nil, st, err
	}
	st.NumCandidates = len(cands)
	candFiles := 0
	for _, g := range cands {
		candFiles += len(g)
	}
	st.NumCandidateFiles = candFiles

	// Bytes read by the first-bytes stage (capped at file size).
	for size, paths := range bySize {
		n := int64(byteRange)
		if size < n {
			n = size
		}
		st.FirstBytesRead += n * int64(len(paths))
	}

	// Single full-hash pass over candidate files. We also need file sizes for
	// the bytes-read accounting; load them from os.Stat once per candidate.
	confirmed := make(map[string][]string)
	for _, paths := range cands {
		if len(paths) < 2 {
			continue
		}
		byHash := make(map[string][]string)
		for _, path := range paths {
			h, err := FullHash(path)
			if err != nil {
				return nil, st, err
			}
			byHash[h] = append(byHash[h], path)
			info, err := os.Stat(path)
			if err != nil {
				return nil, st, err
			}
			st.BytesRead += info.Size() // full-content read during confirm
		}
		// False positive: the candidate group did not collapse to a single
		// distinct content (i.e. the first-N-bytes match was spurious).
		if len(byHash) > 1 {
			st.FalsePositives++
			// Bytes wasted hashing files that turned out not to be duplicates
			// of the largest confirmed subgroup. Approximation: sum sizes of
			// files not in the biggest subgroup of this candidate group.
			var biggest string
			biggestLen := 0
			for h, g := range byHash {
				if len(g) > biggestLen {
					biggestLen = len(g)
					biggest = h
				}
			}
			for h, g := range byHash {
				if h == biggest {
					continue
				}
				for _, p := range g {
					info, _ := os.Stat(p)
					if info != nil {
						st.WastedFullHashBytes += info.Size()
					}
				}
			}
		}
		for h, group := range byHash {
			if len(group) < 2 {
				continue
			}
			confirmed[h] = append(confirmed[h], group...)
		}
	}
	st.NumConfirmedGroups = len(confirmed)
	confFiles := 0
	for _, g := range confirmed {
		confFiles += len(g)
	}
	st.NumConfirmedFiles = confFiles

	return confirmed, st, nil
}
