package pdfium

import (
	"bytes"
	"context"
	"fmt"
	"image/color"
	"math"
	"testing"
	"time"

	"github.com/abiriadev/ggpdf"
	"github.com/gen2brain/folio/syntax"
)

// object is an object of a file made by build.
type object struct {
	num, gen int
	body     string
}

// build makes a PDF file of objects, with a table of cross-references.
func build(objects []object) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	at, gen := map[int]int{}, map[int]int{}
	size := 1
	for _, o := range objects {
		at[o.num], gen[o.num] = b.Len(), o.gen
		size = max(size, o.num+1)
		fmt.Fprintf(&b, "%d %d obj\n%s\nendobj\n", o.num, o.gen, o.body)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f\r\n", size)
	for i := 1; i < size; i++ {
		if a, ok := at[i]; ok {
			fmt.Fprintf(&b, "%010d %05d n\r\n", a, gen[i])
		} else {
			fmt.Fprintf(&b, "0000000000 00001 f\r\n")
		}
	}
	fmt.Fprintf(&b, "trailer\n<</Size %d /Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", size, xref)
	return b.Bytes()
}

func open(t *testing.T, file []byte) *document {
	t.Helper()
	e, err := New(testOptions())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	doc, err := e.OpenReader(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { doc.Close() })
	return doc.(*document)
}

func TestAFileWithAnObjectUsedAgainIsSavedWhole(t *testing.T) {
	// PDFium writes object 3 again as 3 0, and the reference to it as
	// 3 0 R: left out as unchanged, it would leave 3 0 R naming nothing.
	original := build([]object{
		{1, 0, "<</Type/Catalog/Pages 2 0 R>>"},
		{2, 0, "<</Type/Pages/Kids[3 2 R]/Count 1>>"},
		// The page keeps its annotations apart, so is the same with another.
		{3, 2, "<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]/Annots 4 0 R>>"},
		{4, 0, "[]"},
	})
	doc := open(t, original)
	ctx := context.Background()
	if _, err := doc.AddAnnotation(ctx, 0, ggpdf.Annotation{Kind: ggpdf.Note, Area: ggpdf.R(10, 10, 0, 0)}); err != nil {
		t.Fatal(err)
	}
	var saved bytes.Buffer
	if err := doc.Save(ctx, &saved); err != nil {
		t.Fatal(err)
	}
	update := saved.Bytes()[len(original):]
	if !bytes.Contains(update, []byte("2 0 obj")) || !bytes.Contains(update, []byte("3 0 obj")) {
		t.Errorf("the update leaves out the objects PDFium numbered anew:\n%s", update)
	}
}

func TestASaveWithNoChangesLeavesTheFileAsItWas(t *testing.T) {
	original := build([]object{
		{1, 0, "<</Type/Catalog/Pages 2 0 R>>"},
		{2, 0, "<</Type/Pages/Kids[3 0 R]/Count 1>>"},
		{3, 0, "<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>"},
	})
	var saved bytes.Buffer
	if err := open(t, original).Save(context.Background(), &saved); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(saved.Bytes(), original) {
		t.Errorf("saved with no changes, the file gained\n%s", saved.Bytes()[min(len(original), saved.Len()):])
	}
}

func TestAStampKeepsItsLookWhenItsCommentChanges(t *testing.T) {
	look := "0 0 1 rg 0 0 100 50 re f"
	doc := open(t, build([]object{
		{1, 0, "<</Type/Catalog/Pages 2 0 R>>"},
		{2, 0, "<</Type/Pages/Kids[3 0 R]/Count 1>>"},
		{3, 0, "<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]/Annots[4 0 R]>>"},
		{4, 0, "<</Type/Annot/Subtype/Stamp/Rect[50 50 150 100]/NM(s)/AP<</N 5 0 R>>>>"},
		{5, 0, fmt.Sprintf("<</Type/XObject/Subtype/Form/BBox[0 0 100 50]/Length %d>>\nstream\n%s\nendstream", len(look), look)},
	}))
	ctx := context.Background()
	blue := func() bool {
		img, err := doc.Render(ctx, 0, 1)
		if err != nil {
			t.Fatal(err)
		}
		r, g, b, _ := img.At(100, 125).RGBA()
		return r < 0x2000 && g < 0x2000 && b > 0xe000
	}
	if !blue() {
		t.Fatal("the stamp is not drawn")
	}
	got, err := doc.Annotations(ctx, 0)
	if err != nil || len(got) != 1 {
		t.Fatalf("the annotations are %v, %v", got, err)
	}
	stamp := got[0]
	stamp.Contents = "seen"
	stamp.Color = color.NRGBA{255, 0, 0, 255}
	if err := doc.UpdateAnnotation(ctx, 0, stamp); err != nil {
		t.Fatal(err)
	}
	if !blue() {
		t.Error("the stamp lost its look with its comment")
	}
	if got, _ := doc.Annotations(ctx, 0); len(got) != 1 || got[0].Contents != "seen" {
		t.Errorf("after the change the annotations are %v", got)
	}
}

func TestEncodeWritesANumberAsPDFReadsIt(t *testing.T) {
	for v, want := range map[float64]string{1e21: "1000000000000000000000.0", 0.5: "0.5", -2: "-2.0"} {
		var b bytes.Buffer
		if err := encode(&b, syntax.Real(v)); err != nil || b.String() != want {
			t.Errorf("%v is written %q, %v, want %q", v, b.String(), err, want)
		}
	}
	for _, v := range []float64{math.NaN(), math.Inf(1)} {
		if err := encode(&bytes.Buffer{}, syntax.Real(v)); err == nil {
			t.Errorf("%v is written, though PDF has no such number", v)
		}
	}
}

func TestAnOutlineThatLoopsEnds(t *testing.T) {
	// Each of A, B and C has A for its first child.
	doc := open(t, build([]object{
		{1, 0, "<</Type/Catalog/Pages 2 0 R/Outlines 4 0 R>>"},
		{2, 0, "<</Type/Pages/Kids[3 0 R]/Count 1>>"},
		{3, 0, "<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>"},
		{4, 0, "<</Type/Outlines/First 5 0 R/Last 7 0 R/Count 3>>"},
		{5, 0, "<</Title(A)/Parent 4 0 R/Next 6 0 R/First 5 0 R/Last 5 0 R/Count 1>>"},
		{6, 0, "<</Title(B)/Parent 4 0 R/Prev 5 0 R/Next 7 0 R/First 5 0 R/Last 5 0 R/Count 1>>"},
		{7, 0, "<</Title(C)/Parent 4 0 R/Prev 6 0 R/First 5 0 R/Last 5 0 R/Count 1>>"},
	}))
	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, err := doc.Outline(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the outline of an outline that loops never ends")
	}
}

func TestAnOutlineItemLeadsWhereItsActionDoes(t *testing.T) {
	doc := open(t, build([]object{
		{1, 0, "<</Type/Catalog/Pages 2 0 R/Outlines 4 0 R>>"},
		{2, 0, "<</Type/Pages/Kids[3 0 R]/Count 1>>"},
		{3, 0, "<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>"},
		{4, 0, "<</Type/Outlines/First 5 0 R/Last 6 0 R/Count 2>>"},
		{5, 0, "<</Title(Go)/Parent 4 0 R/Next 6 0 R/A<</S/GoTo/D[3 0 R/XYZ 0 150 null]>>>>"},
		{6, 0, "<</Title(Web)/Parent 4 0 R/Prev 5 0 R/A<</S/URI/URI(https://example.com/)>>>>"},
	}))
	items, err := doc.Outline(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("the outline is %+v", items)
	}
	if got := items[0].Target; got.Page != 0 || !got.HasAt || got.At.Y != 50 {
		t.Errorf("Go leads to %+v, want page 0 at y 50", got)
	}
	if got := items[1].URI; got != "https://example.com/" {
		t.Errorf("Web opens %q", got)
	}
}

func TestAnOutlineThatLoopsKeepsItsItems(t *testing.T) {
	// A and B both have A for their first child.
	doc := open(t, build([]object{
		{1, 0, "<</Type/Catalog/Pages 2 0 R/Outlines 4 0 R>>"},
		{2, 0, "<</Type/Pages/Kids[3 0 R]/Count 1>>"},
		{3, 0, "<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 200]>>"},
		{4, 0, "<</Type/Outlines/First 5 0 R/Last 6 0 R/Count 2>>"},
		{5, 0, "<</Title(A)/Parent 4 0 R/Next 6 0 R/First 5 0 R/Last 5 0 R/Count 1>>"},
		{6, 0, "<</Title(B)/Parent 4 0 R/Prev 5 0 R/First 5 0 R/Last 5 0 R/Count 1>>"},
	}))
	items, err := doc.Outline(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[1].Title != "B" {
		t.Fatalf("the top of the outline is %d items", len(items))
	}
	depth := 0
	for at := items; len(at) > 0; at = at[0].Children {
		depth++
	}
	if depth > 64 {
		t.Errorf("the outline is %d levels deep", depth)
	}
}
