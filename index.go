package kindlegen

import (
	"math/bits"
	"sort"
)

// tagDef is one TAGX entry: tag id, values per entry and control-byte mask.
type tagDef struct{ tag, per, mask byte }

// indexEntry is a key plus, for each tag of the index, its list of values.
type indexEntry struct {
	key  []byte
	vals [][]uint32
}

// makeTagx assigns consecutive control-byte bits to tags, each wide enough for its
// largest value count (a full mask means "byte length follows", as kindlegen does).
// Tags used by more entries come first; ties keep ascending tag order.
// It returns the TAGX and, for each input tag, its position in it.
func makeTagx(tags []byte, maxCount, uses []int) ([]tagDef, []int) {
	order := make([]int, len(tags))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		if uses[order[a]] != uses[order[b]] {
			return uses[order[a]] > uses[order[b]]
		}
		return tags[order[a]] < tags[order[b]]
	})
	defs := make([]tagDef, len(tags))
	pos := make([]int, len(tags))
	shift := 0
	for k, i := range order {
		w := min(2, max(1, bits.Len(uint(maxCount[i])))) // 2 bits max: a full mask means "byte length follows"
		defs[k] = tagDef{tags[i], 1, byte(((1 << w) - 1) << shift)}
		pos[i] = k
		shift += w
	}
	return defs, pos
}

// reorder puts per-tag values into TAGX order.
func reorder(vals [][]uint32, pos []int) [][]uint32 {
	out := make([][]uint32, len(vals))
	for i, v := range vals {
		out[pos[i]] = v
	}
	return out
}

func encodeIndexEntry(e indexEntry, tagx []tagDef) []byte {
	out := append([]byte{byte(len(e.key))}, e.key...)
	var cb byte
	var counts, data []byte
	for i, d := range tagx {
		v := e.vals[i]
		if len(v) == 0 {
			continue
		}
		var enc []byte
		for _, x := range v {
			enc = append(enc, fwdVWI(x)...)
		}
		shift := bits.TrailingZeros8(d.mask)
		if full := int(d.mask >> shift); len(v) < full || full == 1 {
			cb |= byte(len(v) << shift)
		} else {
			cb |= d.mask
			counts = append(counts, fwdVWI(uint32(len(enc)))...)
		}
		data = append(data, enc...)
	}
	out = append(out, cb)
	out = append(out, counts...)
	return append(out, data...)
}

func tagxBytes(tagx []tagDef) []byte {
	b := []byte("TAGX")
	b = be32(b, uint32(12+4*(len(tagx)+1)))
	b = be32(b, 1) // control byte count
	for _, d := range tagx {
		b = append(b, d.tag, d.per, d.mask, 0)
	}
	return append(b, 0, 0, 0, 1)
}

// indxHeader is the fixed 192-byte INDX header; extra fields are filled by the caller.
type indxHeader struct {
	length, kind, typ, gen, start, count, code, lng, total, ncncx uint32
	ocnt, oentries, ordt1, ordt2, tagx, nameLen                   uint32
}

func (h indxHeader) bytes() []byte {
	b := make([]byte, 192)
	copy(b, "INDX")
	for i, v := range []uint32{h.length, h.kind, h.typ, h.gen, h.start, h.count, h.code, h.lng, h.total} {
		put32(b[4+4*i:], v)
	}
	put32(b[52:], h.ncncx)
	for i, v := range []uint32{h.ocnt, h.oentries, h.ordt1, h.ordt2, h.tagx, h.nameLen} {
		put32(b[0xa4+4*i:], v)
	}
	return b
}

// withIDXT appends padding, the IDXT table of entry offsets, and trailing padding.
func withIDXT(rec []byte, offs []int) ([]byte, int) {
	rec = pad4(rec)
	start := len(rec)
	rec = append(rec, "IDXT"...)
	for _, o := range offs {
		rec = append(rec, byte(o>>8), byte(o))
	}
	return pad4(rec), start
}

// maxIndexRecord bounds index data records; the split rule below was fitted on kindlegen output.
const maxIndexRecord = 0xfc00

// buildIndex returns the header record followed by data records.
// kind is 0 for ordinary indexes and 2 for the inflection index (kindlegen's convention).
func buildIndex(entries []indexEntry, tagx []tagDef, kind uint32, hdr indxHeader, name []byte, tail []byte) [][]byte {
	type chunk struct {
		recs    []byte
		offs    []int
		lastKey []byte
		n       int
	}
	var chunks []chunk
	cur := chunk{recs: make([]byte, 192)}
	for _, e := range entries {
		enc := encodeIndexEntry(e, tagx)
		// fitted on kindlegen output: max accepted 64501, min rejected 64503 (64502 itself unobserved)
		if cur.n > 0 && len(cur.recs)+len(enc)+2*(cur.n+1) > maxIndexRecord-10 {
			chunks = append(chunks, cur)
			cur = chunk{recs: make([]byte, 192)}
		}
		cur.offs = append(cur.offs, len(cur.recs))
		cur.recs = append(cur.recs, enc...)
		cur.lastKey = e.key
		cur.n++
	}
	if cur.n > 0 || len(chunks) == 0 {
		chunks = append(chunks, cur)
	}
	var data [][]byte
	for _, c := range chunks {
		rec, start := withIDXT(c.recs, c.offs)
		copy(rec, indxHeader{length: 192, kind: kind, typ: 1, start: uint32(start), count: uint32(c.n),
			code: 0xffffffff, lng: 0xffffffff}.bytes())
		data = append(data, rec)
	}
	// header record
	h := append(make([]byte, 192), name...)
	h = append(h, tagxBytes(tagx)...)
	h = pad4(h)
	var offs []int
	for _, c := range chunks {
		offs = append(offs, len(h))
		h = append(h, byte(len(c.lastKey)))
		h = append(h, c.lastKey...)
		h = append(h, byte(c.n>>8), byte(c.n))
	}
	h, start := withIDXT(h, offs)
	hdr.length = uint32(192 + len(name))
	hdr.kind, hdr.typ, hdr.gen = kind, 0, 2
	hdr.start, hdr.count, hdr.total = uint32(start), uint32(len(chunks)), uint32(len(entries))
	hdr.tagx, hdr.nameLen = 192, uint32(len(name))
	if tail != nil {
		hdr.ordt1 += uint32(len(h))
		hdr.ordt2 += uint32(len(h))
		h = append(h, tail...)
	}
	copy(h, hdr.bytes())
	return append([][]byte{h}, data...)
}

func fwdVWI(v uint32) []byte { // 7-bit groups, high bit marks the last byte
	b := []byte{byte(v&0x7f) | 0x80}
	for v >>= 7; v > 0; v >>= 7 {
		b = append([]byte{byte(v & 0x7f)}, b...)
	}
	return b
}

func backVWI(v uint32) []byte { // 7-bit groups, high bit marks the first byte
	b := fwdVWI(v)
	b[len(b)-1] &^= 0x80
	b[0] |= 0x80
	return b
}

func put32(b []byte, v uint32) {
	b[0], b[1], b[2], b[3] = byte(v>>24), byte(v>>16), byte(v>>8), byte(v)
}
func be32(b []byte, v uint32) []byte { return append(b, byte(v>>24), byte(v>>16), byte(v>>8), byte(v)) }
func pad4(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}
