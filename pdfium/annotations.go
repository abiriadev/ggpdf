package pdfium

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image/color"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/abiriadev/ggpdf"
	gopdfium "github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/structs"
)

var _ ggpdf.Annotator = (*document)(nil)

// kinds are the subtypes ggpdf tells apart.
var kinds = map[enums.FPDF_ANNOTATION_SUBTYPE]ggpdf.AnnotationKind{
	enums.FPDF_ANNOT_SUBTYPE_HIGHLIGHT: ggpdf.Highlight,
	enums.FPDF_ANNOT_SUBTYPE_UNDERLINE: ggpdf.Underline,
	enums.FPDF_ANNOT_SUBTYPE_STRIKEOUT: ggpdf.StrikeOut,
	enums.FPDF_ANNOT_SUBTYPE_SQUIGGLY:  ggpdf.Squiggly,
	enums.FPDF_ANNOT_SUBTYPE_TEXT:      ggpdf.Note,
}

// subtypes are the subtypes an annotation of a kind is added as.
var subtypes = map[ggpdf.AnnotationKind]enums.FPDF_ANNOTATION_SUBTYPE{
	ggpdf.Highlight: enums.FPDF_ANNOT_SUBTYPE_HIGHLIGHT,
	ggpdf.Underline: enums.FPDF_ANNOT_SUBTYPE_UNDERLINE,
	ggpdf.StrikeOut: enums.FPDF_ANNOT_SUBTYPE_STRIKEOUT,
	ggpdf.Squiggly:  enums.FPDF_ANNOT_SUBTYPE_SQUIGGLY,
	ggpdf.Note:      enums.FPDF_ANNOT_SUBTYPE_TEXT,
}

// leftOut are the subtypes ggpdf has elsewhere, or that only serve
// another annotation: links, form fields, and the popups that show a
// markup's text.
func leftOut(s enums.FPDF_ANNOTATION_SUBTYPE) bool {
	switch s {
	case enums.FPDF_ANNOT_SUBTYPE_LINK, enums.FPDF_ANNOT_SUBTYPE_WIDGET, enums.FPDF_ANNOT_SUBTYPE_XFAWIDGET, enums.FPDF_ANNOT_SUBTYPE_POPUP:
		return true
	}
	return false
}

// noteSize is the side of a note's icon, in points, when its Area gives
// none.
const noteSize = 20

func (d *document) Annotations(ctx context.Context, page int) ([]ggpdf.Annotation, error) {
	if err := d.checkPage(page); err != nil {
		return nil, err
	}
	var out []ggpdf.Annotation
	err := d.with(ctx, fmt.Sprintf("page %d", page+1), func(p gopdfium.Pdfium) error {
		m, err := d.toPage(p, page)
		if err != nil {
			return err
		}
		count, err := p.FPDFPage_GetAnnotCount(&requests.FPDFPage_GetAnnotCount{Page: d.page(page)})
		if err != nil {
			return err
		}
		for i := range count.Count {
			err := d.annot(p, page, i, func(h references.FPDF_ANNOTATION) error {
				a, ok, err := read(p, h, m, i)
				if ok {
					out = append(out, a)
				}
				return err
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// annot runs fn on the i-th annotation of a page.
func (d *document) annot(p gopdfium.Pdfium, page, i int, fn func(references.FPDF_ANNOTATION) error) error {
	got, err := p.FPDFPage_GetAnnot(&requests.FPDFPage_GetAnnot{Page: d.page(page), Index: i})
	if err != nil {
		return err
	}
	defer p.FPDFPage_CloseAnnot(&requests.FPDFPage_CloseAnnot{Annotation: got.Annotation})
	return fn(got.Annotation)
}

// read reads the i-th annotation of a page, and reports whether it is
// one ggpdf has here.
func read(p gopdfium.Pdfium, h references.FPDF_ANNOTATION, m ggpdf.Affine, i int) (ggpdf.Annotation, bool, error) {
	sub, err := p.FPDFAnnot_GetSubtype(&requests.FPDFAnnot_GetSubtype{Annotation: h})
	if err != nil || leftOut(sub.Subtype) {
		return ggpdf.Annotation{}, false, err
	}
	a := ggpdf.Annotation{Kind: kinds[sub.Subtype]}
	a.ID = stringValue(p, h, "NM")
	if a.ID == "" {
		a.ID = "#" + strconv.Itoa(i)
	}
	a.Contents = stringValue(p, h, "Contents")
	a.Author = stringValue(p, h, "T")
	rect, err := p.FPDFAnnot_GetRect(&requests.FPDFAnnot_GetRect{Annotation: h})
	if err != nil {
		return ggpdf.Annotation{}, false, err
	}
	r := rect.Rect
	a.Area = m.ApplyRect(float64(r.Left), float64(r.Bottom), float64(r.Right), float64(r.Top))
	if a.Kind.Marks() {
		count, err := p.FPDFAnnot_CountAttachmentPoints(&requests.FPDFAnnot_CountAttachmentPoints{Annotation: h})
		if err != nil {
			return ggpdf.Annotation{}, false, err
		}
		for j := range count.Count {
			q, err := p.FPDFAnnot_GetAttachmentPoints(&requests.FPDFAnnot_GetAttachmentPoints{Annotation: h, Index: j})
			if err != nil {
				return ggpdf.Annotation{}, false, err
			}
			a.Lines = append(a.Lines, fromQuad(m, q.QuadPoints))
		}
	}
	a.Color = colorOf(p, h, a.Kind)
	return a, true, nil
}

// stringValue is the text under key of an annotation's dictionary, and
// empty when it has none.
func stringValue(p gopdfium.Pdfium, h references.FPDF_ANNOTATION, key string) string {
	v, err := p.FPDFAnnot_GetStringValue(&requests.FPDFAnnot_GetStringValue{Annotation: h, Key: key})
	if err != nil {
		return ""
	}
	return v.Value
}

// colorOf is an annotation's colour. PDFium tells it only of an
// annotation with no appearance of its own; one with an appearance, as
// every annotation gets once its page is drawn, is drawn in the colour of
// what the appearance paints.
func colorOf(p gopdfium.Pdfium, h references.FPDF_ANNOTATION, k ggpdf.AnnotationKind) color.NRGBA {
	if c, err := p.FPDFAnnot_GetColor(&requests.FPDFAnnot_GetColor{Annotation: h, ColorType: enums.FPDFANNOT_COLORTYPE_Color}); err == nil {
		return color.NRGBA{uint8(c.R), uint8(c.G), uint8(c.B), uint8(c.A)}
	}
	alpha := uint8(255)
	if ca, err := p.FPDFAnnot_GetNumberValue(&requests.FPDFAnnot_GetNumberValue{Annotation: h, Key: "CA"}); err == nil {
		alpha = uint8(min(max(ca.Value, 0), 1)*255 + 0.5)
	}
	count, err := p.FPDFAnnot_GetObjectCount(&requests.FPDFAnnot_GetObjectCount{Annotation: h})
	if err != nil {
		return color.NRGBA{A: alpha}
	}
	for i := range count.Count {
		obj, err := p.FPDFAnnot_GetObject(&requests.FPDFAnnot_GetObject{Annotation: h, Index: i})
		if err != nil {
			continue
		}
		// A highlight fills its lines; the others stroke a line.
		if k == ggpdf.Highlight || k == ggpdf.Note {
			if c, err := p.FPDFPageObj_GetFillColor(&requests.FPDFPageObj_GetFillColor{PageObject: obj.PageObject}); err == nil {
				return color.NRGBA{uint8(c.FillColor.R), uint8(c.FillColor.G), uint8(c.FillColor.B), alpha}
			}
		}
		if c, err := p.FPDFPageObj_GetStrokeColor(&requests.FPDFPageObj_GetStrokeColor{PageObject: obj.PageObject}); err == nil {
			return color.NRGBA{uint8(c.StrokeColor.R), uint8(c.StrokeColor.G), uint8(c.StrokeColor.B), alpha}
		}
	}
	return color.NRGBA{A: alpha}
}

// fromQuad is the area of page space a quadrilateral of the page's own
// coordinates covers.
func fromQuad(m ggpdf.Affine, q structs.FPDF_FS_QUADPOINTSF) ggpdf.Rect {
	lo := ggpdf.Point{X: math.Inf(1), Y: math.Inf(1)}
	hi := ggpdf.Point{X: math.Inf(-1), Y: math.Inf(-1)}
	for _, c := range [][2]float32{{q.X1, q.Y1}, {q.X2, q.Y2}, {q.X3, q.Y3}, {q.X4, q.Y4}} {
		p := m.Apply(ggpdf.Point{X: float64(c[0]), Y: float64(c[1])})
		lo = ggpdf.Point{X: min(lo.X, p.X), Y: min(lo.Y, p.Y)}
		hi = ggpdf.Point{X: max(hi.X, p.X), Y: max(hi.Y, p.Y)}
	}
	return ggpdf.Rect{Min: lo, Max: hi}
}

// toQuad is the quadrilateral of a page's own coordinates, through inv
// from page space, that covers a line of text r: its top left, top
// right, bottom left and bottom right as the line reads.
func toQuad(inv ggpdf.Affine, r ggpdf.Rect) structs.FPDF_FS_QUADPOINTSF {
	tl, tr := inv.Apply(r.Min), inv.Apply(ggpdf.Point{X: r.Max.X, Y: r.Min.Y})
	bl, br := inv.Apply(ggpdf.Point{X: r.Min.X, Y: r.Max.Y}), inv.Apply(r.Max)
	return structs.FPDF_FS_QUADPOINTSF{
		X1: float32(tl.X), Y1: float32(tl.Y), X2: float32(tr.X), Y2: float32(tr.Y),
		X3: float32(bl.X), Y3: float32(bl.Y), X4: float32(br.X), Y4: float32(br.Y),
	}
}

// toRect is the rectangle of a page's own coordinates, through inv from
// page space, that covers r.
func toRect(inv ggpdf.Affine, r ggpdf.Rect) structs.FPDF_FS_RECTF {
	b := inv.ApplyRect(r.Min.X, r.Min.Y, r.Max.X, r.Max.Y)
	return structs.FPDF_FS_RECTF{Left: float32(b.Min.X), Top: float32(b.Max.Y), Right: float32(b.Max.X), Bottom: float32(b.Min.Y)}
}

// newID is a name for an annotation that no other has.
func newID() string {
	var b [12]byte
	rand.Read(b[:])
	return "ggpdf-" + hex.EncodeToString(b[:])
}

// pdfDate is t as a PDF writes a date.
func pdfDate(t time.Time) string { return t.UTC().Format("D:20060102150405Z") }

func (d *document) AddAnnotation(ctx context.Context, page int, a ggpdf.Annotation) (ggpdf.Annotation, error) {
	if err := d.checkPage(page); err != nil {
		return a, err
	}
	sub, ok := subtypes[a.Kind]
	if !ok {
		return a, errors.New("ggpdf/pdfium: cannot add an annotation of a kind ggpdf does not tell apart")
	}
	switch {
	case a.Kind.Marks():
		if len(a.Lines) == 0 {
			return a, errors.New("ggpdf/pdfium: an annotation that marks text needs Lines")
		}
		a.Area = a.Lines[0]
		for _, l := range a.Lines[1:] {
			a.Area = a.Area.Union(l)
		}
	case a.Area.Empty():
		a.Area = ggpdf.R(a.Area.Min.X, a.Area.Min.Y, a.Area.Min.X+noteSize, a.Area.Min.Y+noteSize)
	}
	if a.ID == "" {
		a.ID = newID()
	}
	err := d.with(ctx, fmt.Sprintf("page %d", page+1), func(p gopdfium.Pdfium) error {
		m, err := d.toPage(p, page)
		if err != nil {
			return err
		}
		inv := m.Invert()
		created, err := p.FPDFPage_CreateAnnot(&requests.FPDFPage_CreateAnnot{Page: d.page(page), Subtype: sub})
		if err != nil {
			return err
		}
		h := created.Annotation
		defer p.FPDFPage_CloseAnnot(&requests.FPDFPage_CloseAnnot{Annotation: h})
		if err := fill(p, h, inv, a); err != nil {
			// Not left half made.
			if at, ierr := p.FPDFPage_GetAnnotIndex(&requests.FPDFPage_GetAnnotIndex{Page: d.page(page), Annotation: h}); ierr == nil {
				p.FPDFPage_RemoveAnnot(&requests.FPDFPage_RemoveAnnot{Page: d.page(page), Index: at.Index})
			}
			return err
		}
		d.touch(page)
		return nil
	})
	return a, err
}

// fill gives an annotation just made what a says of it.
func fill(p gopdfium.Pdfium, h references.FPDF_ANNOTATION, inv ggpdf.Affine, a ggpdf.Annotation) error {
	for _, l := range a.Lines {
		if _, err := p.FPDFAnnot_AppendAttachmentPoints(&requests.FPDFAnnot_AppendAttachmentPoints{Annotation: h, AttachmentPoints: toQuad(inv, l)}); err != nil {
			return err
		}
	}
	if _, err := p.FPDFAnnot_SetRect(&requests.FPDFAnnot_SetRect{Annotation: h, Rect: toRect(inv, a.Area)}); err != nil {
		return err
	}
	if _, err := p.FPDFAnnot_SetFlags(&requests.FPDFAnnot_SetFlags{Annotation: h, Flags: enums.FPDF_ANNOT_FLAG_PRINT}); err != nil {
		return err
	}
	if err := setString(p, h, "NM", a.ID); err != nil {
		return err
	}
	return write(p, h, a, true)
}

// write gives an annotation the Contents and Author of a, and its Color
// too if colour, and marks it changed now.
func write(p gopdfium.Pdfium, h references.FPDF_ANNOTATION, a ggpdf.Annotation, colour bool) error {
	c := a.Color
	if colour {
		if _, err := p.FPDFAnnot_SetColor(&requests.FPDFAnnot_SetColor{Annotation: h, ColorType: enums.FPDFANNOT_COLORTYPE_Color, R: uint(c.R), G: uint(c.G), B: uint(c.B), A: uint(c.A)}); err != nil {
			return err
		}
	}
	for _, kv := range [][2]string{{"Contents", a.Contents}, {"T", a.Author}, {"M", pdfDate(time.Now())}} {
		// An empty text is left out, unless it clears one already there.
		if kv[1] == "" {
			if has, err := p.FPDFAnnot_HasKey(&requests.FPDFAnnot_HasKey{Annotation: h, Key: kv[0]}); err != nil || !has.HasKey {
				continue
			}
		}
		if err := setString(p, h, kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

func setString(p gopdfium.Pdfium, h references.FPDF_ANNOTATION, key, value string) error {
	_, err := p.FPDFAnnot_SetStringValue(&requests.FPDFAnnot_SetStringValue{Annotation: h, Key: key, Value: value})
	return err
}

func (d *document) UpdateAnnotation(ctx context.Context, page int, a ggpdf.Annotation) error {
	if err := d.checkPage(page); err != nil {
		return err
	}
	return d.with(ctx, fmt.Sprintf("page %d", page+1), func(p gopdfium.Pdfium) error {
		i, err := d.find(p, page, a.ID)
		if err != nil {
			return err
		}
		return d.annot(p, page, i, func(h references.FPDF_ANNOTATION) error {
			// The appearance is drawn in the old colour, and PDFium takes
			// a colour only for an annotation without one: it draws a new
			// one the next time the page is drawn. It draws none for an
			// annotation of a kind ggpdf does not tell apart, a stamp say,
			// which keeps the one it has.
			sub, err := p.FPDFAnnot_GetSubtype(&requests.FPDFAnnot_GetSubtype{Annotation: h})
			if err != nil {
				return err
			}
			if _, known := kinds[sub.Subtype]; !known {
				d.touch(page)
				return write(p, h, a, false)
			}
			if _, err := p.FPDFAnnot_SetAP(&requests.FPDFAnnot_SetAP{Annotation: h, AppearanceMode: enums.FPDF_ANNOT_APPEARANCEMODE_NORMAL}); err != nil {
				return err
			}
			d.touch(page)
			return write(p, h, a, true)
		})
	})
}

func (d *document) RemoveAnnotation(ctx context.Context, page int, id string) error {
	if err := d.checkPage(page); err != nil {
		return err
	}
	return d.with(ctx, fmt.Sprintf("page %d", page+1), func(p gopdfium.Pdfium) error {
		i, err := d.find(p, page, id)
		if err != nil {
			return err
		}
		// The popup that shows a markup's text goes with it.
		popup := -1
		err = d.annot(p, page, i, func(h references.FPDF_ANNOTATION) error {
			linked, err := p.FPDFAnnot_GetLinkedAnnot(&requests.FPDFAnnot_GetLinkedAnnot{Annotation: h, Key: "Popup"})
			if err != nil {
				return nil
			}
			defer p.FPDFPage_CloseAnnot(&requests.FPDFPage_CloseAnnot{Annotation: linked.LinkedAnnotation})
			if at, err := p.FPDFPage_GetAnnotIndex(&requests.FPDFPage_GetAnnotIndex{Page: d.page(page), Annotation: linked.LinkedAnnotation}); err == nil {
				popup = at.Index
			}
			return nil
		})
		if err != nil {
			return err
		}
		// The later goes first, so that the earlier keeps its index.
		for _, j := range []int{max(i, popup), min(i, popup)} {
			if j < 0 {
				continue
			}
			if _, err := p.FPDFPage_RemoveAnnot(&requests.FPDFPage_RemoveAnnot{Page: d.page(page), Index: j}); err != nil {
				return err
			}
		}
		return nil
	})
}

// find is the index on a page of the annotation with the ID.
func (d *document) find(p gopdfium.Pdfium, page int, id string) (int, error) {
	count, err := p.FPDFPage_GetAnnotCount(&requests.FPDFPage_GetAnnotCount{Page: d.page(page)})
	if err != nil {
		return 0, err
	}
	if at, ok := strings.CutPrefix(id, "#"); ok {
		if i, err := strconv.Atoi(at); err == nil && i >= 0 && i < count.Count {
			var name string
			d.annot(p, page, i, func(h references.FPDF_ANNOTATION) error {
				name = stringValue(p, h, "NM")
				return nil
			})
			if name == "" {
				return i, nil
			}
		}
	}
	for i := range count.Count {
		var name string
		d.annot(p, page, i, func(h references.FPDF_ANNOTATION) error {
			name = stringValue(p, h, "NM")
			return nil
		})
		if name != "" && name == id {
			return i, nil
		}
	}
	return 0, fmt.Errorf("no annotation %q on the page", id)
}

func (d *document) Save(ctx context.Context, w io.Writer) error {
	return d.with(ctx, "save", func(p gopdfium.Pdfium) error {
		// PDFium draws an appearance for an annotation without one as it
		// draws its page, and the file keeps it: a reader that draws
		// none of its own shows the annotation as it is shown here.
		for page := range d.changed {
			out, err := p.RenderPageInPixels(&requests.RenderPageInPixels{Page: d.page(page), Width: 1, Height: 1, RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT})
			if err != nil {
				return err
			}
			out.Cleanup()
		}
		var saved bytes.Buffer
		if _, err := p.FPDF_SaveAsCopy(&requests.FPDF_SaveAsCopy{Flags: requests.SaveFlagIncremental, Document: d.handle, FileWriter: &saved}); err != nil {
			return err
		}
		original := make([]byte, d.size)
		if _, err := d.reader.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if _, err := io.ReadFull(d.reader, original); err != nil {
			return err
		}
		if _, err := w.Write(trim(original, saved.Bytes())); err != nil {
			return err
		}
		clear(d.changed)
		return nil
	})
}

// touch marks a page as one whose annotations changed. The engine's lock
// is held.
func (d *document) touch(page int) {
	if d.changed == nil {
		d.changed = map[int]bool{}
	}
	d.changed[page] = true
}
