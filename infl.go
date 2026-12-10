package kindlegen

import "slices"

// inflRule encodes how to turn base into form, as kindlegen does, on UTF-8 bytes:
// keep the longest common substring, rewrite what precedes it with start operations
// (0x01 insert, 0x04 delete) and what follows it with end operations (0x02 insert,
// 0x03 delete; bytes reversed).
func inflRule(base, form string) []byte {
	b, f := []byte(base), []byte(form)
	bi, fi, n := 0, 0, 0 // earliest longest common substring
	for i := range b {
		for j := range f {
			k := 0
			for i+k < len(b) && j+k < len(f) && b[i+k] == f[j+k] {
				k++
			}
			if k > n {
				bi, fi, n = i, j, k
			}
		}
	}
	var r []byte
	op := func(code byte, s []byte, rev bool) {
		if len(s) == 0 {
			return
		}
		s = slices.Clone(s)
		if rev {
			slices.Reverse(s)
		}
		r = append(append(r, code), s...)
	}
	if n == 0 { // nothing in common: replace the whole word from the start
		op(0x01, f, false)
		op(0x04, b, false)
		return r
	}
	op(0x01, f[:fi], false)
	op(0x04, b[:bi], false)
	op(0x02, f[fi+n:], true)
	op(0x03, b[bi+n:], true)
	return r
}

// inflIndex holds the inflection index: groups of (name, rule) pairs shared by headwords.
type inflIndex struct {
	groups   [][][2]int // per group: (name offset, rule id) pairs
	rules    [][]byte   // sorted
	names    []byte     // CNCX record contents
	nameOffs map[string]int
}

// buildInflIndex returns the index plus, per entry, its group id (-1 for none).
func buildInflIndex(entries []*Entry) (*inflIndex, []int) {
	ix := &inflIndex{nameOffs: map[string]int{}}
	groupOf := map[string]int{}
	ruleSet := map[string]bool{}
	for _, e := range entries {
		for _, f := range e.Infl {
			ruleSet[string(inflRule(e.Orth, f.Value))] = true
		}
	}
	for r := range ruleSet {
		ix.rules = append(ix.rules, []byte(r))
	}
	slices.SortFunc(ix.rules, func(a, b []byte) int { return slices.Compare(a, b) })
	ruleID := map[string]int{}
	for i, r := range ix.rules {
		ruleID[string(r)] = i
	}
	group := make([]int, len(entries))
	for i, e := range entries {
		group[i] = -1
		if len(e.Infl) == 0 {
			continue
		}
		var g [][2]int
		var sig []byte
		for _, f := range e.Infl {
			n := ix.name(f.Name)
			r := ruleID[string(inflRule(e.Orth, f.Value))]
			g = append(g, [2]int{n, r})
			sig = append(sig, fwdVWI(uint32(n))...)
			sig = append(sig, fwdVWI(uint32(r))...)
		}
		id, ok := groupOf[string(sig)]
		if !ok {
			id = len(ix.groups)
			groupOf[string(sig)] = id
			ix.groups = append(ix.groups, g)
		}
		group[i] = id
	}
	// kindlegen numbers groups in lexicographic order of their rule sequences, rules being
	// numbered by first appearance in the text; name sequences break ties.
	seen := map[int]int{}
	for _, g := range ix.groups {
		for _, nr := range g {
			if _, ok := seen[nr[1]]; !ok {
				seen[nr[1]] = len(seen)
			}
		}
	}
	order := make([]int, len(ix.groups))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		ga, gb := ix.groups[a], ix.groups[b]
		if c := slices.CompareFunc(ga, gb, func(x, y [2]int) int { return seen[x[1]] - seen[y[1]] }); c != 0 {
			return c
		}
		return slices.CompareFunc(ga, gb, func(x, y [2]int) int { return x[0] - y[0] })
	})
	newID := make([]int, len(order))
	sortedGroups := make([][][2]int, len(order))
	for n, old := range order {
		newID[old] = n
		sortedGroups[n] = ix.groups[old]
	}
	ix.groups = sortedGroups
	for i, g := range group {
		if g >= 0 {
			group[i] = newID[g]
		}
	}
	return ix, group
}

func (ix *inflIndex) name(s string) int {
	if o, ok := ix.nameOffs[s]; ok {
		return o
	}
	o := len(ix.names)
	ix.nameOffs[s] = o
	ix.names = append(ix.names, fwdVWI(uint32(len(s)))...)
	ix.names = append(ix.names, s...)
	return o
}

// records returns the index header, data records and CNCX record.
func (ix *inflIndex) records() [][]byte {
	usedBy := make([][]uint32, len(ix.rules))
	maxForms, maxUse := 0, 0
	for gi, g := range ix.groups {
		maxForms = max(maxForms, len(g))
		for _, nr := range g {
			if u := usedBy[nr[1]]; len(u) == 0 || u[len(u)-1] != uint32(gi) {
				usedBy[nr[1]] = append(u, uint32(gi))
			}
		}
	}
	for _, u := range usedBy {
		maxUse = max(maxUse, len(u))
	}
	tagx, pos := makeTagx([]byte{27, 5, 26}, []int{maxUse, maxForms, maxForms},
		[]int{len(ix.rules), len(ix.groups), len(ix.groups)})
	var entries []indexEntry
	for _, g := range ix.groups {
		var names, rules []uint32
		for _, nr := range g {
			names = append(names, uint32(nr[0]))
			rules = append(rules, uint32(len(ix.groups)+nr[1]))
		}
		entries = append(entries, indexEntry{key: nil, vals: reorder([][]uint32{nil, names, rules}, pos)})
	}
	for i, r := range ix.rules {
		entries = append(entries, indexEntry{key: r, vals: reorder([][]uint32{usedBy[i], nil, nil}, pos)})
	}
	recs := buildIndex(entries, tagx, 2, indxHeader{code: 65001, lng: 0xffffffff, ncncx: 1}, nil, nil)
	return append(recs, pad4(slices.Clone(ix.names)))
}
