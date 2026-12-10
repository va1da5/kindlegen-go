// Package kindlegen builds Kindle MOBI7 dictionaries from OPF/XHTML sources,
// producing the same records as Amazon kindlegen 2.9. It is pure Go (no cgo, no
// OS access beyond the fs.FS it is given) so it also builds for GOOS=js/wasip1.
package kindlegen

import (
	"bytes"
	"fmt"
	"hash/crc32"
	"html"
	"io/fs"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Options mirrors the kindlegen command line switches that affect output.
type Options struct {
	Uncompressed bool // -c0
}

const textRecordSize = 4096

// Build converts the OPF at opfPath (and the files it references) in fsys into a .mobi file.
func Build(fsys fs.FS, opfPath string, opt Options) (out []byte, warnings []string, err error) {
	warn := func(f string, a ...any) { warnings = append(warnings, fmt.Sprintf(f, a...)) }
	pkg, err := readOPF(fsys, opfPath)
	if err != nil {
		return nil, nil, err
	}
	tb := newTextBuilder(warn)
	for _, it := range pkg.Spine {
		src, err := fs.ReadFile(fsys, it.Href)
		if err != nil {
			return nil, warnings, err
		}
		tb.addFile(src)
	}
	text := tb.finish()
	entries := tb.entries
	if len(entries) == 0 {
		return nil, warnings, fmt.Errorf("no <idx:orth> entries found: not a dictionary")
	}
	for _, e := range entries {
		if e.Orth == "" {
			warn("empty headword at text offset %d", e.Start)
		}
	}

	// Orth index order: collation key, then order of appearance.
	heads := make([]string, len(entries))
	for i, e := range entries {
		heads[i] = e.Orth
	}
	ot := buildORDT(heads)
	sorted := slices.Clone(entries)
	keys := map[*Entry][]int{}
	for _, e := range entries {
		keys[e] = ot.sortKey(e.Orth)
	}
	slices.SortStableFunc(sorted, func(a, b *Entry) int { return slices.Compare(keys[a], keys[b]) })
	indexOf := map[*Entry]int{}
	for i, e := range sorted {
		indexOf[e] = i
	}

	var ix *inflIndex
	group := map[*Entry]int{}
	hasInfl := slices.ContainsFunc(entries, func(e *Entry) bool { return len(e.Infl) > 0 })
	if hasInfl {
		var g []int
		ix, g = buildInflIndex(entries)
		for i, e := range entries {
			group[e] = g[i]
		}
	}

	// --- text records
	var listed []*Entry // entries the TBS trailers refer to
	for _, e := range entries {
		if e.Primary == nil && e.Scriptable {
			listed = append(listed, e)
		}
	}
	var recs [][]byte
	recs = append(recs, nil) // record 0 filled in last
	nText := (len(text) + textRecordSize - 1) / textRecordSize
	textBytes := 0
	for r := 0; r < nText; r++ {
		lo, hi := r*textRecordSize, min(len(text), (r+1)*textRecordSize)
		chunk := text[lo:hi]
		var rec []byte
		if opt.Uncompressed {
			rec = slices.Clone(chunk)
		} else {
			rec = palmdocCompress(chunk)
		}
		// multibyte trailer: bytes of a UTF-8 character continuing into the next record
		n := 0
		for hi+n < len(text) && n < 3 && text[hi+n]&0xc0 == 0x80 {
			n++
		}
		rec = append(rec, text[hi:hi+n]...)
		rec = append(rec, byte(n))
		rec = append(rec, tbs(listed, indexOf, lo, hi)...)
		recs = append(recs, rec)
		textBytes += len(rec)
	}
	if textBytes%4 != 0 {
		recs = append(recs, make([]byte, 4-textBytes%4))
	}

	// --- orth index
	firstIndex := len(recs)
	name := pkg.DefaultLookupIndex
	if name == "" {
		name = "default"
	}
	// tags: 1 start, 2 length (scriptable entries), 22 first orth of the same entry, 42 inflection group
	orthTags := []byte{1, 2, 22, 42}
	uses := make([]int, 4)
	var oents []indexEntry
	for _, e := range sorted {
		v := make([][]uint32, 4)
		if e.Primary != nil {
			v[2] = []uint32{uint32(indexOf[e.Primary])}
		} else {
			v[0] = []uint32{uint32(e.Start)}
			if e.Scriptable {
				v[1] = []uint32{uint32(e.Len)}
			}
		}
		if g, ok := group[e]; ok && g >= 0 {
			v[3] = []uint32{uint32(g)}
		}
		for i := range v {
			if len(v[i]) > 0 {
				uses[i]++
			}
		}
		oents = append(oents, indexEntry{key: ot.key(e.Orth), vals: v})
	}
	// drop unused tags, keeping kindlegen's TAGX order (by use count, then tag number)
	var tags []byte
	var tagUses []int
	for i, n := range uses {
		if n > 0 || i < 2 {
			tags = append(tags, orthTags[i])
			tagUses = append(tagUses, n)
		}
	}
	for k := range oents {
		var v [][]uint32
		for i, n := range uses {
			if n > 0 || i < 2 {
				v = append(v, oents[k].vals[i])
			}
		}
		oents[k].vals = v
	}
	tail, o1, o2 := ot.tail()
	ocnt := uint32(0)
	if ot.oneByte {
		ocnt = 1
	}
	inLang := pkg.InLang
	if inLang == "" {
		inLang = pkg.Language
	}
	outLang := pkg.OutLang
	if outLang == "" {
		outLang = pkg.Language
	}
	hdr := indxHeader{code: 65002, lng: lcid(inLang), ocnt: ocnt, oentries: uint32(len(ot.chars)), ordt1: o1, ordt2: o2}
	otagx, pos := makeTagx(tags, []int{1, 1, 1, 1}[:len(tags)], tagUses)
	for k := range oents {
		oents[k].vals = reorder(oents[k].vals, pos)
	}
	recs = append(recs, buildIndex(oents, otagx, 0, hdr, []byte(name), tail)...)

	inflIndexRec := uint32(0xffffffff)
	if hasInfl {
		inflIndexRec = uint32(len(recs))
		recs = append(recs, ix.records()...)
	}
	namesRec := uint32(len(recs))
	ntagx, _ := makeTagx([]byte{1}, []int{1}, []int{1})
	recs = append(recs, buildIndex([]indexEntry{{key: []byte(name), vals: [][]uint32{{0}}}},
		ntagx, 0, indxHeader{code: 65001, lng: 0xffffffff}, nil, nil)...)

	// --- trailing records
	rescRec := len(recs)
	recs = append(recs, pkg.resc())
	flisRec := len(recs)
	recs = append(recs, []byte("FLIS\x00\x00\x00\x08\x00A\x00\x00\x00\x00\x00\x00\xff\xff\xff\xff\x00\x01\x00\x03\x00\x00\x00\x03\x00\x00\x00\x01\xff\xff\xff\xff"))
	fcisRec := len(recs)
	recs = append(recs, fcis(len(text), tb.fragments))
	recs = append(recs, []byte{0xe9, 0x8e, 0x0d, 0x0a})

	m := mobiHeader{
		textLen: len(text), nText: nText, uncompressed: opt.Uncompressed,
		orth: uint32(firstIndex), infl: inflIndexRec, names: namesRec,
		firstNonBook: firstIndex, resc: rescRec, flis: flisRec, fcis: fcisRec,
		lang: lcid(pkg.Language), inLang: lcid(inLang), outLang: lcid(outLang),
		uid: crc32.ChecksumIEEE(text),
	}
	recs[0] = m.record0(pkg, inLang, outLang, text)
	return pdb(pdbName(pkg.Title), recs), warnings, nil
}

// tbs builds the trailing "index entries in this record" data for text record [lo,hi).
// Entries are listed in text order as runs of consecutive index ids; every group of
// 10 entries (or 5+ when a run breaks) ends with the record offset of the next entry.
func tbs(listed []*Entry, indexOf map[*Entry]int, lo, hi int) []byte {
	// listed: first, scriptable orths in text order. Take those starting in [lo,hi),
	// preceded by the entry spanning lo, if any.
	k := sort.Search(len(listed), func(i int) bool { return listed[i].Start >= lo })
	if k > 0 && listed[k-1].Start+listed[k-1].Len > lo {
		k--
	}
	var ids, starts []int
	for ; k < len(listed) && listed[k].Start < hi; k++ {
		ids = append(ids, indexOf[listed[k]])
		starts = append(starts, listed[k].Start)
	}
	if len(ids) == 0 {
		return backVWI(1) // shortcut: empty TBS for records without entries; unverified against kindlegen
	}
	type run struct{ first, n, pos int }
	var runs []run
	inGroup := 0
	for i := 0; i < len(ids); {
		r := run{first: ids[i], n: 1, pos: -1}
		inGroup++
		for i+r.n < len(ids) && ids[i+r.n] == r.first+r.n && inGroup < 10 {
			r.n++
			inGroup++
		}
		i += r.n
		if i < len(ids) && (inGroup == 10 || (inGroup >= 5 && ids[i] != ids[i-1]+1)) {
			r.pos = starts[i] - lo
			inGroup = 0
		}
		runs = append(runs, r)
	}
	var b []byte
	prev := 0
	for k, r := range runs {
		if k == 0 {
			flags := uint32(0b010)
			if r.n > 1 {
				flags |= 0b100
			}
			if r.pos >= 0 {
				flags |= 0b001
			}
			b = append(b, fwdVWI(uint32(r.first)<<3|flags)...)
			b = append(b, fwdVWI(0)...)
		} else {
			d := r.first - prev
			flags := uint32(0)
			if d < 0 {
				d, flags = -d, 0b1000
			}
			if r.n > 1 {
				flags |= 0b100
			}
			if r.pos >= 0 {
				flags |= 0b001
			}
			b = append(b, fwdVWI(uint32(d)<<4|flags)...)
		}
		if r.n > 1 {
			b = append(b, byte(r.n))
		}
		if r.pos >= 0 {
			b = append(b, fwdVWI(uint32(r.pos))...)
		}
		prev = r.first + r.n - 1
	}
	size := len(b) + 1
	if size > 0x7f {
		size++
	}
	return append(b, backVWI(uint32(size))...)
}

// fcis lists, per spine file, where its body starts and where its closing pagebreak is.
func fcis(textLen int, frags [][2]int) []byte {
	b := []byte("FCIS")
	x := uint32(32 + 16*len(frags))
	for _, v := range []uint32{20, 16, uint32(1 + 2*len(frags)), 0, uint32(textLen), 0} {
		b = be32(b, v)
	}
	for _, f := range frags {
		b = be32(be32(be32(be32(b, x), uint32(f[0])), x), uint32(f[1]))
	}
	b = be32(be32(b, x), 8)
	return append(b, 0, 1, 0, 1, 0, 0, 0, 0)
}

type mobiHeader struct {
	textLen, nText                 int
	uncompressed                   bool
	orth, infl, names              uint32
	firstNonBook, resc, flis, fcis int
	lang, inLang, outLang, uid     uint32
}

func (m mobiHeader) record0(pkg *opfPackage, inLang, outLang string, text []byte) []byte {
	comp := uint16(2)
	if m.uncompressed {
		comp = 1
	}
	r := []byte{byte(comp >> 8), byte(comp), 0, 0}
	r = be32(r, uint32(m.textLen))
	r = append(r, byte(m.nText>>8), byte(m.nText), 0x10, 0x00, 0, 0, 0, 0)

	h := make([]byte, 264)
	copy(h, "MOBI")
	set := func(off int, v uint32) { put32(h[off:], v) }
	for off := 0x18; off < 0x40; off += 4 {
		set(off, 0xffffffff)
	}
	set(0x04, 264)
	set(0x08, 2)
	set(0x0c, 65001)
	set(0x10, m.uid)
	set(0x14, 7)
	set(0x18, m.orth)
	set(0x1c, m.infl)
	set(0x20, m.names)
	set(0x40, uint32(m.firstNonBook))
	set(0x4c, m.lang)
	set(0x50, m.inLang)
	set(0x54, m.outLang)
	set(0x58, 7)
	set(0x5c, uint32(m.resc))
	set(0x70, 0x50)
	set(0x94, 0xffffffff)
	set(0x98, 0xffffffff)
	set(0xb0, 1<<16|uint32(m.resc))
	set(0xb4, 1)
	set(0xb8, uint32(m.fcis))
	set(0xbc, 1)
	set(0xc0, uint32(m.flis))
	set(0xc4, 1)
	set(0xd0, 0xffffffff) // no SRCS/CMET record
	set(0xd8, 0xffffffff)
	set(0xdc, 0xffffffff)
	set(0xe0, 3) // trailing entries: multibyte + TBS
	for off := 0xe4; off <= 0xf8; off += 4 {
		set(off, 0xffffffff)
	}
	set(0x100, 0xffffffff)

	var ex [][]byte
	add := func(t uint32, v []byte) { ex = append(ex, be32(be32(nil, t), uint32(8+len(v))), v) }
	add32 := func(t, v uint32) { add(t, be32(nil, v)) }
	for _, c := range pkg.Creators {
		add(100, []byte(c))
	}
	add(542, contentTag(m.uid))
	add(531, []byte(inLang))
	add(532, []byte(outLang))
	add(524, []byte(pkg.Language))
	add(525, []byte("horizontal-lr"))
	add32(131, 0)
	add(300, fontSignature(text))
	add32(204, 201)
	add32(205, 2)
	add32(206, 9)
	add(535, []byte("1028-0897292"))
	add32(207, 0)
	add(547, []byte("InMemory"))
	add32(125, 1)
	var exth []byte
	for i := 0; i < len(ex); i += 2 {
		exth = append(append(exth, ex[i]...), ex[i+1]...)
	}
	exth = append(be32(be32([]byte("EXTH"), uint32(12+len(exth))), uint32(len(ex)/2)), exth...)
	exth = pad4(exth)
	put32(exth[4:], uint32(len(exth)))

	title := []byte(pkg.Title)
	set(0x44, uint32(len(r)+len(h)+len(exth)))
	set(0x48, uint32(len(title)))
	r = append(append(append(r, h...), exth...), title...)
	r = append(r, 0, 0)
	r = pad4(r)
	return append(r, make([]byte, 8192)...)
}

// contentTag stands in for kindlegen's random 4-character EXTH 542 value, deterministically.
func contentTag(seed uint32) []byte {
	const alpha = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 4)
	for i := range b {
		b[i] = alpha[seed%uint32(len(alpha))]
		seed /= uint32(len(alpha))
	}
	return b
}

// fontSignature is EXTH 300: OS/2-style Unicode range bits for the characters in the text.
// shortcut: kindlegen appends a list of sample characters after the 32 header bytes; omitted.
func fontSignature(text []byte) []byte {
	// Transcribed from kindlegen (FUN_082328b0/FUN_08232590): every character of the text,
	// with entities decoded, sets its range's bit and enters that range's 4-slot ring of
	// distinct samples. Output: 32 bytes of bits, then all samples in slot order as VWIs.
	var bits [32]byte
	bits[15] = 0x80 // bit 127 is always set
	var samples [len(kgRanges)][4]uint32
	var next [len(kgRanges)]int
	add := func(c uint32) {
		if c <= 0x20 || c == 0xa0 || c == 0xad || (c >= 0x2000 && c <= 0x200f) || (c >= 0x2028 && c <= 0x202f) {
			return
		}
		r := sort.Search(len(kgRanges), func(i int) bool { return kgRanges[i][2] >= c })
		if r == len(kgRanges) || c < kgRanges[r][1] {
			return
		}
		bits[kgRanges[r][0]/8] |= 1 << (kgRanges[r][0] % 8)
		if slices.Contains(samples[r][:], c) {
			return
		}
		samples[r][next[r]] = c
		next[r] = (next[r] + 1) % 4
	}
	for i := 0; i < len(text); {
		if text[i] == '&' {
			if c, n := entityAt(text[i:]); c != 0 {
				add(c)
				i += n
				continue
			}
		}
		c, n := utf8.DecodeRune(text[i:])
		add(uint32(c))
		i += n
	}
	b := bits[:]
	for _, s := range samples {
		for _, c := range s {
			if c != 0 {
				b = append(b, fwdVWI(c)...)
			}
		}
	}
	return b
}

// entityAt decodes an entity at the start of b the way kindlegen does (FUN_08232a70):
// ';' within 15 bytes, decimal or hex numeric, or a named HTML entity. 0 means none.
func entityAt(b []byte) (c uint32, n int) {
	end := bytes.IndexByte(b[:min(len(b), 16)], ';')
	if end < 2 {
		return 0, 0
	}
	body := string(b[1:end])
	if body[0] == '#' {
		base, digits := 10, body[1:]
		if len(digits) > 0 && (digits[0] == 'x' || digits[0] == 'X') {
			base, digits = 16, digits[1:]
		}
		v, err := strconv.ParseUint(digits, base, 32)
		if err != nil || digits == "" || digits[0] == '+' {
			return 0, 0
		}
		return uint32(v), end + 1
	}
	// shortcut: Go's HTML5 entity list stands in for kindlegen's own; exotic names may differ.
	s := html.UnescapeString(string(b[:end+1]))
	if r, size := utf8.DecodeRuneInString(s); size == len(s) && s != string(b[:end+1]) {
		return uint32(r), end + 1
	}
	return 0, 0
}

// lcid maps a language tag to the Windows LCID kindlegen stores, using kindlegen's own
// table (extracted from the 2.9 binary; first entry wins for duplicate codes).
func lcid(tag string) uint32 {
	return lcids[strings.ToLower(strings.ReplaceAll(tag, "_", "-"))]
}

var lcids = map[string]uint32{
	"sq": 0x1c, "ar-dz": 0x1401, "ar-bh": 0x3c01, "ar-eg": 0xc01, "ar-jo": 0x2c01, "ar-kw": 0x3401, "ar-lb": 0x3001, "ar-ma": 0x1801,
	"ar-om": 0x2001, "ar-qa": 0x4001, "ar-sa": 0x401, "ar-sy": 0x2801, "ar-tn": 0x1c01, "ar-ae": 0x3801, "ar-ye": 0x2401, "ar": 0x1,
	"hy": 0x2b, "az": 0x82c, "eu": 0x2d, "be": 0x23, "bn": 0x45, "bg": 0x2, "ca": 0x3, "zh": 0x4,
	"zh-hans": 0x804, "zh-cn": 0x804, "zh-sg": 0x1004, "zh-hant": 0x404, "zh-hk": 0xc04, "zh-tw": 0x404, "zh-mo": 0x404, "hr": 0x1a,
	"cs": 0x5, "nl": 0x13, "nl-be": 0x813, "nl-nl": 0x413, "en-au": 0xc09, "en-bz": 0x2809, "en-ca": 0x1009, "en-ie": 0x1809,
	"en-jm": 0x2009, "en-nz": 0x1409, "en-ph": 0x3409, "en-za": 0x1c09, "en-tt": 0x2c09, "en-gb": 0x809, "en-us": 0x409, "en-zw": 0x3009,
	"en": 0x9, "et": 0x25, "fo": 0x38, "fa": 0x29, "fr-be": 0x80c, "fr-ca": 0xc0c, "fr": 0x40c, "fr-lu": 0x140c,
	"fr-mc": 0x180c, "fr-ch": 0x100c, "gl": 0x56, "gl-es": 0x456, "ka": 0x37, "de-at": 0xc07, "de": 0x407, "de-de": 0x407,
	"de-li": 0x1407, "de-lu": 0x1007, "de-ch": 0x807, "el": 0x8, "gu": 0x47, "he": 0xd, "hi": 0x39, "hu": 0xe,
	"is": 0xf, "id": 0x21, "it": 0x410, "it-ch": 0x810, "ja": 0x11, "kn": 0x4b, "kk": 0x3f, "x-kok": 0x57,
	"ko": 0x412, "la": 0xc8, "lv": 0x26, "lt": 0x427, "mk": 0x2f, "ms": 0x83e, "ml": 0x4c, "mt": 0x3a,
	"mr": 0x4e, "ne": 0x61, "nb": 0x7c14, "nn": 0x7814, "or": 0x48, "pl": 0x15, "pt-br": 0x416, "pt": 0x816,
	"pa": 0x46, "rm": 0x17, "ro-mo": 0x18, "ro": 0x18, "ru-mo": 0x19, "ru": 0x19, "sz": 0x3b, "sa": 0x4f,
	"sr": 0xc1a, "sk": 0x1b, "sl": 0x24, "sb": 0x2e, "es-ar": 0x2c0a, "es-bo": 0x400a, "es-cl": 0x340a, "es-co": 0x240a,
	"es-cr": 0x140a, "es-do": 0x1c0a, "es-ec": 0x300a, "es-sv": 0x440a, "es-gt": 0x100a, "es-hn": 0x480a, "es-mx": 0x80a, "es-ni": 0x4c0a,
	"es-pa": 0x180a, "es-py": 0x3c0a, "es-pe": 0x280a, "es-pr": 0x500a, "es": 0x40a, "es-uy": 0x380a, "es-ve": 0x200a, "es-es": 0x540a,
	"sx": 0x30, "sw": 0x41, "sv": 0x1d, "sv-fi": 0x81d, "sv-se": 0x41d, "ta": 0x49, "tt": 0x44, "te": 0x4a,
	"th": 0x1e, "ts": 0x31, "tn": 0x32, "tr": 0x1f, "uk": 0x22, "ur": 0x20, "uz": 0x843, "vi": 0x2a,
	"xh": 0x34, "zu": 0x35, "af": 0x36, "gsw": 0x84, "br": 0x7e, "co": 0x83, "da": 0x6, "fi": 0xb,
	"fy": 0x62, "frr": 0x62, "frs": 0x62, "ga": 0x3c, "lb": 0x6e, "no": 0x14, "gd": 0x91, "cy": 0x52,
	"cy-gb": 0x452, "kw": 0xc8, "gv": 0xc8, "frp": 0xc8, "sco": 0xc8,
}

// pdbName is the 32-byte PalmDB name kindlegen derives from the title.
func pdbName(title string) string {
	var b strings.Builder
	for _, c := range title {
		if c < 0x80 && (c == '_' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			b.WriteRune(c)
		} else {
			b.WriteByte('_')
		}
	}
	s := b.String()
	if len(s) > 31 {
		s = s[:12] + "-" + s[len(s)-14:] // shortcut: kindlegen's truncation of long titles is unverified
	}
	return s
}

func pdb(name string, recs [][]byte) []byte {
	h := make([]byte, 78, 78+8*len(recs)+2)
	copy(h, name)
	const t = 0x6b1a9eb7 // fixed timestamp: builds are reproducible
	put32(h[36:], t)
	put32(h[40:], t)
	copy(h[60:], "BOOKMOBI")
	put32(h[68:], uint32(2*len(recs)-1))
	h[76], h[77] = byte(len(recs)>>8), byte(len(recs))
	off := len(h) + 8*len(recs) + 2
	for i, r := range recs {
		h = be32(h, uint32(off))
		h = be32(h, uint32(2*i))
		off += len(r)
	}
	h = append(h, 0, 0)
	for _, r := range recs {
		h = append(h, r...)
	}
	return h
}
