package ggpdf

import (
	"context"
	"image/color"
	"io"
)

// AnnotationKind is what an annotation does.
type AnnotationKind int

const (
	// OtherAnnotation is a kind ggpdf does not tell apart: a stamp, a
	// drawing, a free text box and the rest. It can be read and removed.
	OtherAnnotation AnnotationKind = iota
	// Highlight marks text with a colour behind it.
	Highlight
	// Underline draws a line under text.
	Underline
	// StrikeOut draws a line through text.
	StrikeOut
	// Squiggly draws a wavy line under text.
	Squiggly
	// Note is a sticky note: an icon on the page with text of its own.
	Note
)

// Marks reports whether k marks text: whether an annotation of it has
// Lines.
func (k AnnotationKind) Marks() bool { return k >= Highlight && k <= Squiggly }

// Annotation is a mark made on a page after it was written: a highlight
// or a note, say. Links and form fields are annotations to PDF too, but
// ggpdf has them elsewhere and leaves them out.
type Annotation struct {
	// ID tells the annotation apart from the others of its page. It is
	// the annotation's name in the file when it has one. One without a
	// name gets an ID from where it is in its page's list, which holds
	// only until an annotation is added to or removed from that page.
	ID string
	// Kind is what it does.
	Kind AnnotationKind
	// Area is the rectangle it takes on the page.
	Area Rect
	// Lines are the areas of text an annotation that marks text covers,
	// one for each line, in the order they read.
	Lines []Rect
	// Color is its colour. Alpha is how opaque it is drawn. A backend may
	// draw a Note in a colour of its own: PDFium draws every note yellow,
	// and once one is drawn, reads that as its colour.
	Color color.NRGBA
	// Contents is its text: a note's, or a comment made on what an
	// annotation marks.
	Contents string
	// Author is who made it, as the application that did said.
	Author string
}

// Annotator is a Document whose annotations can be read and changed, as
// a backend that can change a document offers. Changes stay with the
// open document, and show on pages rendered after them, until Save
// writes them.
//
// A page's annotations may be in any order, and a change may reorder
// them.
type Annotator interface {
	// Annotations are the annotations of a page.
	Annotations(ctx context.Context, page int) ([]Annotation, error)
	// AddAnnotation adds a to a page. An annotation that marks text needs
	// Lines and takes its Area from them; a Note needs an Area, whose top
	// left is where its icon goes. An empty ID gets a new one. The
	// annotation as added is returned.
	AddAnnotation(ctx context.Context, page int, a Annotation) (Annotation, error)
	// UpdateAnnotation gives the annotation of a page with a.ID the
	// Color, Contents and Author of a. Its kind and where it is stay. An
	// annotation of a kind ggpdf does not tell apart keeps its colour.
	UpdateAnnotation(ctx context.Context, page int, a Annotation) error
	// RemoveAnnotation removes the annotation of a page with the ID.
	RemoveAnnotation(ctx context.Context, page int, id string) error
	// Save writes the document as it is now, changes and all, to w. It
	// appends the changes to the file as it was opened, which leaves the
	// bytes that were there before, those a signature signs among them,
	// as they were. A signature that allows no changes is still broken by
	// them.
	Save(ctx context.Context, w io.Writer) error
}
