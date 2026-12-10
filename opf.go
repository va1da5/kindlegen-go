package kindlegen

import (
	"encoding/xml"
	"fmt"
	"io/fs"
	"path"
	"strconv"
	"strings"
)

// opfPackage holds the parts of an OPF file kindlegen needs.
type opfPackage struct {
	UniqueID, Version, Xmlns string
	Title                    string
	Creators                 []string
	Language                 string
	InLang, OutLang          string
	DefaultLookupIndex       string
	Spine                    []spineItem
}

type spineItem struct{ IDRef, Href string }

func readOPF(fsys fs.FS, name string) (*opfPackage, error) {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return nil, err
	}
	var doc struct {
		UniqueID string `xml:"unique-identifier,attr"`
		Version  string `xml:"version,attr"`
		XMLName  xml.Name
		Metadata struct {
			Inner []byte `xml:",innerxml"`
		} `xml:"metadata"`
		Manifest []struct {
			ID   string `xml:"id,attr"`
			Href string `xml:"href,attr"`
		} `xml:"manifest>item"`
		Spine []struct {
			IDRef string `xml:"idref,attr"`
		} `xml:"spine>itemref"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	p := &opfPackage{UniqueID: doc.UniqueID, Version: doc.Version, Xmlns: doc.XMLName.Space}
	// Metadata may be OPF 2 (<metadata><dc:title>) or OPF 1 (<dc-metadata>/<x-metadata>); walk all leaves.
	dec := xml.NewDecoder(strings.NewReader("<m>" + string(doc.Metadata.Inner) + "</m>"))
	var cur string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch v := tok.(type) {
		case xml.StartElement:
			cur = strings.ToLower(v.Name.Local)
		case xml.EndElement:
			cur = ""
		case xml.CharData:
			s := strings.TrimSpace(string(v))
			if s == "" {
				continue
			}
			switch cur {
			case "title":
				if p.Title == "" {
					p.Title = s
				}
			case "creator":
				p.Creators = append(p.Creators, s)
			case "language":
				if p.Language == "" {
					p.Language = s
				}
			case "dictionaryinlanguage":
				p.InLang = s
			case "dictionaryoutlanguage":
				p.OutLang = s
			case "defaultlookupindex":
				p.DefaultLookupIndex = s
			}
		}
	}
	hrefs := map[string]string{}
	for _, it := range doc.Manifest {
		hrefs[it.ID] = it.Href
	}
	dir := path.Dir(name)
	for _, it := range doc.Spine {
		h, ok := hrefs[it.IDRef]
		if !ok {
			return nil, fmt.Errorf("%s: spine item %q not in manifest", name, it.IDRef)
		}
		p.Spine = append(p.Spine, spineItem{IDRef: it.IDRef, Href: path.Join(dir, h)})
	}
	if len(p.Spine) == 0 {
		return nil, fmt.Errorf("%s: empty spine", name)
	}
	return p, nil
}

// resc builds kindlegen's RESC record: the OPF with metadata emptied and skeleton ids on the spine.
func (p *opfPackage) resc() []byte {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>`)
	fmt.Fprintf(&b, `<metadata unique-identifier="%s" version="%s" xmlns="%s">`, p.UniqueID, p.Version, p.Xmlns)
	b.WriteString(`<dc-metadata xmlns:dc="http://purl.org/dc/elements/1.1/"></dc-metadata><x-metadata></x-metadata></metadata><spine>`)
	for i, it := range p.Spine {
		if i == 0 { // kindlegen only tags the first itemref
			fmt.Fprintf(&b, `<itemref idref="%s" skelid="0"/>`, it.IDRef)
		} else {
			fmt.Fprintf(&b, `<itemref idref="%s"/>`, it.IDRef)
		}
	}
	b.WriteString(`</spine>`)
	xml := b.String()
	size := strings.ToUpper(strconv.FormatInt(int64(len(xml)), 32)) // XML length in base 32 (0-9A-V)
	head := "size=" + size + "&version=1&type=1"
	body := head + xml
	rec := make([]byte, 16, 16+4096)
	copy(rec, "RESC")
	put32(rec[4:], 16)
	put32(rec[8:], 1)
	put32(rec[12:], uint32(len(head)))
	rec = append(rec, body...)
	for len(rec) < 16+4096 || len(rec)%4 != 0 {
		rec = append(rec, 0)
	}
	return rec
}
