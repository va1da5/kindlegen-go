package kindlegen

import (
	"bytes"
	"os"
	"testing"
)

func TestPalmdocMatchesKindlegen(t *testing.T) {
	for _, f := range []string{"testdata/probe-big/dict.mobi", "testdata/probe-ref3/dict.mobi"} {
		d, err := os.ReadFile(f)
		if err != nil {
			t.Skip(err)
		}
		recs := pdbRecords(d)
		n := int(recs[0][8])<<8 | int(recs[0][9])
		for i := 1; i <= n; i++ {
			r := recs[i]
			r = r[:len(r)-int(r[len(r)-1]&0x7f)] // TBS trailer
			mb := int(r[len(r)-1]&3) + 1
			comp := r[:len(r)-mb]
			text := palmdocDecompress(comp)
			if got := palmdocCompress(text); !bytes.Equal(got, comp) {
				t.Errorf("%s rec %d: compressed differs (got %d bytes, want %d)", f, i, len(got), len(comp))
			}
		}
	}
}

func pdbRecords(d []byte) [][]byte {
	n := int(d[76])<<8 | int(d[77])
	off := func(i int) int {
		if i == n {
			return len(d)
		}
		p := 78 + 8*i
		return int(d[p])<<24 | int(d[p+1])<<16 | int(d[p+2])<<8 | int(d[p+3])
	}
	var r [][]byte
	for i := 0; i < n; i++ {
		r = append(r, d[off(i):off(i+1)])
	}
	return r
}
