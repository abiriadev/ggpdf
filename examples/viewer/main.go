// Command viewer reads a PDF: a column of pages to scroll and zoom, links
// to follow and a search that marks what it finds.
//
//	go run ./examples/viewer book.pdf
//	go run ./examples/viewer -engine folio -page 12 -find lemma book.pdf
//
// It shows what an application adds to pdfview: a toolbar, and an overlay
// for every page that knows the page's links and the search's matches.
package main

import (
	"context"
	"flag"
	"fmt"
	"image/color"
	"log"
	"os"
	"path/filepath"

	"github.com/abiriadev/ggpdf"
	"github.com/abiriadev/ggpdf/folio"
	"github.com/abiriadev/ggpdf/pdfium"
	"github.com/abiriadev/ggpdf/pdfview"
	"github.com/ironpark/ggui"
	"github.com/ironpark/ggui/ui"
	"github.com/ironpark/ggui/widget"
)

func main() {
	engine := flag.String("engine", "pdfium", "the engine to read with: pdfium or folio")
	page := flag.Int("page", 1, "the page to open at")
	find := flag.String("find", "", "text to search for")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: viewer [-engine pdfium|folio] [-page n] [-find text] file.pdf")
		os.Exit(2)
	}
	path := flag.Arg(0)
	doc, closeEngine, err := open(*engine, path)
	if err != nil {
		log.Fatal(err)
	}
	defer closeEngine()
	defer doc.Close()

	err = ggui.NewApp(ggui.AppConfig{
		ID:     "dev.ggpdf.viewer",
		Title:  filepath.Base(path),
		Width:  900,
		Height: 1000,
	}, func(b ggui.Build) ggui.Widget {
		v := newViewer(doc, *find)
		b.Port().Post(func(u ggui.UI) { v.view.GoToPage(u, *page-1) })
		return v.build(b)
	}).Run()
	if err != nil {
		log.Fatal(err)
	}
}

func open(engine, path string) (ggpdf.Document, func(), error) {
	switch engine {
	case "folio":
		doc, err := folio.Open(path)
		return doc, func() {}, err
	case "pdfium":
		// Compiled once for the machine and kept here.
		cache, err := os.UserCacheDir()
		if err != nil {
			return nil, nil, err
		}
		e, err := pdfium.New(pdfium.Options{CacheDir: filepath.Join(cache, "ggpdf", "pdfium")})
		if err != nil {
			return nil, nil, err
		}
		doc, err := e.Open(path)
		if err != nil {
			e.Close()
			return nil, nil, err
		}
		return doc, func() { e.Close() }, nil
	}
	return nil, nil, fmt.Errorf("no engine named %q", engine)
}

type viewer struct {
	doc  ggpdf.Document
	view *pdfview.View
	// query is what the search field holds and found the areas of its
	// matches, by page.
	query *ggui.StateValue[string]
	found *ggui.StateValue[map[int][]ggpdf.Rect]
}

func newViewer(doc ggpdf.Document, query string) *viewer {
	v := &viewer{
		doc:   doc,
		view:  pdfview.New(doc),
		query: ggui.State(query),
		found: ggui.State(map[int][]ggpdf.Rect(nil)),
	}
	v.view.SetOverlay(v.overlay)
	return v
}

func (v *viewer) build(b ggui.Build) ggui.Widget {
	port := b.Port()
	// A new query takes the place of the search before it.
	b.Watch(v.query, func(u ggui.UI, query string) ggui.Cleanup {
		u.Set(v.found, nil)
		ctx, cancel := context.WithCancel(context.Background())
		go v.search(ctx, port, query)
		return cancel
	})

	view := v.view
	page := ggui.Combine(view.Current(), view.Zoom(), func(page int, zoom float64) string {
		return fmt.Sprintf("%d / %d    %.0f%%", page+1, view.NumPages(), zoom*100)
	})
	matches := ggui.Map(v.found, func(found map[int][]ggpdf.Rect) string {
		n := 0
		for _, areas := range found {
			n += len(areas)
		}
		if n == 0 {
			return ""
		}
		return fmt.Sprintf("%d found", n)
	})
	turn := func(by int) ggui.Action {
		return func(u ggui.UI) {
			view.GoToPage(u, min(max(u.Peek(view.Current())+by, 0), view.NumPages()-1))
		}
	}
	toolbar := widget.Row(
		ui.Button("<", turn(-1)).Ghost(),
		ui.Button(">", turn(1)).Ghost(),
		widget.TextOf(page),
		widget.Spacer(),
		widget.TextOf(matches),
		widget.Box(ui.TextField(v.query).Placeholder("Search")).Width(200),
		ui.Button("-", func(u ggui.UI) { view.ZoomBy(u, 1/1.25) }).Ghost(),
		ui.Button("+", func(u ggui.UI) { view.ZoomBy(u, 1.25) }).Ghost(),
		ui.Button("Width", view.ZoomToWidth).Ghost(),
		ui.Button("Page", view.ZoomToPage).Ghost(),
	).Space(1).Align(widget.AlignCenter)

	return widget.Column(
		widget.Box(toolbar).Pad(6, 10),
		ui.Divider(),
		widget.Expanded(widget.Box(view.Pages()).Fill(color.Gray{Y: 0x52})),
	).Stretch()
}

// search reads the document a page at a time, off the UI goroutine, and
// hands over what it has found every so often.
func (v *viewer) search(ctx context.Context, port ggui.Port, query string) {
	if query == "" {
		return
	}
	found := map[int][]ggpdf.Rect{}
	post := func() {
		// A copy: the UI must not see this map change under it.
		snapshot := make(map[int][]ggpdf.Rect, len(found))
		for page, areas := range found {
			snapshot[page] = areas
		}
		port.Post(func(u ggui.UI) {
			if ctx.Err() == nil {
				u.Set(v.found, snapshot)
			}
		})
	}
	for page := range v.doc.NumPages() {
		text, err := v.doc.Text(ctx, page)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			continue
		}
		for _, match := range text.Find(query) {
			found[page] = append(found[page], text.Areas(match)...)
		}
		if page%50 == 49 {
			post()
		}
	}
	post()
}

var (
	matchColor = color.NRGBA{R: 255, G: 213, A: 110}
	linkColor  = color.NRGBA{R: 40, G: 110, B: 255, A: 28}
)

// overlay is what lies over a page while it is near the window: the
// search's matches, the page's links and the pointer that follows them.
func (v *viewer) overlay(page int) ggui.Widget {
	return ggui.Component(func(b ggui.Build) ggui.Widget {
		links := ggui.State([]ggpdf.Link(nil))
		ctx, cancel := context.WithCancel(context.Background())
		b.OnCleanup(cancel)
		port := b.Port()
		go func() {
			if loaded, err := v.doc.Links(ctx, page); err == nil {
				port.Post(func(u ggui.UI) { u.Set(links, loaded) })
			}
		}()

		matches := ggui.Map(v.found, func(found map[int][]ggpdf.Rect) []ggpdf.Rect { return found[page] })
		areas := ggui.Map(links, func(links []ggpdf.Link) []ggpdf.Rect {
			areas := make([]ggpdf.Rect, len(links))
			for i, link := range links {
				areas[i] = link.Area
			}
			return areas
		})
		follow := pdfview.Pointer(v.view, func(u ggui.UI, ev ggui.PointerEvent, at ggpdf.Point) bool {
			link, ok := ggpdf.LinkAt(u.Peek(links), at)
			if !ok {
				return false
			}
			if ev.Kind == ggui.PointerTap {
				if link.Target.Page >= 0 {
					v.view.GoTo(u, link.Target)
				} else if link.URI != "" {
					log.Printf("link to %s", link.URI)
				}
			}
			return true
		})
		return widget.Stack().Expand().
			Over(pdfview.Highlights(v.view, areas, linkColor)).
			Over(pdfview.Highlights(v.view, matches, matchColor)).
			Over(follow)
	})
}
