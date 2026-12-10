package kindlegen

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestGolden builds every testdata/*/dict.opf and compares each record with the
// kindlegen-built dict.mobi beside it. Bytes kindlegen fills randomly (timestamps,
// uid, EXTH 542, uninitialized padding) and its CMET build log are excluded.
func TestGolden(t *testing.T) {
	dirs, _ := filepath.Glob("testdata/*/dict.mobi")
	for _, ref := range dirs {
		dir := filepath.Dir(ref)
		t.Run(filepath.Base(dir), func(t *testing.T) {
			want, err := os.ReadFile(ref)
			if err != nil {
				t.Fatal(err)
			}
			got, _, err := Build(os.DirFS(dir), "dict.opf", Options{})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range diffMobi(got, want) {
				t.Error(d)
			}
		})
	}
}

func diffMobi(got, want []byte) []string {
	var out []string
	if !bytes.Equal(got[:32], want[:32]) {
		out = append(out, fmt.Sprintf("pdb name %q != %q", got[:32], want[:32]))
	}
	g, w := pdbRecords(got), pdbRecords(want)
	var wf [][]byte
	for _, r := range w {
		if !bytes.HasPrefix(r, []byte("CMET")) {
			wf = append(wf, r)
		}
	}
	if len(g) != len(wf) {
		out = append(out, fmt.Sprintf("record count %d != %d", len(g), len(wf)))
	}
	for i := 0; i < min(len(g), len(wf)); i++ {
		a, b := bytes.Clone(g[i]), bytes.Clone(wf[i])
		if i == 0 {
			maskRecord0(a)
			maskRecord0(b)
		}
		if bytes.HasPrefix(a, []byte("INDX")) && len(a) > 0xbc && len(b) > 0xbc {
			maskTagxPad(a)
			maskTagxPad(b)
		}
		if !bytes.Equal(a, b) {
			k := 0
			for k < min(len(a), len(b)) && a[k] == b[k] {
				k++
			}
			lo := max(0, k-8)
			out = append(out, fmt.Sprintf("record %d (%q) differs at byte %d (len %d vs %d):\n  got  % x\n  want % x",
				i, a[:min(4, len(a))], k, len(a), len(b), a[lo:min(len(a), k+24)], b[lo:min(len(b), k+24)]))
		}
	}
	return out
}

func maskRecord0(r []byte) {
	if len(r) < 0x30 {
		return
	}
	copy(r[16+0x10:], "\x00\x00\x00\x00")                 // uid
	copy(r[16+0xd0:], "\xff\xff\xff\xff\x00\x00\x00\x00") // SRCS/CMET index
	if i := bytes.Index(r, []byte("\x00\x00\x02\x1e\x00\x00\x00\x0c")); i >= 0 {
		copy(r[i+8:], "xxxx") // EXTH 542
	}
}

// maskTagxPad zeroes the byte kindlegen leaves uninitialized between TAGX and the first entry.
func maskTagxPad(r []byte) {
	tagx := bytes.Index(r, []byte("TAGX"))
	if tagx < 0 {
		return
	}
	end := tagx + int(r[tagx+7])
	for end%4 != 0 && end < len(r) {
		r[end] = 0
		end++
	}
}

// TestCompareDir compares a kindlegen build in $KG_DIR (dict.opf, kindlegen output in
// $KG_REF) with ours; for large ad-hoc checks that do not belong in testdata.
func TestCompareDir(t *testing.T) {
	dir, ref := os.Getenv("KG_DIR"), os.Getenv("KG_REF")
	if dir == "" || ref == "" {
		t.Skip("set KG_DIR and KG_REF")
	}
	want, err := os.ReadFile(ref)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := Build(os.DirFS(dir), "dict.opf", Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range diffMobi(got, want) {
		t.Error(d)
	}
}
