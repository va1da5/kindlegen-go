package kindlegen

import "bytes"

// palmdocCompress implements PalmDOC LZ77 compression (greedy, longest match first).
func palmdocCompress(data []byte) []byte {
	var out bytes.Buffer
	n := len(data)
	tri := map[uint32][]int{}
	for i := 0; i+2 < n; i++ { // shortcut: whole-record trigram map, fine for 4 KB records
		k := key3(data, i)
		tri[k] = append(tri[k], i)
	}
	for i := 0; i < n; {
		if d, l := palmdocMatch(data, i, tri); l > 0 {
			code := 0x8000 | (d<<3)&0x3ff8 | (l - 3)
			out.WriteByte(byte(code >> 8))
			out.WriteByte(byte(code))
			i += l
			continue
		}
		c := data[i]
		i++
		if c == ' ' && i < n && data[i] >= 0x40 && data[i] < 0x80 {
			if _, l := palmdocMatch(data, i, tri); l > 0 {
				out.WriteByte(c) // kindlegen prefers a literal space when a match starts right after it
				continue
			}
			out.WriteByte(data[i] ^ 0x80)
			i++
			continue
		}
		if c == 0 || (c > 8 && c < 0x80) {
			out.WriteByte(c)
			continue
		}
		j := i
		seq := []byte{c}
		for j < n && len(seq) < 8 && !(data[j] == 0 || (data[j] > 8 && data[j] < 0x80)) {
			if _, l := palmdocMatch(data, j, tri); l > 0 {
				break // a match beats extending the literal run
			}
			seq = append(seq, data[j])
			j++
		}
		out.WriteByte(byte(len(seq)))
		out.Write(seq)
		i += len(seq) - 1
	}
	return out.Bytes()
}

// palmdocMatch returns the longest match (3..10 bytes) for data[i:], choosing the
// earliest start in the 2047-byte window; the source may overlap position i.
// tri maps a 3-byte prefix to its ascending start positions.
func palmdocMatch(data []byte, i int, tri map[uint32][]int) (dist, length int) {
	n := len(data)
	maxl := min(10, n-i-1) // kindlegen never lets a match cover the final byte
	if maxl < 3 {
		return 0, 0
	}
	lo := max(0, i-2047)
	for _, j := range tri[key3(data, i)] {
		if j < lo {
			continue
		}
		if j >= i {
			break
		}
		l := 3
		for l < maxl && data[j+l] == data[i+l] {
			l++
		}
		if l > length {
			dist, length = i-j, l
			if l == maxl {
				break
			}
		}
	}
	return dist, length
}

func key3(d []byte, i int) uint32 { return uint32(d[i])<<16 | uint32(d[i+1])<<8 | uint32(d[i+2]) }

func palmdocDecompress(d []byte) []byte {
	var o []byte
	for i := 0; i < len(d); {
		c := d[i]
		i++
		switch {
		case c >= 1 && c <= 8:
			o = append(o, d[i:i+int(c)]...)
			i += int(c)
		case c < 0x80:
			o = append(o, c)
		case c >= 0xc0:
			o = append(o, ' ', c^0x80)
		default:
			v := int(c)<<8 | int(d[i])
			i++
			dist, l := (v>>3)&0x7ff, v&7+3
			for k := 0; k < l; k++ {
				o = append(o, o[len(o)-dist])
			}
		}
	}
	return o
}
