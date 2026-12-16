# ggpdf

PDF documents for [ggui](https://github.com/ironpark/ggui): open one, draw
its pages, read its text, links and outline, and show it in a window. No
cgo, no WebView and no library to install.

It is the layer a PDF reader is built on, not a reader. It gives an
application the document and the widgets that show it; the toolbar, the
sidebar and what a click does are the application's.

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

| Package | What it holds |
| --- | --- |
| `ggpdf` | `Document`, the interface every backend implements, page-space geometry, and text search. It imports neither ggui nor an engine. |
| `ggpdf/pdfium` | A backend on PDFium, compiled to WebAssembly and run by wazero. |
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
| Changing a document | Possible in the engine; not exposed here yet | No |

A reader can use both: Folio for the first pages and for the search index
while PDFium starts, then PDFium for what is on screen.

Neither engine draws text set in a CJK font that the file does not embed.
Files made by current software embed their fonts.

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

## What is not here yet

- Drawing a page in tiles. A page is one image of at most
  `DefaultMaxPixels` pixels, so a deep zoom is drawn at that size and
  stretched.
- Selecting text with the pointer. `Text.CharAt` and `Text.Areas` are the
  parts it is made of.
- Forms, and annotations other than marks on text and notes.
- Pinch to zoom.

## Tests

```sh
go test ./...
```

The first run of the PDFium tests compiles the engine, which takes a few
seconds; later runs reuse it from the system's temporary directory.

## License

MIT. The engines it runs keep their own licenses: PDFium (BSD 3-Clause
and Apache 2.0) through go-pdfium (MIT) on wazero (Apache 2.0), and Folio
(Apache 2.0). ggui is Apache 2.0.
