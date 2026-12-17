<div align="center">

# GGPDF

PDF documents for [GGUI](https://github.com/ironpark/ggui).

</div>

Render pages, extract text, links and outlines, and display. No cgo, no WebView and no library to install.

## Quickstart

```go
doc, err := folio.Open("book.pdf")
if err != nil {
	log.Fatal(err)
}
defer doc.Close()

view := pdfview.New(doc)
ggui.NewApp(ggui.AppConfig{Title: "book.pdf", Width: 900, Height: 1000},
	func(b ggui.Build) ggui.Widget { return view.Pages() }).Run()
```

## Packages

| Package | Description |
| --- | --- |
| `ggpdf` | `Document`, the interface every backend implements, page-space geometry, and text search. It imports neither ggui nor an engine. |
| `ggpdf/pdfium` | A backend on PDFium, compiled to WebAssembly and run by wazero, or a native PDFium library. |
| `ggpdf/folio` | A backend on Folio, a renderer written in Go. |
| `ggpdf/pdfview` | The ggui widgets: one page, or all of them in a column that scrolls and zooms, with overlays. |

`examples/viewer` puts them together: a toolbar, links that can be
followed and a search that marks its matches.

```sh
go run ./examples/viewer book.pdf
go run ./examples/viewer -engine folio -page 12 -find lemma book.pdf
```

## Page space

Every position ggpdf reports, a character's box, a link's area, the point
a link leads to, is in page space: points (1/72 inch) from the top left
corner of the page as it is shown, y growing downward, with the page's
rotation and cropping already applied. A page drawn at scale `s` has the
point `(x, y)` at pixel `(x*s, y*s)`, so nothing above a backend deals
with a PDF's own coordinates.

## Choosing a backend

| | `pdfium` | `folio` |
| --- | --- | --- |
| Start | Compiles the engine on a machine's first run (seconds, a few hundred MiB); a fraction of a second after that with `Options.CacheDir` | Immediate |
| Drawing | The reference: what Chromium shows | Faster on most pages; some CMYK images come out in wrong colors |
| Text of a whole document | Slower, and memory grows on image-heavy files | About three times faster |
| Concurrency | One call at a time for the whole engine | Pages are drawn side by side |
| Changing a document | Read, edit, and save annotations | No |

A reader can use both: Folio for the first pages and for the search index
while PDFium starts, then PDFium for what is on screen.

Neither engine draws text set in a CJK font that the file does not embed.
Files made by current software embed their fonts.

### Running PDFium natively

An application that ships a PDFium library can run it natively instead of
the WebAssembly build, through purego, still without cgo:

```go
engine, err := pdfium.New(pdfium.Options{Library: "/path/to/libpdfium.so"})
```

Everything else, annotations and saving included, is the same. Native
PDFium starts at once and draws pages about twice as fast. In return:

- The application ships the library for each system it runs on, such as
  the builds of [pdfium-binaries](https://github.com/bblanchon/pdfium-binaries),
  on amd64 or arm64.
- It runs in no sandbox: a document that crashes PDFium crashes the
  application with it. WebAssembly keeps a fault inside the engine.
- A process loads one library and keeps it. Its engines share it and run
  one call at a time between them, where WebAssembly engines run side by
  side.

WebAssembly stays the default, and the one to use unless the start or the
speed of drawing matters more than these.

## Showing a document

A `pdfview.View` is one document on screen: the zoom, and where the
column of pages is scrolled to.

```go
view := pdfview.New(doc)

view.Pages()              // every page, scrolling; Ctrl+wheel zooms
view.Page(3)              // one page, for a preview or a thumbnail

view.Zoom()               // ggui.Source[float64], logical pixels per point
view.Current()            // ggui.Source[int], the page at the top
view.SetZoom(u, 1.5)      // keeps the place at the middle of the top
view.SetZoomAt(u, 2, at)  // keeps the place at a point of the window
view.ZoomToWidth(u)
view.GoTo(u, link.Target) // a page, or a point on one
```

Pages are drawn off the UI goroutine at the pixels of the screen they are
on, only in and around the window, and again when the zoom changes; the
last drawing stays, stretched, until the sharp one is ready.

An overlay lays widgets over each page, in page space:

```go
view.SetOverlay(func(page int) ggui.Widget {
	return widget.Stack().Expand().
		Over(pdfview.Highlights(view, matches(page), yellow)).
		Over(pdfview.Pointer(view, func(u ggui.UI, ev ggui.PointerEvent, at ggpdf.Point) bool {
			link, ok := ggpdf.LinkAt(links(page), at)
			if ok && ev.Kind == ggui.PointerTap {
				view.GoTo(u, link.Target)
			}
			return ok
		}))
})
```

## Searching

```go
text, err := doc.Text(ctx, page)
for _, match := range text.Find("fundamental theorem") {
	areas := text.Areas(match) // one Rect for each line of the match
}
```

`Find` ignores case and treats any run of white space as one space, so a
phrase is found across the end of a line.

## Annotations

A PDFium document is also a `ggpdf.Annotator`. It reads the highlights,
underlines, strike-outs and notes of a page, adds and changes them, and
saves the document with them, appended to the file as it was, which leaves the
bytes a signature signs as they were. Other readers show them as they are
shown here, but for the colour of a note: PDFium draws every note yellow.

```go
an := doc.(ggpdf.Annotator)
mark, err := an.AddAnnotation(ctx, page, ggpdf.Annotation{
	Kind:     ggpdf.Highlight,
	Lines:    text.Areas(match),
	Color:    color.NRGBA{255, 230, 0, 255},
	Contents: "a comment on it",
})
err = an.Save(ctx, file)
```

Changes stay with the open document until `Save`. Folio reads only.

## Tests

```sh
go test ./...
```

Note that the first run of the PDFium tests compiles the engine, which takes a few
seconds.

To run the PDFium tests on a native library instead, name it:

```sh
GGPDF_PDFIUM_LIBRARY=/path/to/libpdfium.so go test ./pdfium
```

With Nix, `nix develop` gives a shell with Go and the libraries the viewer
example draws with, and `nix develop .#native` one whose tests run on a
native PDFium. `nix flake check` runs the tests on both, and
`nix run . -- book.pdf` opens the viewer.

## License

[MIT](./LICENSE)

Special thanks to [PDFium](https://pdfium.googlesource.com/pdfium/), [go-pdfium](https://github.com/klippa-app/go-pdfium), [wazero](https://github.com/wazero/wazero), [Folio](https://github.com/gen2brain/folio), and [GGUI](https://github.com/ironpark/ggui).
