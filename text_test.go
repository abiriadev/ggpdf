package ggpdf

import (
	"math"
	"reflect"
	"testing"
)

// line lays s out along one line at height y, each character 10 wide and
// 12 high, with white space taking room but no Box.
func line(s string, x, y float64) []Char {
	var out []Char
	for _, r := range s {
		c := Char{S: string(r)}
		if r != ' ' && r != '\n' {
			c.Box = R(x, y, x+10, y+12)
		}
		out = append(out, c)
		x += 10
	}
	return out
}

func TestFind(t *testing.T) {
	text := &Text{Chars: append(line("The quick\n", 0, 0), line("brown  Fox the end", 0, 20)...)}
	for _, tt := range []struct {
		query string
		want  []Match
	}{
		{"the", []Match{{0, 3}, {21, 24}}},
		{"QUICK brown", []Match{{4, 15}}},
		{"  fox ", []Match{{17, 20}}},
		{"brown fox", []Match{{10, 20}}},
		{"e e", []Match{{23, 26}}},
		{"", nil},
		{" \n", nil},
		{"missing", nil},
	} {
		if got := text.Find(tt.query); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Find(%q) = %v, want %v", tt.query, got, tt.want)
		}
	}
	if got := text.String(); got != "The quick\nbrown  Fox the end" {
		t.Errorf("String() = %q", got)
	}
}

func TestFindLigature(t *testing.T) {
	text := &Text{Chars: []Char{{S: "o", Box: R(0, 0, 10, 12)}, {S: "ffi", Box: R(10, 0, 20, 12)}, {S: "ce", Box: R(20, 0, 40, 12)}}}
	if got := text.Find("fic"); !reflect.DeepEqual(got, []Match{{1, 3}}) {
		t.Errorf("Find across a ligature = %v", got)
	}
}

func TestAreas(t *testing.T) {
	text := &Text{Chars: append(line("ab cd\n", 100, 0), line("ef", 0, 20)...)}
	got := text.Areas(Match{1, 8})
	want := []Rect{R(110, 0, 150, 12), R(0, 20, 20, 32)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Areas over a line break = %v, want %v", got, want)
	}
	if got := text.Areas(Match{2, 3}); got != nil {
		t.Errorf("Areas of a space = %v, want none", got)
	}
	if got := text.Areas(Match{-3, 99}); len(got) != 2 {
		t.Errorf("Areas past the ends = %v, want both lines", got)
	}
	// Text running down a turned page: each character under the last.
	var down []Char
	for i, r := range "abc" {
		down = append(down, Char{S: string(r), Box: R(50, float64(i)*12, 62, float64(i)*12+10)})
	}
	if got := (&Text{Chars: down}).Areas(Match{0, 3}); !reflect.DeepEqual(got, []Rect{R(50, 0, 62, 34)}) {
		t.Errorf("Areas of text running down = %v", got)
	}
}

func TestCharAtAndLinkAt(t *testing.T) {
	text := &Text{Chars: line("a b", 0, 0)}
	for p, want := range map[Point]int{{5, 5}: 0, {15, 5}: -1, {20, 0}: 2, {30, 5}: -1, {5, 12}: -1} {
		if got := text.CharAt(p); got != want {
			t.Errorf("CharAt(%v) = %d, want %d", p, got, want)
		}
	}
	links := []Link{{Area: R(0, 0, 100, 100), URI: "under"}, {Area: R(50, 50, 60, 60), URI: "over"}}
	if l, ok := LinkAt(links, Point{55, 55}); !ok || l.URI != "over" {
		t.Errorf("LinkAt where two overlap = %+v, %v", l, ok)
	}
	if l, ok := LinkAt(links, Point{10, 10}); !ok || l.URI != "under" {
		t.Errorf("LinkAt = %+v, %v", l, ok)
	}
	if _, ok := LinkAt(links, Point{100, 100}); ok {
		t.Error("LinkAt on the far corner found a link")
	}
}

func TestAffine(t *testing.T) {
	// A quarter turn: PDF (x, y) of a 300 by 400 page lands at (y, x).
	m := AffineFrom(Point{0, 0}, Point{0, 1024}, Point{1024, 0}, 1024)
	if got := m.Apply(Point{30, 70}); got != (Point{70, 30}) {
		t.Errorf("Apply = %v", got)
	}
	if got := m.ApplyRect(10, 20, 30, 40); got != R(20, 10, 40, 30) {
		t.Errorf("ApplyRect = %v", got)
	}
	// A flip with an offset, as a page that is not turned has.
	m = AffineFrom(Point{-5, 100}, Point{95, 100}, Point{-5, 0}, 100)
	if got := m.Apply(Point{10, 10}); got != (Point{5, 90}) {
		t.Errorf("Apply with a flip = %v", got)
	}
	// Invert undoes either map, a turn with an offset among them.
	for _, m := range []Affine{m, AffineFrom(Point{400, 7}, Point{400, 1031}, Point{-624, 7}, 1024)} {
		for _, p := range []Point{{0, 0}, {30, 70}, {-12.5, 300}} {
			if got := m.Invert().Apply(m.Apply(p)); math.Abs(got.X-p.X) > 1e-9 || math.Abs(got.Y-p.Y) > 1e-9 {
				t.Errorf("Invert of %v takes %v back to %v", m, p, got)
			}
		}
	}
}

func TestCaretAt(t *testing.T) {
	// "ab cd" on a line at y 0, "ef" at y 20; a made-up space has no Box.
	text := &Text{Chars: append(line("ab cd\n", 0, 0), line("ef", 0, 20)...)}
	for _, tt := range []struct {
		name string
		at   Point
		want int
	}{
		{"left half of a", Point{2, 6}, 0},
		{"right half of a", Point{8, 6}, 1},
		{"left half of c", Point{31, 6}, 3},
		{"past the end of the line", Point{90, 6}, 5},
		{"left of the line", Point{-20, 6}, 0},
		{"above the text", Point{12, -40}, 1},
		{"between the lines, nearer the first", Point{15, 14}, 2},
		{"between the lines, nearer the second", Point{12, 19}, 7},
		{"below the text", Point{100, 200}, 8},
	} {
		if got := text.CaretAt(tt.at); got != tt.want {
			t.Errorf("%s: CaretAt(%v) = %d, want %d", tt.name, tt.at, got, tt.want)
		}
	}
	if got := (&Text{Chars: []Char{{S: " "}}}).CaretAt(Point{5, 5}); got != 0 {
		t.Errorf("a page without boxes has its caret at %d", got)
	}
}

func TestSlice(t *testing.T) {
	text := &Text{Chars: line("hello world", 0, 0)}
	for _, tt := range []struct {
		m    Match
		want string
	}{
		{Match{0, 5}, "hello"},
		{Match{6, 11}, "world"},
		{Match{3, 3}, ""},
		{Match{-2, 2}, "he"},
		{Match{9, 40}, "ld"},
		{Match{40, 50}, ""},
	} {
		if got := text.Slice(tt.m); got != tt.want {
			t.Errorf("Slice(%v) = %q, want %q", tt.m, got, tt.want)
		}
	}
}
