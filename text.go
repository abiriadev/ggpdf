package ggpdf

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Char is one character of a page and the area it occupies. S is usually
// one rune, and more where the engine gives a ligature as its letters.
// A space or a line break the engine made up between words has an empty
// Box.
type Char struct {
	S   string
	Box Rect
}

// Text is the text of a page.
type Text struct {
	// Chars are the characters in reading order, as the backend has it.
	Chars []Char
}

// String is the text as one string.
func (t *Text) String() string {
	var b strings.Builder
	for _, c := range t.Chars {
		b.WriteString(c.S)
	}
	return b.String()
}

// Match is one place a query was found: Chars[First:End] of the Text
// searched.
type Match struct{ First, End int }

// Find returns every place query occurs in t, in order and without
// overlaps. Letters match whatever their case, and any run of white space
// in the text matches any run of it in the query, so a phrase is found
// across the end of a line. An empty query, or one of white space alone,
// finds nothing.
func (t *Text) Find(query string) []Match {
	needle := fold(query, nil)
	if len(needle) == 0 {
		return nil
	}
	var owner []int // the Char each rune of the folded text came from
	var hay []rune
	for i, c := range t.Chars {
		before := len(hay)
		hay = foldInto(hay, c.S)
		for range len(hay) - before {
			owner = append(owner, i)
		}
	}
	var out []Match
	for at := 0; at+len(needle) <= len(hay); {
		if !hasPrefix(hay[at:], needle) {
			at++
			continue
		}
		out = append(out, Match{owner[at], owner[at+len(needle)-1] + 1})
		at += len(needle)
	}
	return out
}

func hasPrefix(s, prefix []rune) bool {
	for i, r := range prefix {
		if s[i] != r {
			return false
		}
	}
	return true
}

// fold is s as Find compares it: lower case, each run of white space one
// space, and none at either end.
func fold(s string, dst []rune) []rune {
	dst = foldInto(dst, s)
	for len(dst) > 0 && dst[len(dst)-1] == ' ' {
		dst = dst[:len(dst)-1]
	}
	for len(dst) > 0 && dst[0] == ' ' {
		dst = dst[1:]
	}
	return dst
}

// foldInto appends s to dst in lower case, a run of white space as one
// space, and that run carrying on from the space dst may end with.
func foldInto(dst []rune, s string) []rune {
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		s = s[n:]
		if unicode.IsSpace(r) {
			if len(dst) == 0 || dst[len(dst)-1] != ' ' {
				dst = append(dst, ' ')
			}
			continue
		}
		dst = append(dst, unicode.ToLower(r))
	}
	return dst
}

// Areas are the areas a run of characters covers, one for each line of
// it: what to paint to highlight a Match or a selection. A character
// carries the line on while it overlaps the one before it in height by
// half of the shorter of the two, as text running across the page does,
// or sits right above or below it and overlaps it in width the same way,
// as text running down a turned page does.
func (t *Text) Areas(m Match) []Rect {
	var out []Rect
	var line, last Rect
	for _, c := range t.Chars[max(m.First, 0):min(m.End, len(t.Chars))] {
		if c.Box.Empty() {
			continue
		}
		if !line.Empty() && !sameLine(last, c.Box) {
			out = append(out, line)
			line = Rect{}
		}
		line, last = line.Union(c.Box), c.Box
	}
	if !line.Empty() {
		out = append(out, line)
	}
	return out
}

func sameLine(a, b Rect) bool {
	high := min(a.Max.Y, b.Max.Y) - max(a.Min.Y, b.Min.Y)
	if high >= min(a.Dy(), b.Dy())/2 {
		return true
	}
	wide := min(a.Max.X, b.Max.X) - max(a.Min.X, b.Min.X)
	return wide >= min(a.Dx(), b.Dx())/2 && -high <= max(a.Dy(), b.Dy())
}

// CharAt is the index of the character whose Box holds p, and -1 when
// there is none.
func (t *Text) CharAt(p Point) int {
	for i, c := range t.Chars {
		if c.Box.Contains(p) {
			return i
		}
	}
	return -1
}

// CaretAt is the place between characters nearest p, as a selection
// dragged to p ends there: an index into Chars from 0, before the first,
// to len(Chars), after the last. The character nearest p is the one on the
// line nearest p, then the nearest along that line, so a point in the
// margin or between two lines still lands in the text; the caret goes
// after it when p is past its middle. A page with no character that has a
// Box has its caret at 0. It reads lines across the page; on a page turned
// on its side it still finds the nearest character, less well.
func (t *Text) CaretAt(p Point) int {
	best, bestY, bestX := -1, 0.0, 0.0
	for i, c := range t.Chars {
		if c.Box.Empty() {
			continue
		}
		dy, dx := outside(p.Y, c.Box.Min.Y, c.Box.Max.Y), outside(p.X, c.Box.Min.X, c.Box.Max.X)
		if best < 0 || dy < bestY || dy == bestY && dx < bestX {
			best, bestY, bestX = i, dy, dx
		}
	}
	if best < 0 {
		return 0
	}
	if box := t.Chars[best].Box; p.X >= (box.Min.X+box.Max.X)/2 {
		return best + 1
	}
	return best
}

// outside is how far v is outside the span from lo to hi, and 0 inside it.
func outside(v, lo, hi float64) float64 {
	return max(lo-v, v-hi, 0)
}

// Slice is the text of a run of characters, a Match or a selection.
func (t *Text) Slice(m Match) string {
	first := min(max(m.First, 0), len(t.Chars))
	end := min(max(m.End, first), len(t.Chars))
	var b strings.Builder
	for _, c := range t.Chars[first:end] {
		b.WriteString(c.S)
	}
	return b.String()
}

// LinkAt is the link of links whose Area holds p. A later link lies over
// an earlier one, as the page draws them.
func LinkAt(links []Link, p Point) (Link, bool) {
	for i := len(links) - 1; i >= 0; i-- {
		if links[i].Area.Contains(p) {
			return links[i], true
		}
	}
	return Link{}, false
}
