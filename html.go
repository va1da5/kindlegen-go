package kindlegen

import (
	"bytes"
	"fmt"
	"strings"
)

// Iform is one <idx:iform> inflected form.
type Iform struct{ Name, Value string }

// Entry is one dictionary headword (<idx:orth>) and the text range of its <idx:entry>.
type Entry struct {
	Orth       string
	Infl       []Iform
	Start, Len int
	Seq        int    // order of appearance, used as a stable sort tie-breaker
	Primary    *Entry // first <idx:orth> of the same <idx:entry>; nil for the first itself
	Scriptable bool   // <idx:entry scriptable="yes">: only these get a length
}

// textBuilder turns source XHTML into kindlegen's MOBI7 markup.
type textBuilder struct {
	buf        []byte
	ws         bool // previous output byte is a collapsed whitespace (or we are at body start)
	entries    []*Entry
	open       []*Entry // entries of the current <idx:entry>, one per <idx:orth>
	inEntry    bool
	entStart   int
	scriptable bool
	anchors    map[string]int
	links      []link // filepos placeholders to patch
	ol         []int  // <ol>/<ul> counters; -1 for <ul>
	orthText   *strings.Builder
	warn       func(string, ...any)
	fragments  [][2]int // FCIS: body start and closing pagebreak position per spine file
}

type link struct {
	at     int // offset of the 10 digit placeholder
	target string
}

const htmlHead = "<html><head><guide></guide></head><body>"

func newTextBuilder(warn func(string, ...any)) *textBuilder {
	return &textBuilder{buf: []byte(htmlHead), anchors: map[string]int{}, warn: warn}
}

// addFile appends the <body> content of one spine document.
func (t *textBuilder) addFile(src []byte) {
	body := src
	if i := indexFold(body, "<body"); i >= 0 {
		body = body[i:]
		if j := bytes.IndexByte(body, '>'); j >= 0 {
			body = body[j+1:]
		}
	}
	if i := indexFold(body, "</body"); i >= 0 {
		body = body[:i]
	}
	start := len(t.buf)
	t.ws = true // leading whitespace in <body> is dropped
	for i := 0; i < len(body); {
		if body[i] != '<' {
			j := bytes.IndexByte(body[i:], '<')
			if j < 0 {
				j = len(body) - i
			}
			t.text(body[i : i+j])
			i += j
			continue
		}
		if bytes.HasPrefix(body[i:], []byte("<!--")) {
			j := bytes.Index(body[i:], []byte("-->"))
			if j < 0 {
				break
			}
			i += j + 3
			continue
		}
		j := tagEnd(body, i)
		t.tag(body[i+1 : j])
		i = j + 1
	}
	if !t.ws {
		t.buf = append(t.buf, ' ')
	}
	t.fragments = append(t.fragments, [2]int{start, len(t.buf) - 1})
	t.buf = append(t.buf, "<mbp:pagebreak/>"...)
}

// finish closes the document and resolves filepos links.
func (t *textBuilder) finish() []byte {
	t.buf = append(t.buf, "</body></html>"...)
	for _, l := range t.links {
		pos, ok := t.anchors[l.target]
		if !ok {
			t.warn("hyperlink target not found: #%s", l.target)
		}
		copy(t.buf[l.at:], fmt.Sprintf("%010d", pos))
	}
	return t.buf
}

func (t *textBuilder) text(s []byte) {
	if t.orthText != nil {
		t.orthText.Write(s)
	}
	for _, c := range s {
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' {
			if !t.ws {
				t.buf = append(t.buf, ' ')
				t.ws = true
			}
			continue
		}
		t.buf = append(t.buf, c)
		t.ws = false
	}
}

func (t *textBuilder) tag(raw []byte) {
	closing := len(raw) > 0 && raw[0] == '/'
	if closing {
		raw = raw[1:]
	}
	selfClose := len(raw) > 0 && raw[len(raw)-1] == '/'
	if selfClose {
		raw = raw[:len(raw)-1]
	}
	name, attrs := parseTag(raw)
	if name == "" || name[0] == '!' || name[0] == '?' {
		return
	}
	if strings.HasPrefix(name, "idx:") {
		t.idxTag(name, attrs, closing, selfClose)
		return
	}
	pos := len(t.buf)
	var b strings.Builder
	b.WriteByte('<')
	if closing {
		b.WriteByte('/')
	}
	b.WriteString(name)
	switch {
	case closing && (name == "ol" || name == "ul"):
		if len(t.ol) > 0 {
			t.ol = t.ol[:len(t.ol)-1]
		}
	case !closing && name == "ol":
		t.ol = append(t.ol, 0)
	case !closing && name == "ul":
		t.ol = append(t.ol, -1)
	}
	for _, a := range attrs {
		switch a.name {
		case "class", "style":
			// shortcut: CSS is not converted to MOBI7 formatting; upgrade if dictionaries rely on styling
			continue
		case "id", "name":
			t.anchors[a.val] = pos
			b.WriteByte(' ')
			continue
		case "href":
			if k := strings.IndexByte(a.val, '#'); k >= 0 && !strings.Contains(a.val[:k], ":") {
				b.WriteString("  filepos=")
				t.links = append(t.links, link{at: pos + b.Len(), target: a.val[k+1:]})
				b.WriteString("0000000000 ")
				continue
			}
		}
		fmt.Fprintf(&b, " %s=\"%s\"", a.name, a.val)
	}
	if !closing && name == "li" && len(t.ol) > 0 && t.ol[len(t.ol)-1] >= 0 {
		t.ol[len(t.ol)-1]++
		fmt.Fprintf(&b, " value=\"%d\"", t.ol[len(t.ol)-1])
	}
	if selfClose {
		b.WriteByte('/')
	}
	b.WriteByte('>')
	t.buf = append(t.buf, b.String()...)
	t.ws = false
}

func (t *textBuilder) idxTag(name string, attrs []attr, closing, selfClose bool) {
	get := func(k string) (string, bool) {
		for _, a := range attrs {
			if a.name == k {
				return a.val, true
			}
		}
		return "", false
	}
	switch name {
	case "idx:entry":
		if closing {
			for _, e := range t.open {
				e.Len = len(t.buf) - t.entStart
			}
			t.open, t.inEntry = nil, false
			t.ws = true // kindlegen drops whitespace right after </idx:entry>
		} else {
			t.inEntry, t.entStart, t.open = true, len(t.buf), nil
			v, _ := get("scriptable")
			t.scriptable = v == "yes"
		}
	case "idx:orth":
		if closing {
			if t.orthText != nil {
				e := t.open[len(t.open)-1]
				e.Orth = strings.Join(strings.Fields(t.orthText.String()), " ")
				t.orthText = nil
			}
			return
		}
		if !t.inEntry {
			t.warn("<idx:orth> outside <idx:entry> ignored")
			return
		}
		e := &Entry{Start: t.entStart, Seq: len(t.entries), Scriptable: t.scriptable}
		if len(t.open) > 0 {
			e.Primary = t.open[0]
		}
		v, ok := get("value")
		e.Orth = v
		t.open = append(t.open, e)
		t.entries = append(t.entries, e)
		if !ok && !selfClose {
			t.orthText = &strings.Builder{}
		}
	case "idx:iform":
		if closing || len(t.open) == 0 {
			return
		}
		v, _ := get("value")
		n, _ := get("name")
		e := t.open[len(t.open)-1]
		e.Infl = append(e.Infl, Iform{Name: n, Value: v})
	}
}

type attr struct{ name, val string }

// parseTag splits "name a=b c='d' e" into a lowercase name and attributes.
func parseTag(raw []byte) (string, []attr) {
	s := string(raw)
	i := 0
	skip := func() {
		for i < len(s) && strings.ContainsRune(" \t\r\n", rune(s[i])) {
			i++
		}
	}
	word := func() string {
		j := i
		for i < len(s) && !strings.ContainsRune(" \t\r\n=", rune(s[i])) {
			i++
		}
		return strings.ToLower(s[j:i])
	}
	name := word()
	var attrs []attr
	for {
		skip()
		if i >= len(s) {
			return name, attrs
		}
		a := attr{name: word()}
		if a.name == "" { // stray '='
			i++
			continue
		}
		skip()
		if i < len(s) && s[i] == '=' {
			i++
			skip()
			if i < len(s) && (s[i] == '"' || s[i] == '\'') {
				q := s[i]
				j := strings.IndexByte(s[i+1:], q)
				if j < 0 {
					j = len(s) - i - 1
				}
				a.val = s[i+1 : i+1+j]
				i += j + 2
			} else {
				j := i
				for i < len(s) && !strings.ContainsRune(" \t\r\n", rune(s[i])) {
					i++
				}
				a.val = s[j:i]
			}
		}
		attrs = append(attrs, a)
	}
}

// tagEnd returns the index of the '>' closing the tag that starts at i, honoring quotes.
func tagEnd(b []byte, i int) int {
	var q byte
	for j := i + 1; j < len(b); j++ {
		switch c := b[j]; {
		case q != 0:
			if c == q {
				q = 0
			}
		case c == '"' || c == '\'':
			q = c
		case c == '>':
			return j
		}
	}
	return len(b) - 1
}

func indexFold(b []byte, s string) int {
	return bytes.Index(bytes.ToLower(b), []byte(s))
}
