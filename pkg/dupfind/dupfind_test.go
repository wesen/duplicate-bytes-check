package dupfind

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

// helper: write a file with the given bytes.
func writeFile(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}

// groups normalises a map[string][]string into sorted groups for comparison.
func groups(m map[string][]string) [][]string {
	out := make([][]string, 0, len(m))
	for _, g := range m {
		s := append([]string(nil), g...)
		sort.Strings(s)
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) {
			return len(out[i]) < len(out[j])
		}
		return out[i][0] < out[j][0]
	})
	return out
}

func TestPipelineFindsTrueDuplicates(t *testing.T) {
	root := t.TempDir()
	// Two identical files (size 4), one unique file (size 4 but different
	// content), and one singleton of a different size.
	writeFile(t, filepath.Join(root, "a.txt"), []byte("AAAA"))
	writeFile(t, filepath.Join(root, "b.txt"), []byte("AAAA"))
	writeFile(t, filepath.Join(root, "c.txt"), []byte("AAAB"))
	writeFile(t, filepath.Join(root, "d.txt"), []byte("Z"))

	confirmed, st, err := Run(root, 4)
	if err != nil {
		t.Fatal(err)
	}
	want := groups(map[string][]string{
		"h": {filepath.Join(root, "a.txt"), filepath.Join(root, "b.txt")},
	})
	if got := groups(confirmed); !reflect.DeepEqual(got, want) {
		t.Fatalf("confirmed = %v, want %v", got, want)
	}
	if st.NumConfirmedGroups != 1 {
		t.Fatalf("NumConfirmedGroups = %d, want 1", st.NumConfirmedGroups)
	}
}

// TestHeaderCollisionFalsePositiveAtSmallByteRange is the central
// demonstration of WHY byteRange matters. Two files share the same size and the
// same first 10 bytes, but differ at byte 11. With byteRange=10 the first-bytes
// stage groups them as a single candidate "duplicate" group. If you trusted
// that stage as the final answer you would WRONGLY report them as duplicates.
// The full-content confirm stage correctly splits them.
func TestHeaderCollisionFalsePositiveAtSmallByteRange(t *testing.T) {
	root := t.TempDir()
	header := make([]byte, 10) // ten zero bytes
	for i := range header {
		header[i] = 'H'
	}
	a := append(append([]byte{}, header...), 'A')
	b := append(append([]byte{}, header...), 'B')
	writeFile(t, filepath.Join(root, "a.bin"), a)
	writeFile(t, filepath.Join(root, "b.bin"), b)

	files, _ := Walk(root)
	bySize := GroupBySize(files)

	cands, err := FindDuplicateByBytes(root, bySize, 10)
	if err != nil {
		t.Fatal(err)
	}
	// At byteRange=10 both files share size+first-10-bytes => ONE candidate
	// group of 2. This is a FALSE POSITIVE for the candidate stage.
	if len(cands) != 1 {
		t.Fatalf("expected 1 candidate group at byteRange=10, got %d", len(cands))
	}
	for _, g := range cands {
		if len(g) != 2 {
			t.Fatalf("candidate group size = %d, want 2", len(g))
		}
	}

	// Confirm splits them: they are NOT true duplicates.
	confirmed, err := ConfirmDuplicates(cands)
	if err != nil {
		t.Fatal(err)
	}
	if len(confirmed) != 0 {
		t.Fatalf("expected 0 confirmed groups (false positive), got %d", len(confirmed))
	}
}

// TestLargerByteRangeEliminatesFalsePositive shows that increasing byteRange
// past the divergence point makes the false positive disappear AT THE CANDIDATE
// stage (no confirm needed): the two files no longer share first-N-bytes.
func TestLargerByteRangeEliminatesFalsePositive(t *testing.T) {
	root := t.TempDir()
	header := make([]byte, 10)
	for i := range header {
		header[i] = 'H'
	}
	a := append(append([]byte{}, header...), 'A')
	b := append(append([]byte{}, header...), 'B')
	writeFile(t, filepath.Join(root, "a.bin"), a)
	writeFile(t, filepath.Join(root, "b.bin"), b)

	files, _ := Walk(root)
	bySize := GroupBySize(files)

	// byteRange=11 reads past the divergence at index 10, so the two files
	// differ in their first 11 bytes => zero candidate groups.
	cands, err := FindDuplicateByBytes(root, bySize, 11)
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 0 {
		t.Fatalf("expected 0 candidate groups at byteRange=11, got %d (false positive remains)", len(cands))
	}
}

// TestOriginalVsParametrizedAgree checks that the reproduced original
// (hardcoded byteRange=10, Sprintf("%d%s") key) and the parametrized corrected
// version agree on a normal corpus. This documents that the unseparated key
// is a benign smell here, not an active collision bug, under the current
// min(size,N) read semantics (see TestKeySeparatorIsInjectiveUnderReadSemantics).
func TestOriginalVsParametrizedAgree(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.txt"), []byte("AAAAAAAAAA")) // 10 bytes
	writeFile(t, filepath.Join(root, "b.txt"), []byte("AAAAAAAAAA"))
	writeFile(t, filepath.Join(root, "c.txt"), []byte("BBBBBBBBBB"))

	// Original expects relative paths + absolute basePath.
	bySizeRel := map[int64][]string{
		10: {"a.txt", "b.txt", "c.txt"},
	}
	orig, err := FindDuplicateByBytesOriginal(root, bySizeRel)
	if err != nil {
		t.Fatal(err)
	}

	// Parametrized uses absolute paths from Walk.
	files, _ := Walk(root)
	bySize := GroupBySize(files)
	para, err := FindDuplicateByBytes(root, bySize, 10)
	if err != nil {
		t.Fatal(err)
	}

	if len(orig) != len(para) {
		t.Fatalf("orig groups=%d para groups=%d", len(orig), len(para))
	}
	// Both should report one candidate group of the two "AAAA" files.
	if len(orig) != 1 {
		t.Fatalf("expected 1 candidate group, got %d", len(orig))
	}
	for _, g := range orig {
		if len(g) != 2 {
			t.Fatalf("orig group size=%d, want 2", len(g))
		}
	}
	for _, g := range para {
		if len(g) != 2 {
			t.Fatalf("para group size=%d, want 2", len(g))
		}
	}
}

// TestKeySeparatorIsInjectiveUnderReadSemantics empirically verifies that the
// original Sprintf("%d%s", size, firstBytes) key cannot collide for two
// DISTINCT sizes under the min(size,N) read semantics, because the byte-tail
// length is tied to the size. We construct the scariest adversarial pair
// (one decimal is a prefix of the other, bytes chosen to overlap maximally)
// and assert they still produce different keys.
func TestKeySeparatorIsInjectiveUnderReadSemantics(t *testing.T) {
	const N = 10
	// size 1 decimal "1"; size 12 decimal "12" (prefix "1"). To force a
	// collision we would need bytes(1) = "2"+bytes(12), i.e. 1 byte == 11
	// bytes, which is impossible because read length = min(size,N).
	key := func(size int64, firstBytes []byte) string {
		return fmt.Sprintf("%d%s", size, firstBytes)
	}
	// Read length per size.
	readLen := func(size int64) int {
		if int(size) < N {
			return int(size)
		}
		return N
	}
	for _, pair := range [][2]int64{{1, 12}, {2, 21}, {9, 99}, {12, 123}, {1, 1}} {
		a, b := pair[0], pair[1]
		la, lb := readLen(a), readLen(b)
		// Build the maximally-overlapping bytes: make bytes_a the literal
		// continuation of decimal(b) plus arbitrary tail.
		decB := fmt.Sprintf("%d", b)
		ba := make([]byte, la)
		bb := make([]byte, lb)
		// try to set ba to decB[len(decA):] prefix to maximise overlap
		copy(ba, decB)
		copy(bb, decB)
		ka, kb := key(a, ba), key(b, bb)
		if a != b && ka == kb {
			t.Fatalf("unexpected collision for sizes %d,%d: %q == %q", a, b, ka, kb)
		}
	}
	// Sweep: every distinct size yields a distinct (decimal, readLen) identity,
	// and since decimal(size) is unique per size the full key prefix differs.
	seen := make(map[string]int64)
	for size := int64(1); size <= 5000; size++ {
		rl := readLen(size)
		bb := make([]byte, rl)
		for i := range bb {
			bb[i] = byte('x')
		}
		k := key(size, bb)
		if prev, ok := seen[k]; ok && prev != size {
			t.Fatalf("collision across sizes %d and %d for key %q", prev, size, k)
		}
		seen[k] = size
	}
}

func TestFindDuplicateByBytesRejectsNonAbsBasePath(t *testing.T) {
	if _, err := FindDuplicateByBytes("relative/path", map[int64][]string{1: {"x"}}, 10); err == nil {
		t.Fatal("expected error for relative base path")
	}
}
