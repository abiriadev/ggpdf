package pdfview

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/abiriadev/ggpdf"
	"github.com/ironpark/ggui"
	"github.com/ironpark/ggui/widget"
)

// fake is a document of pages of the given sizes, each drawn in one
// color, that remembers what it was asked to draw.
type fake struct {
	sizes []ggpdf.Size

	mu      sync.Mutex
	renders map[int][]float64 // the scales each page was drawn at
}

func newFake(n int, size ggpdf.Size) *fake {
	f := &fake{renders: map[int][]float64{}}
	for range n {
		f.sizes = append(f.sizes, size)
	}
	return f
}

func (f *fake) NumPages() int { return len(f.sizes) }

func (f *fake) PageSize(page int) (ggpdf.Size, error) {
	if page < 0 || page >= len(f.sizes) {
		return ggpdf.Size{}, errors.New("no such page")
	}
	return f.sizes[page], nil
}

func pageColor(page int) color.RGBA {
	return color.RGBA{R: uint8(40 + 50*(page%4)), G: uint8(200 - 40*(page%5)), B: 90, A: 255}
}

func (f *fake) Render(ctx context.Context, page int, scale float64) (*image.RGBA, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.mu.Lock()
	f.renders[page] = append(f.renders[page], scale)
	f.mu.Unlock()
	size := f.sizes[page]
	img := image.NewRGBA(image.Rect(0, 0, int(math.Round(size.W*scale)), int(math.Round(size.H*scale))))
	draw.Draw(img, img.Bounds(), image.NewUniform(pageColor(page)), image.Point{}, draw.Src)
	return img, nil
}

func (f *fake) Text(context.Context, int) (*ggpdf.Text, error)       { return &ggpdf.Text{}, nil }
func (f *fake) Links(context.Context, int) ([]ggpdf.Link, error)     { return nil, nil }
func (f *fake) Outline(context.Context) ([]ggpdf.OutlineItem, error) { return nil, nil }
func (f *fake) Close() error                                         { return nil }

// drawn is the pages drawn so far and the scale each was last drawn at.
func (f *fake) drawn() map[int]float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[int]float64{}
	for page, scales := range f.renders {
		out[page] = scales[len(scales)-1]
	}
	return out
}

func (f *fake) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, scales := range f.renders {
		n += len(scales)
	}
	return n
}

// settle runs frames until the document has been asked for nothing new
// for a while, and fails if it never stops being asked.
func settle(t *testing.T, p *ggui.Probe, f *fake) {
	t.Helper()
	last, quiet := -1, 0
	ok := p.WaitFor(func() bool {
		if n := f.count(); n != last {
			last, quiet = n, 0
			return false
		}
		quiet++
		time.Sleep(2 * time.Millisecond)
		return quiet > 12
	}, 10*time.Second)
	if !ok {
		t.Fatal("the view never settled")
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.01 }

func rectOf(t *testing.T, p *ggui.Probe, label string) ggui.Rect {
	t.Helper()
	node, ok := p.Semantics().Find(ggui.RoleImage, label)
	if !ok {
		t.Fatalf("%s is not mounted", label)
	}
	// Where it is painted, whether or not the window shows it.
	return node.Full
}

func TestStrip(t *testing.T) {
	s := newStrip([]ggpdf.Size{{W: 100, H: 200}, {W: 300, H: 100}, {W: 100, H: 400}}, 10)
	if got := s.top(1, 2); got != 420 {
		t.Errorf("top of page 2 at zoom 2 = %v, want 420", got)
	}
	if got := s.height(1); got != 740 {
		t.Errorf("height = %v, want 740", got)
	}
	for y, want := range map[float64]int{-5: 0, 0: 0, 9: 0, 10: 0, 209.9: 0, 210: 1, 215: 1, 220: 1, 319: 1, 320: 2, 330: 2, 5000: 2} {
		if got := s.pageAt(y, 1); got != want {
			t.Errorf("pageAt(%v) = %d, want %d", y, got, want)
		}
	}
	if first, end := s.span(100, 150, 1); first != 0 || end != 2 {
		t.Errorf("span = [%d, %d), want [0, 2)", first, end)
	}
	if first, end := newStrip(nil, 10).span(0, 100, 1); first != end {
		t.Errorf("span of no pages = [%d, %d)", first, end)
	}
	// A place keeps its page and its share of it under a zoom, and its
	// distance into a gap.
	for _, y := range []float64{0, 4, 10, 110, 214, 500, 739, 745} {
		a := s.anchor(y, 1)
		if got := s.resolve(a, 1); !near(got, y) {
			t.Errorf("anchor of %v resolves to %v", y, got)
		}
	}
	if a := s.anchor(110, 1); a.page != 0 || !near(a.share, 0.5) || a.lead != 0 {
		t.Errorf("anchor in a page = %+v", a)
	}
	if got := s.resolve(s.anchor(110, 1), 3); !near(got, 310) {
		t.Errorf("the middle of page 1 at zoom 3 = %v, want 310", got)
	}
	if got := s.resolve(s.anchor(4, 1), 3); !near(got, 4) {
		t.Errorf("a place in the first gap moved to %v", got)
	}
}

func TestFit(t *testing.T) {
	v := New(&fake{sizes: []ggpdf.Size{{W: 200, H: 300}, {W: 400, H: 100}}})
	if got := v.FitWidth(824); !near(got, 2) {
		t.Errorf("FitWidth = %v, want 2", got)
	}
	if got := v.FitPage(0, ggui.Sz(1000, 324)); !near(got, 1) {
		t.Errorf("FitPage = %v, want 1", got)
	}
	if got := v.FitWidth(0); got != MinZoom {
		t.Errorf("FitWidth of no room = %v, want the least zoom", got)
	}
}

func TestPageFollowsZoomAndScale(t *testing.T) {
	doc := newFake(1, ggpdf.Size{W: 100, H: 150})
	v := New(doc)
	p := ggui.NewProbe(widget.Align(v.Page(0)).Top().Left(), ggui.Sz(800, 600))
	defer p.Close()
	p.SetScale(2)
	settle(t, p, doc)

	if r := rectOf(t, p, "Page 1"); r.Size != ggui.Sz(100, 150) {
		t.Fatalf("page is %v, want 100 by 150", r.Size)
	}
	// Drawn once, for the pixels of the screen, not at a guess first.
	if got := doc.renders[0]; len(got) != 1 || !near(got[0], 2) {
		t.Fatalf("drawn at %v, want once at 2", got)
	}

	p.Do(func(u ggui.UI) { v.SetZoom(u, 1.5) })
	settle(t, p, doc)
	if r := rectOf(t, p, "Page 1"); r.Size != ggui.Sz(150, 225) {
		t.Errorf("page at zoom 1.5 is %v, want 150 by 225", r.Size)
	}
	if got := doc.drawn()[0]; !near(got, 3) {
		t.Errorf("drawn at %v after the zoom, want 3", got)
	}

	// Moved to a screen of another density.
	p.SetScale(3)
	settle(t, p, doc)
	if got := doc.drawn()[0]; !near(got, 4.5) {
		t.Errorf("drawn at %v on a screen of scale 3, want 4.5", got)
	}
	if r := rectOf(t, p, "Page 1"); r.Size != ggui.Sz(150, 225) {
		t.Errorf("page on a screen of scale 3 is %v, want 150 by 225", r.Size)
	}

	p.Do(func(u ggui.UI) { v.SetZoom(u, 1000) })
	if got := p.Read(v.Zoom()); got != MaxZoom {
		t.Errorf("zoom = %v, want it held to %v", got, MaxZoom)
	}
}

func TestPageKeepsToThePixelBudget(t *testing.T) {
	doc := newFake(1, ggpdf.Size{W: 100, H: 100})
	v := New(doc)
	v.SetMaxPixels(200 * 200)
	p := ggui.NewProbe(widget.Align(v.Page(0)).Top().Left(), ggui.Sz(800, 600))
	defer p.Close()
	p.Do(func(u ggui.UI) { v.SetZoom(u, 5) })
	settle(t, p, doc)
	if got := doc.drawn()[0]; !near(got, 2) {
		t.Errorf("drawn at %v, want the 2 the budget allows", got)
	}
	if r := rectOf(t, p, "Page 1"); r.Size != ggui.Sz(500, 500) {
		t.Errorf("page is %v, want 500 by 500", r.Size)
	}
}

func TestPagesDrawsOnlyAroundTheWindow(t *testing.T) {
	doc := newFake(3000, ggpdf.Size{W: 200, H: 300})
	v := New(doc)
	p := ggui.NewProbe(v.Pages(), ggui.Sz(400, 600))
	defer p.Close()
	settle(t, p, doc)

	// The window is 600 tall and a page with its gap 312: two pages show
	// and half a window more is kept ready below.
	drawn := doc.drawn()
	for page := range drawn {
		if page > 3 {
			t.Errorf("page %d was drawn with the window at the top", page+1)
		}
	}
	if _, ok := drawn[0]; !ok {
		t.Fatal("the first page was not drawn")
	}
	if got := p.Read(v.Current()); got != 0 {
		t.Errorf("current page = %d, want 0", got)
	}
	// Centered in the window, a gap below its top.
	if r := rectOf(t, p, "Page 1"); r != ggui.Rct(ggui.Pt(100, 12), ggui.Sz(200, 300)) {
		t.Errorf("first page at %v", r)
	}

	p.Do(func(u ggui.UI) { v.GoToPage(u, 2000) })
	settle(t, p, doc)
	if got := p.Read(v.Current()); got != 2000 {
		t.Errorf("current page after GoToPage = %d, want 2000", got)
	}
	if r := rectOf(t, p, "Page 2001"); !near(r.Origin.Y, 12) {
		t.Errorf("page 2001 is at %v, want a gap below the top", r.Origin)
	}
	for page := range doc.drawn() {
		if page > 3 && (page < 1998 || page > 2003) {
			t.Errorf("page %d was drawn on the way to page 2001", page+1)
		}
	}
	if _, ok := p.Semantics().Find(ggui.RoleImage, "Page 1"); ok {
		t.Error("the first page is still mounted")
	}

	p.Do(func(u ggui.UI) { v.GoTo(u, ggpdf.Target{Page: 10, At: ggpdf.Point{X: 0, Y: 150}, HasAt: true}) })
	settle(t, p, doc)
	if r := rectOf(t, p, "Page 11"); !near(r.Origin.Y, -150+12) {
		t.Errorf("page 11 is at %v, want its middle a gap below the top", r.Origin)
	}
	p.Do(func(u ggui.UI) { v.GoTo(u, ggpdf.NoTarget) })
	if got := p.Read(v.Current()); got != 10 {
		t.Errorf("a target with no page moved the view to page %d", got)
	}
}

func TestZoomKeepsThePlace(t *testing.T) {
	doc := newFake(50, ggpdf.Size{W: 200, H: 300})
	v := New(doc)
	p := ggui.NewProbe(v.Pages(), ggui.Sz(400, 600))
	defer p.Close()
	settle(t, p, doc)

	// A third of the way down page 8, at the top of the window.
	p.Do(func(u ggui.UI) { v.GoTo(u, ggpdf.Target{Page: 7, At: ggpdf.Point{Y: 100}, HasAt: true}) })
	settle(t, p, doc)
	before := rectOf(t, p, "Page 8")
	p.Do(func(u ggui.UI) { v.SetZoom(u, 1.5) })
	settle(t, p, doc)
	after := rectOf(t, p, "Page 8")
	if after.Size != ggui.Sz(300, 450) {
		t.Fatalf("page at zoom 1.5 is %v", after.Size)
	}
	// The window's top was 12 above a third of the page, and still is.
	if !near(-before.Origin.Y/before.Size.H, -after.Origin.Y/after.Size.H) {
		t.Errorf("the top of the window was %v of the way down the page and is now %v",
			-before.Origin.Y/before.Size.H, -after.Origin.Y/after.Size.H)
	}

	// About a place further down the window.
	at := 400.0
	share := func(r ggui.Rect) float64 { return (at - r.Origin.Y) / r.Size.H }
	p.Do(func(u ggui.UI) { v.GoToPage(u, 20) })
	settle(t, p, doc)
	held := rectOf(t, p, "Page 21")
	p.Do(func(u ggui.UI) { v.SetZoomAt(u, 0.5, ggui.Pt(200, at)) })
	settle(t, p, doc)
	if now := rectOf(t, p, "Page 21"); !near(share(held), share(now)) {
		t.Errorf("the place under the pointer was %v down page 21 and is now %v", share(held), share(now))
	}

	// The top of the document stays the top.
	p.Do(func(u ggui.UI) { v.GoToPage(u, 0); v.SetZoom(u, 2) })
	settle(t, p, doc)
	if r := rectOf(t, p, "Page 1"); !near(r.Origin.Y, 12) {
		t.Errorf("after a zoom at the top the first page is at %v", r.Origin)
	}
}

func TestWidePageScrollsSideways(t *testing.T) {
	doc := newFake(2, ggpdf.Size{W: 1000, H: 300})
	v := New(doc)
	p := ggui.NewProbe(v.Pages(), ggui.Sz(400, 600))
	defer p.Close()
	settle(t, p, doc)
	if r := rectOf(t, p, "Page 1"); r.Origin != ggui.Pt(12, 12) || r.Size != ggui.Sz(1000, 300) {
		t.Errorf("a page wider than the window is at %v", r)
	}
}

func TestOverlayAndPointer(t *testing.T) {
	doc := newFake(40, ggpdf.Size{W: 100, H: 100})
	v := New(doc)
	var built []int
	type tap struct {
		page int
		at   ggpdf.Point
	}
	var taps []tap
	v.SetOverlay(func(page int) ggui.Widget {
		built = append(built, page)
		return widget.Stack().Expand().
			Over(Highlights(v, ggui.Const([]ggpdf.Rect{ggpdf.R(10, 20, 30, 40)}), color.RGBA{R: 255, A: 255})).
			Over(Pointer(v, func(u ggui.UI, ev ggui.PointerEvent, at ggpdf.Point) bool {
				if ev.Kind == ggui.PointerTap {
					taps = append(taps, tap{page, at})
				}
				return true
			}))
	})
	p := ggui.NewProbe(v.Pages(), ggui.Sz(400, 300))
	defer p.Close()
	p.Do(func(u ggui.UI) { v.SetZoom(u, 2) })
	settle(t, p, doc)

	// Pages are 200 tall with their gap 212: the window of 300 and half
	// of one below it reach the third.
	for _, page := range built {
		if page > 2 {
			t.Errorf("an overlay was built for page %d, far from the window", page+1)
		}
	}
	if len(built) == 0 {
		t.Fatal("no overlay was built")
	}

	// The first page is at (100, 12) and the second 212 below it.
	p.Click(ggui.Pt(100+2*25, 12+2*75))
	p.Click(ggui.Pt(100+2*60, 12+212+2*5))
	p.Click(ggui.Pt(50, 50)) // beside the page
	want := []tap{{0, ggpdf.Point{X: 25, Y: 75}}, {1, ggpdf.Point{X: 60, Y: 5}}}
	if len(taps) != len(want) {
		t.Fatalf("taps %v, want %v", taps, want)
	}
	for i, got := range taps {
		if got.page != want[i].page || !near(got.at.X, want[i].at.X) || !near(got.at.Y, want[i].at.Y) {
			t.Errorf("tap %d = %+v, want %+v", i, got, want[i])
		}
	}

	defer func() {
		if recover() == nil {
			t.Error("SetOverlay after the view was shown did not panic")
		}
	}()
	v.SetOverlay(nil)
}

func TestZoomToFit(t *testing.T) {
	doc := &fake{sizes: []ggpdf.Size{{W: 200, H: 300}, {W: 400, H: 100}, {W: 200, H: 300}}, renders: map[int][]float64{}}
	v := New(doc)
	p := ggui.NewProbe(v.Pages(), ggui.Sz(824, 324))
	defer p.Close()
	p.Do(v.ZoomToWidth) // not laid out yet
	if got := p.Read(v.Zoom()); got != 1 {
		t.Fatalf("zoom before a layout = %v", got)
	}
	if got := p.Read(v.Window()); got != (ggui.Size{}) {
		t.Fatalf("window before a layout = %v", got)
	}
	settle(t, p, doc)
	if got := p.Read(v.Window()); got != ggui.Sz(824, 324) {
		t.Fatalf("window = %v, want the probe's 824 by 324", got)
	}
	p.Do(v.ZoomToWidth)
	settle(t, p, doc)
	// At a zoom of 2 the widest page, the second, is the 800 there is room for.
	if r := rectOf(t, p, "Page 1"); !near(p.Read(v.Zoom()), 2) || !near(r.Size.W, 400) || !near(r.Origin.X, 212) {
		t.Errorf("fit to the width the zoom is %v and the first page at %v", p.Read(v.Zoom()), r)
	}
	p.Do(func(u ggui.UI) { v.GoToPage(u, 2); v.ZoomToPage(u) })
	settle(t, p, doc)
	if r := rectOf(t, p, "Page 3"); r.Size != ggui.Sz(200, 300) || !near(r.Origin.Y, 12) {
		t.Errorf("the page fit whole is at %v", r)
	}
}

func TestZoomKeepsThePlaceSideways(t *testing.T) {
	doc := newFake(3, ggpdf.Size{W: 200, H: 300})
	v := New(doc)
	// Below a toolbar, so that the window of Pages does not start at the
	// window's corner.
	const toolbar = 50.0
	p := ggui.NewProbe(widget.Column(
		widget.Box(widget.EmptyBox()).Height(toolbar),
		widget.Expanded(v.Pages()),
	), ggui.Sz(400, 650))
	defer p.Close()
	settle(t, p, doc)

	// A place on the first page, under the pointer, in the window, and how
	// far across the page it is and how far down.
	pointer := ggui.Pt(250, 100+toolbar)
	share := func() ggui.Point {
		r := rectOf(t, p, "Page 1")
		return ggui.Pt((pointer.X-r.Origin.X)/r.Size.W, (pointer.Y-r.Origin.Y)/r.Size.H)
	}
	held := share()
	check := func(what string) {
		t.Helper()
		if now := share(); !near(now.X, held.X) || !near(now.Y, held.Y) {
			t.Errorf("%s: the place under the pointer was %v of the way across and down the page and is now %v", what, held, now)
		}
	}

	// Past the width of the window, so that the column scrolls sideways.
	p.Do(func(u ggui.UI) { v.SetZoomAt(u, 4, pointer.Sub(ggui.Pt(0, toolbar))) })
	settle(t, p, doc)
	check("zoomed to 4")

	// A wheel turned with Ctrl held, or Command on a Mac, notch by notch.
	for i := range 3 {
		zoom := p.Read(v.Zoom())
		p.ScrollWith(pointer, ggui.Pt(0, 1), ggui.Mods{Ctrl: true, Meta: true})
		settle(t, p, doc)
		if p.Read(v.Zoom()) == zoom {
			t.Fatalf("notch %d of the wheel with Ctrl held did not zoom", i+1)
		}
		check(fmt.Sprintf("notch %d of the wheel", i+1))
	}

	// Back to a zoom the window is wider than: the page is in its middle.
	p.Do(func(u ggui.UI) { v.SetZoom(u, 1) })
	settle(t, p, doc)
	if r := rectOf(t, p, "Page 1"); !near(r.Origin.X, 100) {
		t.Errorf("at zoom 1 the page is at %v, want it in the middle of the window", r.Origin)
	}
}

func TestReveal(t *testing.T) {
	doc := newFake(50, ggpdf.Size{W: 200, H: 300})
	v := New(doc)
	p := ggui.NewProbe(v.Pages(), ggui.Sz(400, 600))
	defer p.Close()
	settle(t, p, doc)

	// Far down the document: the area comes to the middle of the window.
	area := ggpdf.R(50, 100, 100, 112)
	p.Do(func(u ggui.UI) { v.Reveal(u, 9, area) })
	settle(t, p, doc)
	r := rectOf(t, p, "Page 10")
	if mid := r.Origin.Y + 106; !near(mid, 300) {
		t.Fatalf("the area revealed is %v down the window, want 300 in its middle", mid)
	}

	// Already in the window: nothing moves.
	p.Do(func(u ggui.UI) { v.Reveal(u, 9, ggpdf.R(50, 150, 100, 162)) })
	settle(t, p, doc)
	if now := rectOf(t, p, "Page 10"); now != r {
		t.Errorf("revealing what the window shows moved the page from %v to %v", r, now)
	}

	// Zoomed past the window's width: sideways as well.
	p.Do(func(u ggui.UI) { v.SetZoom(u, 4); v.Reveal(u, 0, ggpdf.R(90, 140, 110, 152)) })
	settle(t, p, doc)
	r = rectOf(t, p, "Page 1")
	if x, y := r.Origin.X+100*4, r.Origin.Y+146*4; !near(x, 200) || !near(y, 300) {
		t.Errorf("the area revealed at zoom 4 is at %v, %v in the window, want its middle", x, y)
	}

	// Near the end, the column ends before the area reaches the middle.
	p.Do(func(u ggui.UI) { v.SetZoom(u, 1); v.Reveal(u, 49, ggpdf.R(0, 280, 10, 290)) })
	settle(t, p, doc)
	if r := rectOf(t, p, "Page 50"); !near(r.Origin.Y+r.Size.H+12, 600) {
		t.Errorf("the last page revealed ends at %v, want the column's end at the window's", r.Origin.Y+r.Size.H)
	}
}

func TestRedrawDrawsAPageAgain(t *testing.T) {
	doc := newFake(2, ggpdf.Size{W: 100, H: 150})
	v := New(doc)
	p := ggui.NewProbe(widget.Column(v.Page(0), v.Page(1)), ggui.Sz(800, 600))
	defer p.Close()
	settle(t, p, doc)
	if len(doc.renders[0]) != 1 || len(doc.renders[1]) != 1 {
		t.Fatalf("drawn %v, want each page once", doc.renders)
	}
	p.Do(func(u ggui.UI) { v.Redraw(u, 1) })
	settle(t, p, doc)
	if len(doc.renders[0]) != 1 || len(doc.renders[1]) != 2 {
		t.Fatalf("after a redraw of page 2, drawn %v; want page 1 once and page 2 twice", doc.renders)
	}
}
