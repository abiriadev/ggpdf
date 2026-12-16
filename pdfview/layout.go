package pdfview

import (
	"sort"

	"github.com/abiriadev/ggpdf"
)

// strip is the arithmetic of pages stacked in a column: every page's size
// is known before any is drawn, so where each sits at a zoom is exact.
type strip struct {
	sizes []ggpdf.Size
	// before[i] is the height in points of the pages above page i, and
	// before[len(sizes)] that of them all.
	before []float64
	widest float64
	gap    float64 // logical pixels between pages, and around them
}

func newStrip(sizes []ggpdf.Size, gap float64) *strip {
	s := &strip{sizes: sizes, gap: gap, before: make([]float64, len(sizes)+1)}
	for i, size := range sizes {
		s.before[i+1] = s.before[i] + size.H
		s.widest = max(s.widest, size.W)
	}
	return s
}

// top is how far down the column page i starts at zoom, in logical
// pixels. top(len(sizes)) is the height of the column.
func (s *strip) top(i int, zoom float64) float64 {
	return s.before[i]*zoom + float64(i+1)*s.gap
}

// height is the height of the whole column at zoom.
func (s *strip) height(zoom float64) float64 { return s.top(len(s.sizes), zoom) }

// pageAt is the page at y down the column at zoom: the one y falls on or,
// in the gap above a page, that page. It is 0 above the first page and
// the last page below it.
func (s *strip) pageAt(y, zoom float64) int {
	n := len(s.sizes)
	if n == 0 {
		return 0
	}
	// The first page that ends below y.
	i := sort.Search(n, func(i int) bool { return s.top(i, zoom)+s.sizes[i].H*zoom > y })
	return min(i, n-1)
}

// span is the pages that show any part between y and y+extent, as the
// half-open range [first, end).
func (s *strip) span(y, extent, zoom float64) (first, end int) {
	if len(s.sizes) == 0 {
		return 0, 0
	}
	first = s.pageAt(y, zoom)
	end = s.pageAt(y+extent, zoom) + 1
	return first, end
}

// width is how wide the column is at zoom: the widest page and the gap
// on either side of it.
func (s *strip) width(zoom float64) float64 { return s.widest*zoom + 2*s.gap }

// across is how far the column is scrolled sideways in a window window
// wide, offset before, after a zoom from old to zoom that keeps the place
// x into the window where it is. The pages are in the middle of the
// column, and the column in the middle of a window wider than it, so a
// place on a page keeps its distance from the middle, times the zoom.
func (s *strip) across(offset, x, window, old, zoom float64) float64 {
	if window <= 0 || old <= 0 {
		return 0
	}
	before, after := max(s.width(old), window), max(s.width(zoom), window)
	mid := (offset + x - before/2) * zoom / old
	return min(max(mid+after/2-x, 0), after-window)
}

// place is where a point of a page sits in the column at zoom.
func (s *strip) place(page int, at ggpdf.Point, zoom float64) float64 {
	return s.top(page, zoom) + at.Y*zoom
}

// anchor is a place in the column that a change of zoom leaves where it
// is: a page, how far down it as a share of its height and, for a place
// in the gap above the page, how far above its top, which does not zoom.
type anchor struct {
	page        int
	share, lead float64
}

// anchor is the place y down the column at zoom.
func (s *strip) anchor(y, zoom float64) anchor {
	if len(s.sizes) == 0 {
		return anchor{}
	}
	page := s.pageAt(y, zoom)
	d, h := y-s.top(page, zoom), s.sizes[page].H*zoom
	switch {
	case d < 0:
		return anchor{page: page, lead: d}
	case d > h: // below the last page
		return anchor{page: page, share: 1, lead: d - h}
	}
	return anchor{page: page, share: d / h}
}

// resolve is how far down the column a sits at zoom.
func (s *strip) resolve(a anchor, zoom float64) float64 {
	if len(s.sizes) == 0 {
		return 0
	}
	return s.top(a.page, zoom) + a.share*s.sizes[a.page].H*zoom + a.lead
}
