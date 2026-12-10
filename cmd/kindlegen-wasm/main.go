//go:build js && wasm

// Command kindlegen-wasm exposes kindlegen to JavaScript:
//
//	const {mobi, warnings, error} = kindlegenBuild({"dict.opf": bytes, "content.html": bytes}, "dict.opf", {uncompressed: false})
//
// Build: GOOS=js GOARCH=wasm go build -o kindlegen.wasm ./cmd/kindlegen-wasm
// and load it with $(go env GOROOT)/lib/wasm/wasm_exec.js.
package main

import (
	"syscall/js"
	"testing/fstest"

	"kindlegen"
)

func main() {
	js.Global().Set("kindlegenBuild", js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) < 2 {
			return map[string]any{"error": "usage: kindlegenBuild(files, opfPath, [options])"}
		}
		fsys := fstest.MapFS{}
		keys := js.Global().Get("Object").Call("keys", args[0])
		for i := 0; i < keys.Length(); i++ {
			name := keys.Index(i).String()
			src := args[0].Get(name)
			b := make([]byte, src.Get("length").Int())
			js.CopyBytesToGo(b, src)
			fsys[name] = &fstest.MapFile{Data: b}
		}
		var opt kindlegen.Options
		if len(args) > 2 && args[2].Type() == js.TypeObject {
			opt.Uncompressed = args[2].Get("uncompressed").Truthy()
		}
		out, warnings, err := kindlegen.Build(fsys, args[1].String(), opt)
		ws := make([]any, len(warnings))
		for i, w := range warnings {
			ws[i] = w
		}
		res := map[string]any{"warnings": ws}
		if err != nil {
			res["error"] = err.Error()
			return res
		}
		arr := js.Global().Get("Uint8Array").New(len(out))
		js.CopyBytesToJS(arr, out)
		res["mobi"] = arr
		return res
	}))
	select {}
}
