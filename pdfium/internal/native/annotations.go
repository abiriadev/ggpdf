//go:build (linux || darwin || windows) && !android && !ios && (amd64 || arm64)

package native

import (
	"errors"
	"unsafe"

	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
	"github.com/klippa-app/go-pdfium/structs"
)

// key is a dictionary key as PDFium takes one, with a NUL after it.
func key(k string) *byte {
	b := append([]byte(k), 0)
	return &b[0]
}

func (in *Instance) FPDFPage_GetAnnotCount(r *requests.FPDFPage_GetAnnotCount) (*responses.FPDFPage_GetAnnotCount, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	page, err := in.page(r.Page)
	if err != nil {
		return nil, err
	}
	return &responses.FPDFPage_GetAnnotCount{Count: int(in.l.FPDFPage_GetAnnotCount(page))}, nil
}

func (in *Instance) FPDFPage_GetAnnot(r *requests.FPDFPage_GetAnnot) (*responses.FPDFPage_GetAnnot, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	page, err := in.page(r.Page)
	if err != nil {
		return nil, err
	}
	a := in.l.FPDFPage_GetAnnot(page, int32(r.Index))
	if a == 0 {
		return nil, errors.New("could not get annotation")
	}
	return &responses.FPDFPage_GetAnnot{Annotation: ref[references.FPDF_ANNOTATION](a)}, nil
}

func (in *Instance) FPDFPage_GetAnnotIndex(r *requests.FPDFPage_GetAnnotIndex) (*responses.FPDFPage_GetAnnotIndex, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	page, err := in.page(r.Page)
	if err != nil {
		return nil, err
	}
	a, err := handle(r.Annotation)
	if err != nil {
		return nil, err
	}
	i := in.l.FPDFPage_GetAnnotIndex(page, a)
	if i < 0 {
		return nil, errors.New("could not get annotation index")
	}
	return &responses.FPDFPage_GetAnnotIndex{Index: int(i)}, nil
}

func (in *Instance) FPDFPage_CreateAnnot(r *requests.FPDFPage_CreateAnnot) (*responses.FPDFPage_CreateAnnot, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	page, err := in.page(r.Page)
	if err != nil {
		return nil, err
	}
	a := in.l.FPDFPage_CreateAnnot(page, int32(r.Subtype))
	if a == 0 {
		return nil, errors.New("could not create annotation")
	}
	return &responses.FPDFPage_CreateAnnot{Annotation: ref[references.FPDF_ANNOTATION](a)}, nil
}

func (in *Instance) FPDFPage_RemoveAnnot(r *requests.FPDFPage_RemoveAnnot) (*responses.FPDFPage_RemoveAnnot, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	page, err := in.page(r.Page)
	if err != nil {
		return nil, err
	}
	if in.l.FPDFPage_RemoveAnnot(page, int32(r.Index)) == 0 {
		return nil, errors.New("could not remove annotation")
	}
	return &responses.FPDFPage_RemoveAnnot{}, nil
}

func (in *Instance) FPDFPage_CloseAnnot(r *requests.FPDFPage_CloseAnnot) (*responses.FPDFPage_CloseAnnot, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	a, err := handle(r.Annotation)
	if err != nil {
		return nil, err
	}
	in.l.FPDFPage_CloseAnnot(a)
	return &responses.FPDFPage_CloseAnnot{}, nil
}

// annot is the annotation of a request, with the library taken: the
// caller leaves it.
func (in *Instance) annot(r references.FPDF_ANNOTATION) (uintptr, error) {
	if err := in.enter(); err != nil {
		return 0, err
	}
	a, err := handle(r)
	if err != nil {
		in.leave()
		return 0, err
	}
	return a, nil
}

func (in *Instance) FPDFAnnot_GetSubtype(r *requests.FPDFAnnot_GetSubtype) (*responses.FPDFAnnot_GetSubtype, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	return &responses.FPDFAnnot_GetSubtype{Subtype: enums.FPDF_ANNOTATION_SUBTYPE(in.l.FPDFAnnot_GetSubtype(a))}, nil
}

func (in *Instance) FPDFAnnot_GetRect(r *requests.FPDFAnnot_GetRect) (*responses.FPDFAnnot_GetRect, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	var rect rectF
	if in.l.FPDFAnnot_GetRect(a, &rect) == 0 {
		return nil, errors.New("could not get rect")
	}
	return &responses.FPDFAnnot_GetRect{Rect: structs.FPDF_FS_RECTF{Left: rect.Left, Top: rect.Top, Right: rect.Right, Bottom: rect.Bottom}}, nil
}

func (in *Instance) FPDFAnnot_SetRect(r *requests.FPDFAnnot_SetRect) (*responses.FPDFAnnot_SetRect, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	rect := rectF{Left: r.Rect.Left, Top: r.Rect.Top, Right: r.Rect.Right, Bottom: r.Rect.Bottom}
	if in.l.FPDFAnnot_SetRect(a, &rect) == 0 {
		return nil, errors.New("could not set rect")
	}
	return &responses.FPDFAnnot_SetRect{}, nil
}

func (in *Instance) FPDFAnnot_SetFlags(r *requests.FPDFAnnot_SetFlags) (*responses.FPDFAnnot_SetFlags, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	if in.l.FPDFAnnot_SetFlags(a, int32(r.Flags)) == 0 {
		return nil, errors.New("could not set flags")
	}
	return &responses.FPDFAnnot_SetFlags{}, nil
}

func (in *Instance) FPDFAnnot_GetColor(r *requests.FPDFAnnot_GetColor) (*responses.FPDFAnnot_GetColor, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	var cr, cg, cb, ca uint32
	if in.l.FPDFAnnot_GetColor(a, int32(r.ColorType), &cr, &cg, &cb, &ca) == 0 {
		return nil, errors.New("could not get annotation color")
	}
	return &responses.FPDFAnnot_GetColor{R: uint(cr), G: uint(cg), B: uint(cb), A: uint(ca)}, nil
}

func (in *Instance) FPDFAnnot_SetColor(r *requests.FPDFAnnot_SetColor) (*responses.FPDFAnnot_SetColor, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	if in.l.FPDFAnnot_SetColor(a, int32(r.ColorType), uint32(r.R), uint32(r.G), uint32(r.B), uint32(r.A)) == 0 {
		return nil, errors.New("could not set annotation color")
	}
	return &responses.FPDFAnnot_SetColor{}, nil
}

func (in *Instance) FPDFAnnot_HasKey(r *requests.FPDFAnnot_HasKey) (*responses.FPDFAnnot_HasKey, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	return &responses.FPDFAnnot_HasKey{HasKey: in.l.FPDFAnnot_HasKey(a, key(r.Key)) != 0}, nil
}

func (in *Instance) FPDFAnnot_GetStringValue(r *requests.FPDFAnnot_GetStringValue) (*responses.FPDFAnnot_GetStringValue, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	k := key(r.Key)
	n := in.l.FPDFAnnot_GetStringValue(a, k, nil, 0)
	if n == 0 {
		return nil, errors.New("could not get string value")
	}
	buf := make([]uint16, (n+1)/2)
	in.l.FPDFAnnot_GetStringValue(a, k, unsafe.Pointer(&buf[0]), ulong(len(buf)*2))
	return &responses.FPDFAnnot_GetStringValue{Value: fromUTF16(buf)}, nil
}

func (in *Instance) FPDFAnnot_SetStringValue(r *requests.FPDFAnnot_SetStringValue) (*responses.FPDFAnnot_SetStringValue, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	v := toUTF16(r.Value)
	if in.l.FPDFAnnot_SetStringValue(a, key(r.Key), &v[0]) == 0 {
		return nil, errors.New("could not set string value")
	}
	return &responses.FPDFAnnot_SetStringValue{}, nil
}

func (in *Instance) FPDFAnnot_GetNumberValue(r *requests.FPDFAnnot_GetNumberValue) (*responses.FPDFAnnot_GetNumberValue, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	var v float32
	if in.l.FPDFAnnot_GetNumberValue(a, key(r.Key), &v) == 0 {
		return nil, errors.New("could not get number value")
	}
	return &responses.FPDFAnnot_GetNumberValue{Value: v}, nil
}

func (in *Instance) FPDFAnnot_SetAP(r *requests.FPDFAnnot_SetAP) (*responses.FPDFAnnot_SetAP, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	// No value takes the appearance away.
	var v *uint16
	if r.Value != nil {
		v = &toUTF16(*r.Value)[0]
	}
	if in.l.FPDFAnnot_SetAP(a, int32(r.AppearanceMode), v) == 0 {
		return nil, errors.New("could not set appearance mode")
	}
	return &responses.FPDFAnnot_SetAP{}, nil
}

func (in *Instance) FPDFAnnot_GetLinkedAnnot(r *requests.FPDFAnnot_GetLinkedAnnot) (*responses.FPDFAnnot_GetLinkedAnnot, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	linked := in.l.FPDFAnnot_GetLinkedAnnot(a, key(r.Key))
	if linked == 0 {
		return nil, errors.New("could not get linked annotation")
	}
	return &responses.FPDFAnnot_GetLinkedAnnot{LinkedAnnotation: ref[references.FPDF_ANNOTATION](linked)}, nil
}

func (in *Instance) FPDFAnnot_CountAttachmentPoints(r *requests.FPDFAnnot_CountAttachmentPoints) (*responses.FPDFAnnot_CountAttachmentPoints, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	return &responses.FPDFAnnot_CountAttachmentPoints{Count: uint64(in.l.FPDFAnnot_CountAttachmentPoints(a))}, nil
}

func (in *Instance) FPDFAnnot_GetAttachmentPoints(r *requests.FPDFAnnot_GetAttachmentPoints) (*responses.FPDFAnnot_GetAttachmentPoints, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	var q quadF
	if in.l.FPDFAnnot_GetAttachmentPoints(a, uintptr(r.Index), &q) == 0 {
		return nil, errors.New("could not get attachment points")
	}
	return &responses.FPDFAnnot_GetAttachmentPoints{QuadPoints: structs.FPDF_FS_QUADPOINTSF{X1: q.X1, Y1: q.Y1, X2: q.X2, Y2: q.Y2, X3: q.X3, Y3: q.Y3, X4: q.X4, Y4: q.Y4}}, nil
}

func (in *Instance) FPDFAnnot_AppendAttachmentPoints(r *requests.FPDFAnnot_AppendAttachmentPoints) (*responses.FPDFAnnot_AppendAttachmentPoints, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	p := r.AttachmentPoints
	q := quadF{X1: p.X1, Y1: p.Y1, X2: p.X2, Y2: p.Y2, X3: p.X3, Y3: p.Y3, X4: p.X4, Y4: p.Y4}
	if in.l.FPDFAnnot_AppendAttachmentPoints(a, &q) == 0 {
		return nil, errors.New("could not append attachment points")
	}
	return &responses.FPDFAnnot_AppendAttachmentPoints{}, nil
}

func (in *Instance) FPDFAnnot_GetObjectCount(r *requests.FPDFAnnot_GetObjectCount) (*responses.FPDFAnnot_GetObjectCount, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	return &responses.FPDFAnnot_GetObjectCount{Count: int(in.l.FPDFAnnot_GetObjectCount(a))}, nil
}

func (in *Instance) FPDFAnnot_GetObject(r *requests.FPDFAnnot_GetObject) (*responses.FPDFAnnot_GetObject, error) {
	a, err := in.annot(r.Annotation)
	if err != nil {
		return nil, err
	}
	defer in.leave()
	o := in.l.FPDFAnnot_GetObject(a, int32(r.Index))
	if o == 0 {
		return nil, errors.New("could not get object")
	}
	return &responses.FPDFAnnot_GetObject{PageObject: ref[references.FPDF_PAGEOBJECT](o)}, nil
}

func (in *Instance) FPDFPageObj_GetFillColor(r *requests.FPDFPageObj_GetFillColor) (*responses.FPDFPageObj_GetFillColor, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	o, err := handle(r.PageObject)
	if err != nil {
		return nil, err
	}
	var cr, cg, cb, ca uint32
	if in.l.FPDFPageObj_GetFillColor(o, &cr, &cg, &cb, &ca) == 0 {
		return nil, errors.New("could not get page object fill color")
	}
	return &responses.FPDFPageObj_GetFillColor{FillColor: structs.FPDF_COLOR{R: uint(cr), G: uint(cg), B: uint(cb), A: uint(ca)}}, nil
}

func (in *Instance) FPDFPageObj_GetStrokeColor(r *requests.FPDFPageObj_GetStrokeColor) (*responses.FPDFPageObj_GetStrokeColor, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	o, err := handle(r.PageObject)
	if err != nil {
		return nil, err
	}
	var cr, cg, cb, ca uint32
	if in.l.FPDFPageObj_GetStrokeColor(o, &cr, &cg, &cb, &ca) == 0 {
		return nil, errors.New("could not get page object stroke color")
	}
	return &responses.FPDFPageObj_GetStrokeColor{StrokeColor: structs.FPDF_COLOR{R: uint(cr), G: uint(cg), B: uint(cb), A: uint(ca)}}, nil
}
