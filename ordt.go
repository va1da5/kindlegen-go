package kindlegen

import (
	"unicode"
	"unicode/utf8"
)

// latinFold maps U+00C0..U+024F to a base lowercase letter (diacritics removed).
var latinFold = []rune("aaaaaaæceeeeiiiiðnooooo×øuuuuyþßaaaaaaæceeeeiiiiðnooooo÷øuuuuyþyaaaaaaccccccccddđđeeeeeeeeeegggggggghhħħiiiiiiiiiıĳĳjjkkĸllllllŀŀłłnnnnnnŉŋŋooooooœœrrrrrrssssssssttttŧŧuuuuuuuuuuuuwwyyyzzzzzzſƀɓƃƃƅƅɔƈƈɖɗƌƌƍǝəɛƒƒɠɣƕɩɨƙƙƚƛɯɲƞɵooƣƣƥƥʀƨƨʃƪƫƭƭʈuuʊʋƴƴƶƶʒƹƹƺƻƽƽƾƿǀǁǂǃǆǆǆǉǉǉǌǌǌaaiioouuuuuuuuuuǝaaaaǣǣǥǥggkkooooǯǯjǳǳǳggƕƿnnaaǽǽǿǿaaaaeeeeiiiioooorrrruuuussttȝȝhhƞȡȣȣȥȥaaeeooooooooyyȴȵȶȷȸȹⱥȼȼƚⱦȿɀɂɂƀʉʌɇɇɉɉɋɋɍɍɏɏ")

// ordt is kindlegen's per-dictionary character table for orth keys.
// ORDT2 lists the characters (keys store indexes into it); ORDT1 gives each a collation weight.
type ordt struct {
	chars   []rune
	weight  []uint16
	pos     map[rune]int
	oneByte bool
}

// tableable reports whether kindlegen puts c into the ORDT (Latin script); other
// scripts are stored as raw UTF-16 code units.
func tableable(c rune) bool {
	return c < 0x80 || (c >= 0xc0 && c <= 0x24f && c != 0xd7 && c != 0xf7)
}

func buildORDT(headwords []string) *ordt {
	o := &ordt{pos: map[rune]int{}}
	add := func(c rune) {
		if _, ok := o.pos[c]; !ok {
			o.pos[c] = len(o.chars)
			o.chars = append(o.chars, c)
		}
	}
	add(0)
	add('%')
	add('_')
	any := false
	all := true
	for _, h := range headwords {
		for _, c := range h {
			if tableable(c) {
				any = true
			} else {
				all = false
			}
		}
	}
	if any {
		first, _ := utf8.DecodeRuneInString(headwords[0])
		for _, c := range []rune{first, 'o', 'a', 's', 'あ', ' '} {
			add(c)
		}
		for c := 'ぁ'; c <= 'ん'; c++ {
			add(c)
		}
		for _, s := range []string{"0123456789", "abcdefghijklmnopqrstuvwxyz", "ABCDEFGHIJKLMNOPQRSTUVWXYZ"} {
			for _, c := range s {
				add(c)
			}
		}
		for _, h := range headwords {
			for _, c := range h {
				if tableable(c) {
					add(c)
				}
			}
		}
	}
	o.oneByte = any && all && len(o.chars) <= 256
	o.weights()
	return o
}

// primary is the collation key of c: case and diacritics are ignored.
func primary(c rune) rune {
	switch c {
	case 0, '%', '_':
		return -1 // ignorable
	}
	if c >= 0xc0 && c < 0xc0+rune(len(latinFold)) {
		c = latinFold[c-0xc0]
	}
	return unicode.ToLower(c)
}

// kgFold is kindlegen's collation fold (FUN_080f0030) for the characters an ORDT can hold.
func kgFold(c rune) uint16 {
	switch {
	case c < 0x300:
		return kgFoldLow[c]
	case c >= 0x3000 && c < 0x3100:
		return kgFoldKana[c-0x3000]
	}
	return 0
}

// weights reproduces kindlegen's ORDT1 (FUN_0818ed10): sort (char, fold) pairs by fold
// with kindlegen's quicksort, then give each char the binary-search hit for its fold.
// Equal folds share no fixed index; which one the search lands on is what kindlegen writes.
func (o *ordt) weights() {
	folds := make([]uint16, len(o.chars))
	for i, c := range o.chars {
		folds[i] = kgFold(c)
	}
	sorted := append([]uint16(nil), folds...)
	kgQuicksort(sorted)
	o.weight = make([]uint16, len(o.chars))
	for i, f := range folds {
		if f != 0 {
			o.weight[i] = uint16(kgSearch(sorted, f))
		}
	}
}

// kgQuicksort is kindlegen's FUN_08242100 (unstable, middle pivot), transcribed so equal
// keys end up exactly where kindlegen puts them. Only the keys matter for the search.
func kgQuicksort(a []uint16) {
	if len(a) <= 1 {
		return
	}
	var lo, hi [64]int
	lo[0], hi[0] = 0, len(a)-1
	for top := 0; top >= 0; top-- {
		l, h := lo[top], hi[top]
		for l < h {
			m := (h-l)/2 + l
			a[l], a[m] = a[m], a[l]
			p := a[l]
			i, j := l, h
		next:
			i++
			if i < j {
				goto checkI
			}
		cond:
			if i > j {
				goto done
			}
		scanJ:
			for a[j] > p {
				j--
				if j < i {
					goto done
				}
			}
			if j <= i {
				goto done
			}
			a[i], a[j] = a[j], a[i]
			j--
			i++
			if j <= i {
				goto cond
			}
		checkI:
			if p > a[i] {
				goto next
			}
			goto scanJ
		done:
			a[l], a[j] = a[j], a[l]
			if h-j < j-l {
				if l < j-1 {
					lo[top], hi[top] = l, j-1
					top++
				}
				l = j + 1
			} else {
				if j+1 < h {
					lo[top], hi[top] = j+1, h
					top++
				}
				h = j - 1
			}
		}
	}
}

// kgSearch is kindlegen's binary search (FUN_08242030): an index holding key, or the insertion point.
func kgSearch(a []uint16, key uint16) int {
	if len(a) == 0 {
		return 0
	}
	l, h := 0, len(a)-1
	for l < h {
		m := (h + l) / 2
		if a[m] < key {
			l = m + 1
			continue
		}
		if a[m] == key {
			return m
		}
		h = m - 1
	}
	if a[l] < key {
		l++
	}
	return l
}

// collRank orders characters: ignorables, space, digits, Latin letters, then other code points.
func collRank(c rune) int {
	p := primary(c)
	switch {
	case p < 0:
		return -1
	case p == ' ':
		return 0
	case p >= '0' && p <= '9':
		return 1 + int(p-'0')
	case p >= 'a' && p <= 'z':
		return 20 + int(p-'a')
	}
	return 100 + int(p)
}

// key encodes a headword as ORDT indexes (1 byte each) or UTF-16 units (2 bytes each).
func (o *ordt) key(s string) []byte {
	var b []byte
	for _, c := range s {
		if i, ok := o.pos[c]; ok {
			if o.oneByte {
				b = append(b, byte(i))
			} else {
				b = append(b, byte(i>>8), byte(i))
			}
			continue
		}
		var u []uint16
		if c >= 0x10000 {
			c -= 0x10000
			u = []uint16{uint16(0xd800 + c>>10), uint16(0xdc00 + c&0x3ff)}
		} else {
			u = []uint16{uint16(c)}
		}
		for _, x := range u {
			b = append(b, byte(x>>8), byte(x))
		}
	}
	return b
}

// sortKey returns comparable collation ranks for s.
func (o *ordt) sortKey(s string) []int {
	var k []int
	for _, c := range s {
		if r := collRank(c); r >= 0 {
			k = append(k, r)
		}
	}
	return k
}

// tail returns the ORDT1 and ORDT2 blocks placed after the orth index header IDXT,
// with their offsets relative to the start of the returned bytes.
func (o *ordt) tail() (b []byte, ordt1, ordt2 uint32) {
	b = append(b, "ORDT"...)
	for _, w := range o.weight {
		if o.oneByte {
			b = append(b, byte(w))
		} else {
			b = append(b, byte(w>>8), byte(w))
		}
	}
	b = pad4(b)
	ordt2 = uint32(len(b))
	b = append(b, "ORDT"...)
	for _, c := range o.chars {
		b = append(b, byte(c>>8), byte(c))
	}
	return pad4(b), 0, ordt2
}
