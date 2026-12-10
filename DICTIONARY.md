# Writing a Kindle dictionary for kindlegen-go

This guide covers the input kindlegen-go accepts and how it becomes a Kindle dictionary
(`.mobi`) that looks up highlighted words. The input format is the one Amazon kindlegen 2.9
uses, so existing kindlegen dictionary sources work unchanged.

## 1. What you need

A dictionary source is a folder containing:

| File | Purpose |
|---|---|
| `dict.opf` | Package file: title, languages, and the list of content files. Any name works. |
| One or more `.html` / `.xhtml` files | The entries, marked up with `idx:` tags. |

Build it:

```sh
kindlegen dict.opf                 # writes dict.mobi next to dict.opf
kindlegen dict.opf -o my-dict.mobi # choose the output name
kindlegen dict.opf -c0             # no compression (larger file, faster build)
```

The exit code is 0 on success, 1 if the build produced warnings (the file is still
written), and 2 for usage errors. `-verbose` prints the output size. kindlegen's other
switches (`-c2`, `-dont_append_source`, `-western`, `-gif`) are accepted for
compatibility and have no effect. `-c2` falls back to `-c1`.

## 2. The OPF file

```xml
<?xml version="1.0" encoding="utf-8"?>
<package unique-identifier="uid" version="2.0" xmlns="http://www.idpf.org/2007/opf">
  <metadata>
    <dc-metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
      <dc:Identifier id="uid">my-dictionary-001</dc:Identifier>
      <dc:Title>Lithuanian–English Dictionary</dc:Title>
      <dc:Language>lt</dc:Language>
      <dc:Creator>Your Name</dc:Creator>
    </dc-metadata>
    <x-metadata>
      <DictionaryInLanguage>lt</DictionaryInLanguage>
      <DictionaryOutLanguage>en</DictionaryOutLanguage>
      <DefaultLookupIndex>default</DefaultLookupIndex>
    </x-metadata>
  </metadata>
  <manifest>
    <item id="content" href="content.html" media-type="application/xhtml+xml"/>
  </manifest>
  <spine>
    <itemref idref="content"/>
  </spine>
</package>
```

### Metadata fields

Element names are matched case-insensitively, with or without the `dc:` prefix. Both
the OPF 1 layout (`<dc-metadata>` / `<x-metadata>`, shown above) and the flat OPF 2
layout (`<metadata><dc:title>…`) are read.

| Field | Required | Meaning |
|---|---|---|
| `Title` | yes | Book title shown on the device. The first one wins. |
| `Language` | yes | Language of the book (BCP 47 tag such as `en`, `en-us`, `lt`, `de`). |
| `DictionaryInLanguage` | **yes, for lookup** | Language of the **headwords**. The Kindle offers the dictionary for books in this language. Defaults to `Language` if missing. |
| `DictionaryOutLanguage` | **yes, for lookup** | Language of the **definitions**. Defaults to `Language` if missing. |
| `DefaultLookupIndex` | recommended | Name of the lookup index. Use `default`. If missing, `default` is used. |
| `Creator` | optional | Author. Repeat for several authors. |
| `Identifier` | recommended | Referenced by `unique-identifier` on `<package>`. |

Language tags are converted with kindlegen's own language table (174 codes). An unknown
code is stored as 0, and the Kindle then won't pick the dictionary up automatically, so
use a common code. Region variants (`en-gb`, `pt-br`, …) are supported.

### Manifest and spine

- Every `<itemref idref>` in the spine must name a manifest `<item id>`. Otherwise the build fails.
- Content files are concatenated **in spine order** with a page break between them.
  Splitting a big dictionary into several files is fine.
- `href` paths are relative to the OPF file.
- Other manifest items (CSS, images, NCX) are allowed but not used.

## 3. Content files

Each content file is an XHTML document. Only what is inside `<body>…</body>` is used.
Declare the `idx` and `mbp` namespaces so other tools (and Amazon's kindlegen) accept the file:

```html
<html xmlns:idx="https://kindlegen.s3.amazonaws.com/AmazonKindlePublishingGuidelines.pdf"
      xmlns:mbp="https://kindlegen.s3.amazonaws.com/AmazonKindlePublishingGuidelines.pdf">
<head><meta http-equiv="Content-Type" content="text/html; charset=utf-8"/></head>
<body>
<mbp:frameset>

  <idx:entry name="default" scriptable="yes" spell="yes">
    <idx:orth value="namas"><b>namas</b>
      <idx:infl>
        <idx:iform name="gen" value="namo"/>
        <idx:iform name="loc" value="name"/>
        <idx:iform name="pl"  value="namai"/>
      </idx:infl>
    </idx:orth>
    <p><i>n.</i> house; home</p>
  </idx:entry>
  <hr/>

  <idx:entry name="default" scriptable="yes" spell="yes">
    <idx:orth value="gražus"><b>gražus</b></idx:orth>
    <p><i>adj.</i> beautiful</p>
  </idx:entry>
  <hr/>

</mbp:frameset>
</body>
</html>
```

Files must be **UTF-8**.

### 3.1 `<idx:entry>`: one dictionary entry

Wraps everything belonging to one entry: headword(s), inflections and definition. The
text between `<idx:entry>` and `</idx:entry>` is what the Kindle shows in the lookup pop-up.

| Attribute | Value | Effect |
|---|---|---|
| `scriptable` | `yes` | **Always set this.** It stores the entry's length so the pop-up shows the whole definition. Without it the entry gets only a start position. |
| `name` | `default` | Index name. Should match `DefaultLookupIndex`. Read for compatibility only; all entries go into the one lookup index. |
| `spell` | `yes` | Accepted and ignored. The spell-check index is not generated. |

Rules:
- Entries must not be nested.
- Put a separator (`<hr/>`, or nothing) **between** entries, not inside them, so it doesn't appear in the pop-up.
- Whitespace right after `</idx:entry>` is dropped.

### 3.2 `<idx:orth>`: the headword

The word the Kindle matches against the highlighted word. It must be inside `<idx:entry>`.

The headword is taken from:
1. the `value` attribute, if present (recommended), otherwise
2. the text inside `<idx:orth>…</idx:orth>`, with tags removed and whitespace collapsed.

```html
<idx:orth value="colour"><b>colour</b></idx:orth>   <!-- headword: colour -->
<idx:orth><b>colour</b></idx:orth>                  <!-- headword: colour -->
<idx:orth value="colour"/>                          <!-- headword: colour, nothing displayed -->
```

`<idx:orth>` itself is removed from the output, but its content (e.g. `<b>colour</b>`)
stays in the displayed text.

**Several headwords for one entry.** Put several `<idx:orth>` elements in the same
entry. The first one is the main headword. The others are stored as references to it,
so looking up any of them opens the same entry:

```html
<idx:entry name="default" scriptable="yes">
  <idx:orth value="color"><b>color</b></idx:orth>
  <idx:orth value="colour"/>
  <p>the property of reflecting light of a particular wavelength</p>
</idx:entry>
```

**The same headword in several entries** (homonyms) is allowed. All of them are
indexed, in text order.

An `<idx:orth>` outside an entry is ignored with a warning. An empty headword gives a warning.

### 3.3 `<idx:infl>` and `<idx:iform>`: inflected forms

Inflections let a highlighted *inflected* word (e.g. "namo", "went", "Häuser") find its
headword. Put `<idx:iform>` elements inside the `<idx:orth>` they belong to.
`<idx:infl>` is just a container. It is optional, but use it for compatibility.

| Attribute | Required | Meaning |
|---|---|---|
| `value` | yes | The inflected form as it appears in text. |
| `name` | no | Label of the grammatical form (`pl`, `gen`, `past`…). Stored in the index; not shown to the reader. |

How it works: kindlegen-go does not store each form as text. It stores the *edit*
(prefix/suffix insertions and deletions) that turns the form back into the headword, and
shares identical edits across entries. Thousands of regular forms therefore cost little
space. You don't need to do anything special for this. Just list every form.

Tips:
- List the real forms, including irregular ones (`go` → `went`, `gone`).
- Don't repeat the headword itself as an iform.
- An iform applies to the headword of the `<idx:orth>` it sits in.

### 3.4 Other markup

The definition can use ordinary HTML. It is written into the book much like kindlegen does:

| Input | Output |
|---|---|
| Tags and attribute names | Kept, lower-cased (`<B>` → `<b>`). |
| `<b> <i> <u> <p> <br/> <hr/> <ol> <ul> <li> <sup> <sub> <div> <span> <blockquote> <small> <big> <font>` | Kept as is. Ordered-list items get `value="N"` numbers. |
| `class="…"`, `style="…"` | **Dropped.** CSS is not converted, so use plain HTML tags for formatting. |
| `id="x"` / `name="x"` | Become link targets. |
| `<a href="#x">` | Internal link to the element with `id="x"`, resolved to a file position. A missing target gives a warning. Works across content files. |
| `<a href="http://…">` | Kept unchanged. |
| `<!-- comments -->` | Removed. |
| Entities (`&amp;`, `&eacute;`, `&#x105;`) | Passed through unchanged; the Kindle renders them. |
| Whitespace | Runs of spaces, tabs and newlines collapse to one space. Leading whitespace in `<body>` is dropped. |
| `<mbp:frameset>`, `<mbp:pagebreak/>` | Kept. `<mbp:frameset>` around all entries is the conventional dictionary layout. |

Images are not supported.

## 4. How lookup matches words

- Entries are sorted with kindlegen's collation. It ignores **case** and Latin
  **diacritics** when ordering (`Apple`, `apple`, `äpple` sort together), with Latin
  letters first and other scripts after them by code point.
- Latin-script headwords are stored in a compact one-byte form using a per-dictionary
  character table. Headwords containing Greek, Cyrillic, CJK or other non-Latin
  characters switch the whole index to two-byte form automatically. Both work; nothing
  to configure.
- **Known gap:** headwords containing the ligatures **æ, ß or œ** are indexed, but
  kindlegen handles these with an extra ligature table that this tool doesn't produce.
  Lookup of such words may fail on the device. Where possible, add a spelled-out
  variant as an extra headword or iform (`strasse` for `straße`, `aesthetic` for `æsthetic`).

## 5. Checklist

- [ ] `dict.opf` has `Title`, `Language`, `DictionaryInLanguage`, `DictionaryOutLanguage` and `DefaultLookupIndex` = `default`.
- [ ] Every spine `itemref` has a matching manifest item; files are UTF-8.
- [ ] Every entry is `<idx:entry name="default" scriptable="yes">…</idx:entry>`, not nested.
- [ ] Every entry has at least one `<idx:orth>`, preferably with `value="…"`.
- [ ] Inflected forms are `<idx:iform value="…"/>` inside the `<idx:orth>` they belong to.
- [ ] Formatting uses HTML tags, not CSS classes.
- [ ] The build finishes with no warnings (exit code 0).

## 6. Installing and testing on a Kindle

1. Copy the `.mobi` into the Kindle's `documents/dictionaries` folder over USB, or into
   `documents`. Newer firmware moves dictionaries automatically.
2. Open a book whose language matches `DictionaryInLanguage`.
3. Long-press a word. If your dictionary isn't the one used, tap the dictionary name in
   the pop-up and select it (or set it in *Settings → Language & Dictionaries → Dictionaries*).
4. Test a base form, an inflected form, and a word that differs only in case.

## 7. Messages

| Message | Cause | Fix |
|---|---|---|
| `no <idx:orth> entries found: not a dictionary` | No headwords in any spine file. | Check the markup and that the files are in the spine. |
| `spine item "x" not in manifest` | `itemref idref` with no matching `item id`. | Fix the OPF. |
| `empty spine` | No `<itemref>`. | Add the content files to the spine. |
| `<idx:orth> outside <idx:entry> ignored` | Headword not inside an entry. | Wrap it in `<idx:entry>`. |
| `empty headword at text offset N` | `<idx:orth/>` with no value and no text. | Add `value="…"`. |
| `hyperlink target not found: #x` | `href="#x"` with no `id="x"`. | Add the target or fix the link. |

## 8. Building in the browser (WebAssembly)

The same build runs client-side. See the README for the `kindlegenBuild(files, "dict.opf")`
JavaScript API: pass every source file as a `Uint8Array` keyed by its path relative to the
OPF's folder, and you get back the `.mobi` bytes plus the warnings above.
