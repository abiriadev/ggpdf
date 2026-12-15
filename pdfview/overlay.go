package pdfview

import (
	"image/color"

	"github.com/abiriadev/ggpdf"
	"github.com/ironpark/ggui"
)

// Highlights paints areas of a page, given in page space, in one color:
// the matches of a search, a selection, the areas of links. It is an
// overlay for View.SetOverlay and follows both the areas and the zoom.
//
//	view.SetOverlay(func(page int) ggui.Widget {
//		return pdfview.Highlights(view, matches[page], yellow)
//	})
func Highlights(v *View, areas ggui.Source[[]ggpdf.Rect], c color.Color) ggui.Widget {
	return ggui.Leaf(
		func(lc *ggui.Layout, cs ggui.Constraints) ggui.Size {
			lc.Present()
			return cs.Max()
		},
		func(pc *ggui.Paint) {
			zoom, origin := pc.Get(v.Zoom()), pc.Rect().Origin
			for _, area := range pc.Get(areas) {
				a := area.Scale(zoom)
				pc.Canvas().FillRect(ggui.Rct(ggui.Pt(origin.X+a.Min.X, origin.Y+a.Min.Y), ggui.Sz(a.Dx(), a.Dy())), c)
			}
		},
	)
}

// Pointer hands the pointer's events over a page to handle with where
// they are in page space, the point to give ggpdf.LinkAt or Text.CharAt.
// It is an overlay for View.SetOverlay and draws nothing. handle reports
// whether it took the event; one it leaves goes to what lies under the
// page.
//
//	view.SetOverlay(func(page int) ggui.Widget {
//		return pdfview.Pointer(view, func(u ggui.UI, ev ggui.PointerEvent, at ggpdf.Point) bool {
//			if ev.Kind != ggui.PointerTap {
//				return false
//			}
//			link, ok := ggpdf.LinkAt(links[page], at)
//			...
//		})
//	})
func Pointer(v *View, handle func(u ggui.UI, ev ggui.PointerEvent, at ggpdf.Point) bool) ggui.Widget {
	return ggui.Custom(func(m *ggui.Mount) *pointer {
		p := &pointer{}
		m.Handle(ggui.Handlers{Pointer: func(u ggui.UI, ev ggui.PointerEvent) bool {
			zoom := u.Peek(v.zoom)
			return handle(u, ev, ggpdf.Point{X: (ev.Pos.X - p.origin.X) / zoom, Y: (ev.Pos.Y - p.origin.Y) / zoom})
		}})
		return p
	})
}

// pointer covers a page and remembers where it was painted.
type pointer struct{ origin ggui.Point }

func (p *pointer) Layout(lc *ggui.Layout, cs ggui.Constraints) ggui.Size {
	lc.Present()
	return cs.Max()
}

func (p *pointer) Paint(pc *ggui.Paint) { p.origin = pc.Rect().Origin }
