package pdfium

import (
	"bytes"
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"testing"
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
	e, err := New(Options{CacheDir: filepath.Join(os.TempDir(), "ggpdf-test-pdfium")})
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
