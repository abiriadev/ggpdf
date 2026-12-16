// Package pdfview shows a ggpdf.Document in a ggui application.
//
// A View is one document on screen. Page is a single page of it and
// Pages all of them in a scrolling column; both follow the View's zoom,
// and an overlay lays highlights, links or ink over each page in page
// space. The package draws nothing around them: a toolbar, a sidebar and
// what a click on a page does belong to the application.
//
//	doc, err := folio.Open("book.pdf")
//	view, err := pdfview.New(doc)
//	app := ggui.NewApp(config, func(b ggui.Build) ggui.Widget {
//		return view.Pages()
//	})
package pdfview

import (
	"context"
	"fmt"
	"image"
	"maps"
	"math"
	"sync/atomic"

	"github.com/abiriadev/ggpdf"
	"github.com/ironpark/ggui"
)

// The zooms a View keeps to. A zoom is logical pixels to the point, so 1
// draws a page 72 points wide across 72 logical pixels, and ActualSize
// draws it as wide as the paper it describes on a display of 96 logical
// pixels to the inch.
const (
	MinZoom    = 0.1
	MaxZoom    = 16.0
	ActualSize = 96.0 / 72.0
)

// DefaultMaxPixels bounds the image one page is drawn into: about 64 MiB
// of pixels. A page zoomed past it is drawn at this size and stretched.
const DefaultMaxPixels = 1 << 24

// DefaultGap is the room between and around the pages of Pages, in
// logical pixels.
const DefaultGap = 12.0

// fallbackSize stands in for a page whose size the backend could not
// read: US Letter.
var fallbackSize = ggpdf.Size{W: 612, H: 792}

var lastID atomic.Uint64

// View is one document on screen: its pages' sizes, the zoom they are
// shown at and where its column of pages is scrolled to. Make it and use
// it on the UI goroutine. Closing the document is left to its owner, once
// no window shows the View any longer.
type View struct {
	doc   ggpdf.Document
	id    uint64 // tells this View's pages apart in the image cache
	strip *strip
	zoom  *ggui.StateValue[float64]
	// offset is how far Pages is scrolled down, and across how far
	// sideways, in logical pixels.
	offset, across *ggui.StateValue[float64]
	// window is the size of the window onto the column of Pages, in
	// logical pixels, and zero until Pages is laid out.
	window *ggui.StateValue[ggui.Size]
	// drawn counts the times each page was asked to be drawn again, for
	// the image cache to tell its drawings apart.
	drawn     *ggui.StateValue[map[int]int]
	overlay   func(page int) ggui.Widget
	maxPixels int
	mounted   bool
}

// New prepares doc for showing, which reads the size of every page.
func New(doc ggpdf.Document) *View {
	sizes := make([]ggpdf.Size, doc.NumPages())
	for i := range sizes {
		size, err := doc.PageSize(i)
		if err != nil || size.W <= 0 || size.H <= 0 {
			size = fallbackSize
		}
		sizes[i] = size
	}
	return &View{
		doc:       doc,
		id:        lastID.Add(1),
		strip:     newStrip(sizes, DefaultGap),
		zoom:      ggui.State(1.0),
		offset:    ggui.State(0.0),
		across:    ggui.State(0.0),
		window:    ggui.State(ggui.Size{}),
		drawn:     ggui.State(map[int]int{}),
		maxPixels: DefaultMaxPixels,
	}
}

// Document is the document the View shows.
func (v *View) Document() ggpdf.Document { return v.doc }

// NumPages is how many pages the document has.
func (v *View) NumPages() int { return len(v.strip.sizes) }

// PageSize is the size of a page in page space.
func (v *View) PageSize(page int) ggpdf.Size { return v.strip.sizes[page] }

// Zoom is the zoom every page of the View is shown at, in logical pixels
// to the point. Follow it as any source; change it with SetZoom, which
// keeps it within MinZoom and MaxZoom.
func (v *View) Zoom() ggui.Source[float64] { return v.zoom }

// SetZoom changes the zoom. Pages keeps the place at the middle of the
// top of its window where it is.
func (v *View) SetZoom(u ggui.UI, zoom float64) {
	v.SetZoomAt(u, zoom, ggui.Pt(u.Peek(v.window).W/2, 0))
}

// SetZoomAt changes the zoom and keeps the place at a point of the window
// of Pages, in logical pixels from its top left corner, where it is, as a
// zoom under the pointer does.
func (v *View) SetZoomAt(u ggui.UI, zoom float64, at ggui.Point) {
	if math.IsNaN(zoom) {
		return
	}
	zoom = min(max(zoom, MinZoom), MaxZoom)
	old := u.Peek(v.zoom)
	if zoom == old {
		return
	}
	held := v.strip.anchor(u.Peek(v.offset)+at.Y, old)
	u.Set(v.zoom, zoom)
	u.Set(v.offset, max(v.strip.resolve(held, zoom)-at.Y, 0))
	u.Set(v.across, v.strip.across(u.Peek(v.across), at.X, u.Peek(v.window).W, old, zoom))
}

// ZoomBy multiplies the zoom by factor.
func (v *View) ZoomBy(u ggui.UI, factor float64) { v.SetZoom(u, u.Peek(v.zoom)*factor) }

// FitWidth is the zoom at which the widest page, with the gap on either
// side of it, is width logical pixels wide.
func (v *View) FitWidth(width float64) float64 {
	if v.strip.widest <= 0 {
		return 1
	}
	return min(max((width-2*v.strip.gap)/v.strip.widest, MinZoom), MaxZoom)
}

// FitPage is the zoom at which page, with the gap around it, fits a
// window of size logical pixels whole.
func (v *View) FitPage(page int, size ggui.Size) float64 {
	p := v.strip.sizes[page]
	zoom := min((size.W-2*v.strip.gap)/p.W, (size.H-2*v.strip.gap)/p.H)
	return min(max(zoom, MinZoom), MaxZoom)
}

// Window is the size of the window onto the column of Pages, in logical
// pixels, and zero until Pages is laid out: what a zoom to fit, which
// does nothing before then, waits for.
func (v *View) Window() ggui.Source[ggui.Size] { return v.window }

// ZoomToWidth zooms so that the widest page fills the width of the
// window of Pages. It does nothing before Pages is laid out.
func (v *View) ZoomToWidth(u ggui.UI) {
	if width := u.Peek(v.window).W; width > 0 {
		v.SetZoom(u, v.FitWidth(width))
	}
}

// ZoomToPage zooms so that the page at the top of the window of Pages
// fits it whole, and scrolls to that page. It does nothing before Pages
// is laid out.
func (v *View) ZoomToPage(u ggui.UI) {
	window := u.Peek(v.window)
	if window.W <= 0 || window.H <= 0 || v.NumPages() == 0 {
		return
	}
	page := v.strip.pageAt(u.Peek(v.offset)+v.strip.gap+0.5, u.Peek(v.zoom))
	v.SetZoom(u, v.FitPage(page, window))
	v.GoToPage(u, page)
}

// SetOverlay gives every page a widget laid over it at the page's size,
// for highlights, link areas, ink. The widget is built when the page
// comes near the window and dropped when it leaves; Highlights is one to
// start from. Set it before the View is shown.
func (v *View) SetOverlay(build func(page int) ggui.Widget) {
	v.configure("SetOverlay")
	v.overlay = build
}

// SetMaxPixels bounds the image a page is drawn into, in pixels, in place
// of DefaultMaxPixels. Set it before the View is shown.
func (v *View) SetMaxPixels(n int) {
	v.configure("SetMaxPixels")
	v.maxPixels = max(n, 1)
}

// SetGap sets the room between and around the pages of Pages, in logical
// pixels, in place of DefaultGap. Set it before the View is shown.
func (v *View) SetGap(px float64) {
	v.configure("SetGap")
	v.strip.gap = max(px, 0)
}

func (v *View) configure(what string) {
	if v.mounted {
		panic("pdfview: " + what + " after the View was shown")
	}
}

// Current is the page at the top of the window of Pages: the one that
// reaches furthest up it.
func (v *View) Current() ggui.Source[int] {
	return ggui.Derived(func(r ggui.Read) int {
		// A hair below the edge, so that a page scrolled exactly to the
		// top counts and the gap above it does not hold the page before.
		return v.strip.pageAt(r.Get(v.offset)+v.strip.gap+0.5, r.Get(v.zoom))
	})
}

// GoTo scrolls Pages to a place in the document: the point of the page
// t names, or the page's top when it names none. It does nothing for a
// Target with no page.
func (v *View) GoTo(u ggui.UI, t ggpdf.Target) {
	if t.Page < 0 || t.Page >= v.NumPages() {
		return
	}
	at := ggpdf.Point{}
	if t.HasAt {
		at = t.At
	}
	u.Set(v.offset, max(v.strip.place(t.Page, at, u.Peek(v.zoom))-v.strip.gap, 0))
}

// GoToPage scrolls Pages to the top of page.
func (v *View) GoToPage(u ggui.UI, page int) { v.GoTo(u, ggpdf.Target{Page: page}) }

// Reveal scrolls Pages to show area of page, a match of a search say: not
// at all when the window shows it already with the gap between pages to
// spare, and otherwise so that it is in the middle of the window, on each
// axis apart. Before Pages is first laid out it goes to the area's top, as
// GoTo does. It does nothing for a page the document does not have.
func (v *View) Reveal(u ggui.UI, page int, area ggpdf.Rect) {
	if page < 0 || page >= v.NumPages() {
		return
	}
	zoom, window := u.Peek(v.zoom), u.Peek(v.window)
	if window.W <= 0 || window.H <= 0 {
		v.GoTo(u, ggpdf.Target{Page: page, At: area.Min, HasAt: true})
		return
	}
	top := v.strip.place(page, area.Min, zoom)
	bottom := v.strip.place(page, area.Max, zoom)
	u.Set(v.offset, v.into(u.Peek(v.offset), top, bottom, window.H, v.strip.height(zoom)))
	// The pages are in the middle of a column at least as wide as the window.
	column := max(v.strip.width(zoom), window.W)
	left := (column - v.strip.sizes[page].W*zoom) / 2
	u.Set(v.across, v.into(u.Peek(v.across), left+area.Min.X*zoom, left+area.Max.X*zoom, window.W, column))
}

// into is where a window extent long onto a column total long, now at
// offset, shows the span from lo to hi: where it is, when that shows the
// span with the gap to spare, and otherwise with the span in its middle,
// as far as the column goes.
func (v *View) into(offset, lo, hi, extent, total float64) float64 {
	if lo-v.strip.gap >= offset && hi+v.strip.gap <= offset+extent {
		return offset
	}
	return min(max((lo+hi)/2-extent/2, 0), max(total-extent, 0))
}

// Redraw draws a page again, as a page whose annotations changed needs.
// The page keeps the drawing it has until the new one is ready.
func (v *View) Redraw(u ggui.UI, page int) {
	drawn := maps.Clone(u.Peek(v.drawn))
	drawn[page]++
	u.Set(v.drawn, drawn)
}

// source names one drawing of a page for the image cache: the View, the
// page, how many times it was drawn again and the pixels to the point.
func (v *View) source(page, drawn int, scale float64) string {
	size := v.strip.sizes[page]
	// No sharper than the pixel budget allows.
	scale = min(scale, math.Sqrt(float64(v.maxPixels)/(size.W*size.H)))
	return fmt.Sprintf("ggpdf/%d/%d/%d@%.3f", v.id, page, drawn, scale)
}

// load draws what a source names. It runs on a goroutine of its own.
func (v *View) load(ctx context.Context, src string) (image.Image, error) {
	var id uint64
	var page, drawn int
	var scale float64
	if _, err := fmt.Sscanf(src, "ggpdf/%d/%d/%d@%f", &id, &page, &drawn, &scale); err != nil || id != v.id {
		return nil, fmt.Errorf("pdfview: not a page of this view: %q", src)
	}
	return v.doc.Render(ctx, page, scale)
}
