package pdfview

import (
	"fmt"
	"image/color"
	"math"

	"github.com/ironpark/ggui"
	"github.com/ironpark/ggui/widget"
)

// Page is one page of the document at the View's zoom, the size the page
// is at that zoom. It is drawn again, sharp, when the zoom or the
// window's scale changes, and shows its last drawing stretched meanwhile.
func (v *View) Page(page int) ggui.Widget {
	v.mounted = true
	return v.page(page, nil)
}

// page is the widget of a page. Its image and its overlay are there
// while near says so, and always when near is nil; the paper is there
// either way, so that a page far from the window costs next to nothing
// and still takes its room.
func (v *View) page(page int, near ggui.Source[bool]) ggui.Widget {
	size := v.strip.sizes[page]
	// Built where it is mounted, where the scale of its window is known,
	// though the page may be made before any window is.
	content := func() ggui.Widget {
		return ggui.Component(func(ggui.Build) ggui.Widget {
			scale := ggui.WindowScale()
			src := ggui.Derived(func(r ggui.Read) string {
				return v.source(page, r.Get(v.drawn)[page], r.Get(v.zoom)*r.Get(scale))
			})
			image := widget.AsyncImage("").BindSrc(src).Loader(v.load).
				FullResolution().KeepPrevious().Fit(ggui.FitFill).
				Alt(fmt.Sprintf("Page %d", page+1))
			// Under the stack, not in it, so that the image is stretched to the
			// page and does not keep the size it was drawn at.
			layers := widget.Stack().Expand().Under(image)
			if v.overlay != nil {
				if over := v.overlay(page); over != nil {
					layers.Over(over)
				}
			}
			return layers
		})
	}
	var inner ggui.Widget
	if near == nil {
		inner = content()
	} else {
		inner = ggui.If(near, content)
	}
	return widget.Box(inner).Fill(color.White).
		BindWidth(ggui.Map(v.zoom, func(zoom float64) float64 { return size.W * zoom })).
		BindHeight(ggui.Map(v.zoom, func(zoom float64) float64 { return size.H * zoom }))
}

// Pages is every page of the document in a column that scrolls, at the
// View's zoom. Only the pages in and around the window are drawn. Turning
// a wheel with Ctrl held, or Command on a Mac, zooms about the pointer.
func (v *View) Pages() ggui.Widget {
	v.mounted = true
	// The pages to draw: the window and half of one on either side, so
	// that a page is ready as it scrolls in.
	span := ggui.Derived(func(r ggui.Read) [2]int {
		extent := r.Get(v.window).H
		if extent <= 0 {
			return [2]int{}
		}
		first, end := v.strip.span(r.Get(v.offset)-extent/2, 2*extent, r.Get(v.zoom))
		return [2]int{first, end}
	})
	rows := make([]ggui.Widget, v.NumPages())
	for i := range rows {
		rows[i] = v.page(i, ggui.Map(span, func(s [2]int) bool { return s[0] <= i && i < s[1] }))
	}
	column := widget.Box(widget.Column(rows...).Gap(v.strip.gap).Align(widget.AlignCenter)).Pad(v.strip.gap)
	f := &frame{}
	centered := ggui.Custom(func(m *ggui.Mount) *centered {
		c := &centered{view: v, frame: f, port: m.Port(), child: m.Slot(column)}
		m.Handle(ggui.Handlers{Scroll: c.scroll})
		return c
	})
	body := widget.Scroll(widget.Scroll(centered).Horizontal().BindOffset(v.across)).BindOffset(v.offset)
	return ggui.Custom(func(m *ggui.Mount) *frame {
		f.child = m.Slot(widget.Measured(body, v.window))
		return f
	})
}

// frame is the window of Pages, laid out as the Scrolls in it are. It
// keeps where it was painted, to tell where in it a pointer is: a pointer
// event is placed in the coordinates a node paints in, which are the
// window's, not the node's own.
type frame struct {
	child  ggui.ChildSlot
	origin ggui.Point
}

func (f *frame) Layout(lc *ggui.Layout, c ggui.Constraints) ggui.Size {
	size := lc.Measure(f.child, c)
	lc.Place(f.child, ggui.Pt(0, 0))
	return size
}

func (f *frame) Paint(pc *ggui.Paint) {
	f.origin = pc.Rect().Origin
	pc.Child(f.child)
}

// centered is as wide as the window of the Scroll around it, or as its
// child when that is wider, with the child in the middle: pages narrower
// than the window sit in its middle and wider ones scroll. It zooms them
// about the pointer for a wheel turned with Ctrl held: inside the Scrolls,
// as the wheel goes to the innermost node that takes it.
type centered struct {
	view  *View
	frame *frame
	port  ggui.Port
	child ggui.ChildSlot
}

func (c *centered) Layout(lc *ggui.Layout, cs ggui.Constraints) ggui.Size {
	size := lc.Measure(c.child, cs)
	width := size.W
	if window, ok := widget.ScrollViewportOf(lc.Env()); ok && window.Horizontal {
		width = max(width, window.Extent)
	}
	lc.Place(c.child, ggui.Pt((width-size.W)/2, 0))
	return ggui.Sz(width, size.H)
}

func (c *centered) Paint(pc *ggui.Paint) { pc.Child(c.child) }

// zoomPerNotch is how far one notch of the wheel zooms, and zoomPerPixel
// how far a pixel of a trackpad's scroll does.
const (
	zoomPerNotch = 1.1
	zoomPerPixel = 1.002
)

// scroll zooms about the pointer for a scroll with Ctrl held, or Command
// on a Mac, and leaves any other to the Scrolls.
func (c *centered) scroll(ev ggui.ScrollEvent) bool {
	if !ev.Mods.Cmd() {
		return false
	}
	factor := math.Pow(zoomPerNotch, ev.Scroll.Y)
	if ev.Pixels {
		factor = math.Pow(zoomPerPixel, ev.Scroll.Y)
	}
	at := ev.Pos.Sub(c.frame.origin)
	c.port.Post(func(u ggui.UI) { c.view.SetZoomAt(u, u.Peek(c.view.zoom)*factor, at) })
	return true
}
