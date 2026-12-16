// Package ggpdf reads PDF documents for a ggui application: pages as
// images, the text on them with where each character sits, links and the
// outline. A backend that can change a document also adds, changes and
// saves its annotations: see Annotator.
//
// It holds no engine of its own. A Document comes from a backend, such as
// the pdfium and folio packages beside this one, and everything above it,
// the widgets of package pdfview among it, is written against Document
// alone.
//
// # Page space
//
// Every position is in page space: points of 1/72 inch, the origin at the
// top left of the page as it is shown, x to the right and y down, with
// the page's rotation and crop box already applied. A page drawn at scale
// s puts the page-space point (x, y) at pixel (x*s, y*s), which is all a
// view needs to know to lay a highlight over a page.
package ggpdf

import (
	"context"
	"image"
)

// Document is an open PDF. Its methods may be called from any goroutine
// and at the same time; a backend that cannot run them together makes
// them wait for one another. A method given a context that ends returns
// its error, before starting the work where it can.
//
// Pages are numbered from zero.
type Document interface {
	// NumPages is how many pages the document has.
	NumPages() int
	// PageSize is the size of a page in page space.
	PageSize(page int) (Size, error)
	// Render draws a page at scale pixels to the point. The image is the
	// caller's own.
	Render(ctx context.Context, page int, scale float64) (*image.RGBA, error)
	// Text is the text of a page in reading order, as the backend has it.
	Text(ctx context.Context, page int) (*Text, error)
	// Links are the links on a page.
	Links(ctx context.Context, page int) ([]Link, error)
	// Outline is the document's table of contents, nil when it has none.
	Outline(ctx context.Context) ([]OutlineItem, error)
	// Close lets go of the document. Calls made after it fail.
	Close() error
}

// Link is an area of a page that leads somewhere.
type Link struct {
	// Area is what the link covers.
	Area Rect
	// URI is where a link out of the document points, and empty otherwise.
	URI string
	// Target is where a link inside the document goes. Target.Page is -1
	// when it goes nowhere in the document.
	Target Target
}

// Target is a place in a document.
type Target struct {
	// Page is the page, and -1 for no place at all.
	Page int
	// At is the point of the page to show, when HasAt is set.
	At    Point
	HasAt bool
}

// NoTarget is the Target of what leads nowhere in the document.
var NoTarget = Target{Page: -1}

// OutlineItem is one entry of a document's outline.
type OutlineItem struct {
	Title    string
	Target   Target
	URI      string
	Children []OutlineItem
}
