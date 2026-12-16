// Package conformance holds the tests every backend must pass, so that
// what is written against ggpdf.Document behaves alike over each of them.
package conformance

import (
	"context"
	"image"
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/abiriadev/ggpdf"
)

// Fixture is the path of a file in internal/testdata.
func Fixture(name string) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "testdata", name)
}

// Run tests the documents open returns for the fixtures.
//
// coordinates.pdf has two pages. The first is turned a quarter and
// cropped away from the origin, 400 by 300 points as shown, and its only
// ink is the phrase "Find me", which a link covers. The link leads to a
// red marker on the second page. lines.pdf has one page of two lines,
// "First line" and "Second line".
func Run(t *testing.T, open func(path string) (ggpdf.Document, error)) {
	must := func(t *testing.T, name string) ggpdf.Document {
		t.Helper()
		doc, err := open(Fixture(name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { doc.Close() })
		return doc
	}
	ctx := context.Background()

	t.Run("sizes", func(t *testing.T) {
		doc := must(t, "pages.pdf")
		if doc.NumPages() != 3 {
			t.Fatalf("%d pages, want 3", doc.NumPages())
		}
		for page := range doc.NumPages() {
			size, err := doc.PageSize(page)
			if err != nil {
				t.Fatal(err)
			}
			for _, scale := range []float64{0.5, 1, 2.5} {
				img, err := doc.Render(ctx, page, scale)
				if err != nil {
					t.Fatal(err)
				}
				b := img.Bounds()
				if b.Min != (image.Point{}) || math.Abs(float64(b.Dx())-size.W*scale) > 1 || math.Abs(float64(b.Dy())-size.H*scale) > 1 {
					t.Errorf("page %d at %v: image %v for a page of %v", page+1, scale, b, size)
				}
			}
		}
		if _, err := doc.PageSize(3); err == nil {
			t.Error("a page past the end has a size")
		}
		if _, err := doc.Render(ctx, 0, 0); err == nil {
			t.Error("a scale of zero renders")
		}
	})

	t.Run("lines", func(t *testing.T) {
		doc := must(t, "lines.pdf")
		text, err := doc.Text(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		// A line ends in "\n" alone, which a selection copies as it is.
		if got := strings.TrimSpace(text.String()); got != "First line\nSecond line" {
			t.Errorf("text %q, want the two lines with a newline between", got)
		}
		if got := text.Find("line second"); len(got) != 1 {
			t.Errorf("a phrase across the end of a line is found %d times, want once", len(got))
		}
	})

	t.Run("text", func(t *testing.T) {
		doc := must(t, "coordinates.pdf")
		if size, err := doc.PageSize(0); err != nil || math.Abs(size.W-400) > 0.5 || math.Abs(size.H-300) > 0.5 {
			t.Fatalf("page size %v, %v, want 400 by 300", size, err)
		}
		text, err := doc.Text(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(text.String()); got != "Find me" {
			t.Fatalf("text %q, want %q", got, "Find me")
		}
		matches := text.Find("find  ME")
		if len(matches) != 1 {
			t.Fatalf("%d matches, want 1", len(matches))
		}
		areas := text.Areas(matches[0])
		if len(areas) != 1 {
			t.Fatalf("the phrase covers %d lines, want 1: %v", len(areas), areas)
		}
		for _, scale := range []float64{1, 2, 3} {
			img, err := doc.Render(ctx, 0, scale)
			if err != nil {
				t.Fatal(err)
			}
			ink := inkOf(img)
			if ink.Empty() {
				t.Fatal("the page has no ink")
			}
			if got := pixels(areas[0], scale, 2); !ink.In(got) {
				t.Errorf("at %v the ink %v lies outside the phrase's area %v", scale, ink, got)
			}
			// The area is the phrase, not the page around it.
			if got := pixels(areas[0], scale, 0); got.Dx() > 3*ink.Dx() || got.Dy() > 3*ink.Dy() {
				t.Errorf("at %v the phrase's area %v is far larger than its ink %v", scale, got, ink)
			}
			center := ggpdf.Point{X: float64(ink.Min.X+ink.Max.X) / 2 / scale, Y: float64(ink.Min.Y+ink.Max.Y) / 2 / scale}
			if !areas[0].Contains(center) {
				t.Errorf("at %v the ink's center %v is outside %v", scale, center, areas[0])
			}
		}
	})

	t.Run("links", func(t *testing.T) {
		doc := must(t, "coordinates.pdf")
		links, err := doc.Links(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(links) != 1 {
			t.Fatalf("%d links, want 1", len(links))
		}
		link, ok := ggpdf.LinkAt(links, ggpdf.Point{X: 147, Y: 96})
		if !ok {
			t.Fatalf("no link at its center: %+v", links[0])
		}
		if _, ok := ggpdf.LinkAt(links, ggpdf.Point{X: 390, Y: 290}); ok {
			t.Fatalf("a link in the page's empty corner: %+v", links[0])
		}
		if link.Target.Page != 1 || !link.Target.HasAt || link.URI != "" {
			t.Fatalf("link leads to %+v %q, want a point of page 2", link.Target, link.URI)
		}
		for _, scale := range []float64{1, 2} {
			img, err := doc.Render(ctx, 1, scale)
			if err != nil {
				t.Fatal(err)
			}
			at := image.Pt(int(link.Target.At.X*scale), int(link.Target.At.Y*scale))
			if c := img.RGBAAt(at.X, at.Y); c.R != 255 || c.G != 0 || c.B != 0 {
				t.Errorf("at %v the link's target %v is %v, want the red marker", scale, at, c)
			}
		}
		if links, err := doc.Links(ctx, 1); err != nil || len(links) != 0 {
			t.Errorf("page 2 has links %v, %v", links, err)
		}
		if outline, err := doc.Outline(ctx); err != nil || outline != nil {
			t.Errorf("outline %v, %v, want none", outline, err)
		}
	})

	t.Run("concurrent", func(t *testing.T) {
		doc := must(t, "pages.pdf")
		var wg sync.WaitGroup
		for i := range 12 {
			wg.Go(func() {
				page := i % doc.NumPages()
				if _, err := doc.Render(ctx, page, 1); err != nil {
					t.Error(err)
				}
				if _, err := doc.Text(ctx, page); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
	})

	t.Run("cancel and close", func(t *testing.T) {
		doc := must(t, "pages.pdf")
		done, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := doc.Render(done, 0, 1); err == nil {
			t.Error("a render under a context that ended succeeded")
		}
		if err := doc.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := doc.Render(ctx, 0, 1); err == nil {
			t.Error("a render after Close succeeded")
		}
	})
}

// inkOf is the bounds of the dark pixels of img.
func inkOf(img *image.RGBA) image.Rectangle {
	var ink image.Rectangle
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.RGBAAt(x, y).R < 128 {
				ink = ink.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return ink
}

// pixels is r at scale in whole pixels, grown by slack on every side.
func pixels(r ggpdf.Rect, scale float64, slack int) image.Rectangle {
	s := r.Scale(scale)
	return image.Rect(int(math.Floor(s.Min.X))-slack, int(math.Floor(s.Min.Y))-slack, int(math.Ceil(s.Max.X))+slack, int(math.Ceil(s.Max.Y))+slack)
}
