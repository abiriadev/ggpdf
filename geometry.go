package ggpdf

import "math"

// Point is a position in page space.
type Point struct{ X, Y float64 }

// Size is the size of a page, in points.
type Size struct{ W, H float64 }

// Rect is an area of a page: Min is its top left corner and Max its
// bottom right.
type Rect struct{ Min, Max Point }

// R is the Rect with corners (x0, y0) and (x1, y1), in either order.
func R(x0, y0, x1, y1 float64) Rect {
	return Rect{Point{math.Min(x0, x1), math.Min(y0, y1)}, Point{math.Max(x0, x1), math.Max(y0, y1)}}
}

// Dx is the width of r.
func (r Rect) Dx() float64 { return r.Max.X - r.Min.X }

// Dy is the height of r.
func (r Rect) Dy() float64 { return r.Max.Y - r.Min.Y }

// Empty reports whether r covers nothing.
func (r Rect) Empty() bool { return r.Min.X >= r.Max.X || r.Min.Y >= r.Max.Y }

// Contains reports whether p is inside r. The top and left edges are
// inside and the others are not, so areas side by side share no point.
func (r Rect) Contains(p Point) bool {
	return p.X >= r.Min.X && p.X < r.Max.X && p.Y >= r.Min.Y && p.Y < r.Max.Y
}

// Union is the smallest Rect holding both r and s. An empty Rect adds
// nothing to the other.
func (r Rect) Union(s Rect) Rect {
	switch {
	case r.Empty():
		return s
	case s.Empty():
		return r
	}
	return Rect{
		Point{math.Min(r.Min.X, s.Min.X), math.Min(r.Min.Y, s.Min.Y)},
		Point{math.Max(r.Max.X, s.Max.X), math.Max(r.Max.Y, s.Max.Y)},
	}
}

// Scale is r with every coordinate multiplied by s: r in the pixels of a
// page drawn at scale s.
func (r Rect) Scale(s float64) Rect {
	return Rect{Point{r.Min.X * s, r.Min.Y * s}, Point{r.Max.X * s, r.Max.Y * s}}
}

// Affine maps one plane onto another: (x, y) goes to
// (A*x + C*y + E, B*x + D*y + F). A backend uses one to bring an engine's
// own coordinates into page space.
type Affine struct{ A, B, C, D, E, F float64 }

// Apply is where m takes p.
func (m Affine) Apply(p Point) Point {
	return Point{m.A*p.X + m.C*p.Y + m.E, m.B*p.X + m.D*p.Y + m.F}
}

// ApplyRect is the bounds of where m takes the corners (x0, y0) and
// (x1, y1), which is the image of that rectangle whenever m turns by
// quarter turns only, as a page's rotation does.
func (m Affine) ApplyRect(x0, y0, x1, y1 float64) Rect {
	p, q := m.Apply(Point{x0, y0}), m.Apply(Point{x1, y1})
	return R(p.X, p.Y, q.X, q.Y)
}

// AffineFrom is the map that takes (0, 0) to o, (n, 0) to x and (0, n)
// to y.
func AffineFrom(o, x, y Point, n float64) Affine {
	return Affine{
		A: (x.X - o.X) / n, B: (x.Y - o.Y) / n,
		C: (y.X - o.X) / n, D: (y.Y - o.Y) / n,
		E: o.X, F: o.Y,
	}
}

// Invert is the map that undoes m. m must not flatten the plane, as the
// map of a page never does.
func (m Affine) Invert() Affine {
	det := m.A*m.D - m.B*m.C
	a, b, c, d := m.D/det, -m.B/det, -m.C/det, m.A/det
	return Affine{A: a, B: b, C: c, D: d, E: -(a*m.E + c*m.F), F: -(b*m.E + d*m.F)}
}
