# kindlegen-go

> **Disclaimer**: This was mostly made with Claude Code.

A pure-Go reimplementation of Amazon kindlegen 2.9's **dictionary** path: OPF + XHTML
with `idx:entry` / `idx:orth` / `idx:infl` markup in, a Kindle MOBI7 dictionary out.
The output supports lookup of highlighted words, including inflected forms. There is
no cgo and no OS access beyond the `fs.FS` you pass, so it builds for WebAssembly.

The format was recovered by building probe dictionaries with the original binary and
diffing the records, plus static analysis of the binary (rea + Ghidra). `go test`
compares every record of our output against kindlegen-built references in `testdata/`.

## Use

See [DICTIONARY.md](DICTIONARY.md) for how to write the dictionary source (OPF and `idx:` markup).

```sh
go run ./cmd/kindlegen dict.opf            # writes dict.mobi next to dict.opf
go run ./cmd/kindlegen dict.opf -c0 -o my.mobi
```

As a library:

```go
data, warnings, err := kindlegen.Build(os.DirFS("src"), "dict.opf", kindlegen.Options{})
```

### WebAssembly

```sh
GOOS=wasip1 GOARCH=wasm go build -o kindlegen.wasm ./cmd/kindlegen        # WASI CLI
GOOS=js GOARCH=wasm go build -o kindlegen.wasm ./cmd/kindlegen-wasm       # browser / Node
```

The `js` build defines `kindlegenBuild(files, opfPath, {uncompressed})`, where `files`
maps paths to `Uint8Array`s. It returns `{mobi, warnings, error}`. Load it with
`$(go env GOROOT)/lib/wasm/wasm_exec.js`.

### Browser demo

`web/index.html` is a small dictionary editor. You fill in the book details, add headwords
with inflected forms and rich-text meanings, and download the built `.mobi`. Everything
runs in the browser, and work is autosaved to localStorage.

```sh
web/build.sh                          # builds web/kindlegen.wasm, copies wasm_exec.js
python3 -m http.server -d web 8080    # then open http://localhost:8080
```

## What matches kindlegen byte for byte

Everything kindlegen writes for a dictionary, apart from the items below: PalmDOC
compression, text transform, TBS trailers, the orth index (including the ORDT collation
tables, recovered from the binary), the inflection and names indexes, the EXTH 300 font
signature, RESC, FLIS, FCIS and language IDs. The 8 cases in `testdata/` match record for
record. A 100,000-entry dictionary matches too, except for one bit noted below.

## Known differences

- kindlegen's random or time-based values (PDB timestamp, uid, EXTH 542) are fixed
  here. CMET (build log) and SRCS (source archive) are not written.
- kindlegen sometimes leaves a stray 0x10 bit in a text record's multibyte-trailer byte
  (uninitialised memory; readers use only the low 2 bits). We write it clean.
- Not supported: `spell="yes"` spell index (ignored), `-c2` huffdic compression (falls
  back to `-c1`), CSS-to-MOBI formatting (`class`/`style` are dropped), images, ligature
  slots (æ, ß, œ in headwords) in the ORDT, and non-dictionary books.

## References

- [Amazon Kindle Publishing Guidelines](https://kindlegen.s3.amazonaws.com/AmazonKindlePublishingGuidelines.pdf)
