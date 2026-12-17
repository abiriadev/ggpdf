package pdfium_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"math"
	"os"
	"testing"

	"github.com/abiriadev/ggpdf"
	"github.com/abiriadev/ggpdf/internal/conformance"
	"github.com/abiriadev/ggpdf/pdfium"
)

// engine is an engine for a test, its compiled code kept between runs.
func engine(t *testing.T) *pdfium.Engine {
	t.Helper()
	e, err := pdfium.New(pdfium.TestOptions())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e
}

// annotator opens a fixture to annotate.
func annotator(t *testing.T, e *pdfium.Engine, name string) (ggpdf.Document, ggpdf.Annotator) {
	t.Helper()
	doc, err := e.Open(conformance.Fixture(name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc, doc.(ggpdf.Annotator)
}

// linesOf are the areas of the first match of query on a page.
func linesOf(t *testing.T, doc ggpdf.Document, page int, query string) []ggpdf.Rect {
	t.Helper()
	text, err := doc.Text(context.Background(), page)
	if err != nil {
		t.Fatal(err)
	}
	found := text.Find(query)
	if len(found) == 0 {
		t.Fatalf("no %q on page %d", query, page+1)
	}
	return text.Areas(found[0])
}

func near(a, b ggpdf.Rect) bool {
	const slack = 0.5
	return math.Abs(a.Min.X-b.Min.X) <= slack && math.Abs(a.Min.Y-b.Min.Y) <= slack &&
		math.Abs(a.Max.X-b.Max.X) <= slack && math.Abs(a.Max.Y-b.Max.Y) <= slack
}

func nearAll(a, b []ggpdf.Rect) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !near(a[i], b[i]) {
			return false
		}
	}
	return true
}

// only is the one annotation of a page.
func only(t *testing.T, an ggpdf.Annotator, page int) ggpdf.Annotation {
	t.Helper()
	got, err := an.Annotations(context.Background(), page)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("%d annotations on page %d, want 1: %+v", len(got), page+1, got)
	}
	return got[0]
}

// tinted counts the pixels of a page's area that are more yellow than
// grey: a highlight's colour behind the text.
func tinted(t *testing.T, doc ggpdf.Document, page int, area ggpdf.Rect) int {
	t.Helper()
	const scale = 2
	img, err := doc.Render(context.Background(), page, scale)
	if err != nil {
		t.Fatal(err)
	}
	r := image.Rect(int(area.Min.X*scale), int(area.Min.Y*scale), int(area.Max.X*scale), int(area.Max.Y*scale))
	n := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if int(c.R)-int(c.B) > 60 && int(c.G)-int(c.B) > 60 {
				n++
			}
		}
	}
	return n
}

func TestAHighlightIsAddedChangedSavedAndRemoved(t *testing.T) {
	ctx := context.Background()
	e := engine(t)
	doc, an := annotator(t, e, "lines.pdf")
	lines := linesOf(t, doc, 0, "First line")
	yellow := color.NRGBA{255, 230, 0, 255}
	if tinted(t, doc, 0, lines[0]) != 0 {
		t.Fatal("the fixture is tinted before any highlight")
	}

	added, err := an.AddAnnotation(ctx, 0, ggpdf.Annotation{Kind: ggpdf.Highlight, Lines: lines, Color: yellow, Contents: "a comment", Author: "someone"})
	if err != nil {
		t.Fatal(err)
	}
	if added.ID == "" || !near(added.Area, lines[0]) {
		t.Fatalf("added %+v: want an ID and the area of the line", added)
	}
	got := only(t, an, 0)
	if got.ID != added.ID || got.Kind != ggpdf.Highlight || !nearAll(got.Lines, lines) || got.Color != yellow || got.Contents != "a comment" || got.Author != "someone" {
		t.Fatalf("read back %+v, want %+v", got, added)
	}
	if tinted(t, doc, 0, lines[0]) == 0 {
		t.Fatal("the highlight is not drawn")
	}
	// Drawn, the highlight has an appearance, and its colour is read from
	// that.
	if got := only(t, an, 0); got.Color != yellow || !nearAll(got.Lines, lines) {
		t.Fatalf("after drawing, read back colour %v and lines %v; want %v and %v", got.Color, got.Lines, yellow, lines)
	}

	green := color.NRGBA{0, 200, 0, 255}
	if err := an.UpdateAnnotation(ctx, 0, ggpdf.Annotation{ID: added.ID, Color: green, Contents: "changed"}); err != nil {
		t.Fatal(err)
	}
	if tinted(t, doc, 0, lines[0]) != 0 {
		t.Fatal("the highlight is still drawn yellow after it was made green")
	}
	if got := only(t, an, 0); got.Color != green || got.Contents != "changed" || got.Author != "" || got.Kind != ggpdf.Highlight {
		t.Fatalf("after the update, read back %+v", got)
	}

	var saved bytes.Buffer
	if err := an.Save(ctx, &saved); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(conformance.Fixture("lines.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(saved.Bytes(), original) {
		t.Fatal("the saved file does not keep the original as it was")
	}
	reopened, err := e.OpenReader(bytes.NewReader(saved.Bytes()), int64(saved.Len()))
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if got := only(t, reopened.(ggpdf.Annotator), 0); got.ID != added.ID || got.Color != green || got.Contents != "changed" || !nearAll(got.Lines, lines) {
		t.Fatalf("reopened, read back %+v", got)
	}

	if err := an.RemoveAnnotation(ctx, 0, added.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := an.Annotations(ctx, 0); err != nil || len(got) != 0 {
		t.Fatalf("after removing it, annotations %v, %v", got, err)
	}
	if err := an.RemoveAnnotation(ctx, 0, added.ID); err == nil {
		t.Fatal("removed an annotation twice")
	}
	// Saved again, the file has it no more.
	saved.Reset()
	if err := an.Save(ctx, &saved); err != nil {
		t.Fatal(err)
	}
	emptied, err := e.OpenReader(bytes.NewReader(saved.Bytes()), int64(saved.Len()))
	if err != nil {
		t.Fatal(err)
	}
	defer emptied.Close()
	if got, err := emptied.(ggpdf.Annotator).Annotations(ctx, 0); err != nil || len(got) != 0 {
		t.Fatalf("saved after the removal, the file has %v, %v", got, err)
	}
}

func TestAnnotationsKeepTheirPlaceOnATurnedPage(t *testing.T) {
	ctx := context.Background()
	doc, an := annotator(t, engine(t), "coordinates.pdf")
	lines := linesOf(t, doc, 0, "Find me")
	for _, kind := range []ggpdf.AnnotationKind{ggpdf.Underline, ggpdf.StrikeOut, ggpdf.Squiggly} {
		a, err := an.AddAnnotation(ctx, 0, ggpdf.Annotation{Kind: kind, Lines: lines, Color: color.NRGBA{200, 0, 0, 255}})
		if err != nil {
			t.Fatal(err)
		}
		got := only(t, an, 0)
		if got.Kind != kind || !nearAll(got.Lines, lines) {
			t.Fatalf("kind %v: read back %v over %v, want %v", kind, got.Kind, got.Lines, lines)
		}
		if err := an.RemoveAnnotation(ctx, 0, a.ID); err != nil {
			t.Fatal(err)
		}
	}
	at := ggpdf.R(50, 60, 50, 60)
	note, err := an.AddAnnotation(ctx, 0, ggpdf.Annotation{Kind: ggpdf.Note, Area: at, Contents: "a note"})
	if err != nil {
		t.Fatal(err)
	}
	if got := only(t, an, 0); got.ID != note.ID || got.Contents != "a note" || math.Abs(got.Area.Min.X-50) > 0.5 || math.Abs(got.Area.Min.Y-60) > 0.5 {
		t.Fatalf("read back the note %+v, want it at (50, 60)", got)
	}
}

func TestAnAnnotationThatCannotBeAddedIsRefused(t *testing.T) {
	ctx := context.Background()
	_, an := annotator(t, engine(t), "lines.pdf")
	for _, a := range []ggpdf.Annotation{
		{Kind: ggpdf.OtherAnnotation, Area: ggpdf.R(0, 0, 10, 10)},
		{Kind: ggpdf.Highlight},
	} {
		if _, err := an.AddAnnotation(ctx, 0, a); err == nil {
			t.Errorf("added %+v", a)
		}
	}
	if _, err := an.AddAnnotation(ctx, 5, ggpdf.Annotation{Kind: ggpdf.Note}); err == nil {
		t.Error("added a note to a page the document does not have")
	}
	if err := an.UpdateAnnotation(ctx, 0, ggpdf.Annotation{ID: "nothing"}); err == nil {
		t.Error("updated an annotation that is not there")
	}
	if got, err := an.Annotations(ctx, 0); err != nil || len(got) != 0 {
		t.Fatalf("refused additions left %v, %v", got, err)
	}
}

func TestASavedAnnotationCarriesItsAppearance(t *testing.T) {
	ctx := context.Background()
	doc, an := annotator(t, engine(t), "lines.pdf")
	// Saved before its page is ever drawn.
	if _, err := an.AddAnnotation(ctx, 0, ggpdf.Annotation{Kind: ggpdf.Highlight, Lines: linesOf(t, doc, 0, "First line"), Color: color.NRGBA{255, 230, 0, 255}}); err != nil {
		t.Fatal(err)
	}
	var saved bytes.Buffer
	if err := an.Save(ctx, &saved); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(saved.Bytes(), []byte("/AP")) {
		t.Error("the saved highlight has no appearance")
	}
	for _, key := range []string{"/T()", "/Contents()"} {
		if bytes.Contains(saved.Bytes(), []byte(key)) {
			t.Errorf("the saved highlight has an empty %s", key)
		}
	}
}

func TestASaveAppendsOnlyWhatChanged(t *testing.T) {
	ctx := context.Background()
	doc, an := annotator(t, engine(t), "lines.pdf")
	// Drawn, the page's content and font are parsed, which PDFium would
	// write again with the change.
	if _, err := doc.Render(ctx, 0, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := an.AddAnnotation(ctx, 0, ggpdf.Annotation{Kind: ggpdf.Underline, Lines: linesOf(t, doc, 0, "Second line"), Color: color.NRGBA{255, 0, 0, 255}}); err != nil {
		t.Fatal(err)
	}
	var saved bytes.Buffer
	if err := an.Save(ctx, &saved); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(conformance.Fixture("lines.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	update := saved.Bytes()[len(original):]
	for _, kept := range []string{"/Subtype /Underline", "/Annots"} {
		if !bytes.Contains(update, []byte(kept)) {
			t.Errorf("the update has no %s", kept)
		}
	}
	for _, left := range []string{"/BaseFont", "/Type /Pages"} {
		if bytes.Contains(update, []byte(left)) {
			t.Errorf("the update writes again %s, which did not change", left)
		}
	}
	if bytes.Count(update, []byte(" obj\n")) > 3 {
		t.Errorf("the update has %d objects, want the page, the underline and its appearance", bytes.Count(update, []byte(" obj\n")))
	}
}

func TestAPageTooLargeToDrawIsRefused(t *testing.T) {
	doc, err := engine(t).Open(conformance.Fixture("lines.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	// 400 by 300 points at 100 times is more than 4 GiB of pixels.
	if img, err := doc.Render(context.Background(), 0, 100); err == nil {
		t.Errorf("drew a page of %v", img.Bounds())
	}
	if _, err := doc.Render(context.Background(), 0, 1); err != nil {
		t.Errorf("after one too large, a page draws no more: %v", err)
	}
}
