//go:build (linux || darwin || windows) && !android && !ios && (amd64 || arm64)

package native

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// lib is the part of PDFium's C API that is called here.
type lib struct {
	FPDF_InitLibrary         func()
	FPDF_GetLastError        func() ulong
	FPDF_LoadCustomDocument  func(access *fileAccess, password *byte) uintptr
	FPDF_CloseDocument       func(doc uintptr)
	FPDF_GetPageCount        func(doc uintptr) int32
	FPDF_LoadPage            func(doc uintptr, index int32) uintptr
	FPDF_ClosePage           func(page uintptr)
	FPDF_GetPageWidth        func(page uintptr) float64
	FPDF_GetPageHeight       func(page uintptr) float64
	FPDF_PageToDevice        func(page uintptr, startX, startY, sizeX, sizeY, rotate int32, pageX, pageY float64, deviceX, deviceY *int32) int32
	FPDF_RenderPageBitmap    func(bitmap, page uintptr, startX, startY, sizeX, sizeY, rotate, flags int32)
	FPDFPage_HasTransparency func(page uintptr) int32
	FPDF_SaveAsCopy          func(doc uintptr, write *fileWrite, flags ulong) int32

	FPDFBitmap_CreateEx func(width, height, format int32, buffer unsafe.Pointer, stride int32) uintptr
	FPDFBitmap_FillRect func(bitmap uintptr, left, top, width, height int32, color ulong) int32
	FPDFBitmap_Destroy  func(bitmap uintptr)

	FPDFText_LoadPage   func(page uintptr) uintptr
	FPDFText_ClosePage  func(text uintptr)
	FPDFText_CountChars func(text uintptr) int32
	FPDFText_GetUnicode func(text uintptr, index int32) uint32
	FPDFText_GetCharBox func(text uintptr, index int32, left, right, bottom, top *float64) int32

	FPDFLink_Enumerate         func(page uintptr, startPos *int32, link *uintptr) int32
	FPDFLink_GetAnnotRect      func(link uintptr, rect *rectF) int32
	FPDFLink_GetDest           func(doc, link uintptr) uintptr
	FPDFLink_GetAction         func(link uintptr) uintptr
	FPDFAction_GetType         func(action uintptr) ulong
	FPDFAction_GetDest         func(doc, action uintptr) uintptr
	FPDFAction_GetURIPath      func(doc, action uintptr, buffer unsafe.Pointer, length ulong) ulong
	FPDFDest_GetDestPageIndex  func(doc, dest uintptr) int32
	FPDFDest_GetLocationInPage func(dest uintptr, hasX, hasY, hasZoom *int32, x, y, zoom *float32) int32

	FPDFBookmark_GetFirstChild  func(doc, bookmark uintptr) uintptr
	FPDFBookmark_GetNextSibling func(doc, bookmark uintptr) uintptr
	FPDFBookmark_GetTitle       func(bookmark uintptr, buffer unsafe.Pointer, length ulong) ulong
	FPDFBookmark_GetDest        func(doc, bookmark uintptr) uintptr
	FPDFBookmark_GetAction      func(bookmark uintptr) uintptr

	FPDFPage_GetAnnotCount           func(page uintptr) int32
	FPDFPage_GetAnnot                func(page uintptr, index int32) uintptr
	FPDFPage_GetAnnotIndex           func(page, annot uintptr) int32
	FPDFPage_CreateAnnot             func(page uintptr, subtype int32) uintptr
	FPDFPage_RemoveAnnot             func(page uintptr, index int32) int32
	FPDFPage_CloseAnnot              func(annot uintptr)
	FPDFAnnot_GetSubtype             func(annot uintptr) int32
	FPDFAnnot_GetRect                func(annot uintptr, rect *rectF) int32
	FPDFAnnot_SetRect                func(annot uintptr, rect *rectF) int32
	FPDFAnnot_SetFlags               func(annot uintptr, flags int32) int32
	FPDFAnnot_GetColor               func(annot uintptr, kind int32, r, g, b, a *uint32) int32
	FPDFAnnot_SetColor               func(annot uintptr, kind int32, r, g, b, a uint32) int32
	FPDFAnnot_HasKey                 func(annot uintptr, key *byte) int32
	FPDFAnnot_GetStringValue         func(annot uintptr, key *byte, buffer unsafe.Pointer, length ulong) ulong
	FPDFAnnot_SetStringValue         func(annot uintptr, key *byte, value *uint16) int32
	FPDFAnnot_GetNumberValue         func(annot uintptr, key *byte, value *float32) int32
	FPDFAnnot_SetAP                  func(annot uintptr, mode int32, value *uint16) int32
	FPDFAnnot_GetLinkedAnnot         func(annot uintptr, key *byte) uintptr
	FPDFAnnot_CountAttachmentPoints  func(annot uintptr) uintptr
	FPDFAnnot_GetAttachmentPoints    func(annot uintptr, index uintptr, quad *quadF) int32
	FPDFAnnot_AppendAttachmentPoints func(annot uintptr, quad *quadF) int32
	FPDFAnnot_GetObjectCount         func(annot uintptr) int32
	FPDFAnnot_GetObject              func(annot uintptr, index int32) uintptr
	FPDFPageObj_GetFillColor         func(object uintptr, r, g, b, a *uint32) int32
	FPDFPageObj_GetStrokeColor       func(object uintptr, r, g, b, a *uint32) int32
}

// rectF is FS_RECTF.
type rectF struct{ Left, Top, Right, Bottom float32 }

// quadF is FS_QUADPOINTSF.
type quadF struct{ X1, Y1, X2, Y2, X3, Y3, X4, Y4 float32 }

// fileAccess is FPDF_FILEACCESS.
type fileAccess struct {
	fileLen  ulong
	getBlock uintptr
	param    uintptr
}

// fileWrite is FPDF_FILEWRITE.
type fileWrite struct {
	version    int32
	writeBlock uintptr
}

var (
	// mu is held for every call into the library, which is not safe for
	// concurrent use, and guards what the calls share.
	mu sync.Mutex
	// pdfium is the library loaded, from loadedFrom. A process has one:
	// PDFium keeps its state in globals and cannot be stopped and started
	// again safely, so once started it stays.
	pdfium     *lib
	loadedFrom string
)

// load loads and starts the library at path, or returns the one already
// started from it. mu is held.
func load(path string) (*lib, error) {
	// The same file, however it is named.
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			path = real
		}
	}
	if pdfium != nil {
		if path != loadedFrom {
			return nil, fmt.Errorf("PDFium is loaded from %s already", loadedFrom)
		}
		return pdfium, nil
	}
	handle, err := dlopen(path)
	if err != nil {
		return nil, err
	}
	l := &lib{}
	if err := bind(handle, l); err != nil {
		dlclose(handle)
		return nil, err
	}
	l.FPDF_InitLibrary()
	pdfium, loadedFrom = l, path
	return l, nil
}

// bind binds every function of l to the symbol of its name.
func bind(handle uintptr, l *lib) error {
	var errs []error
	fns := []struct {
		fn   any
		name string
	}{
		{&l.FPDF_InitLibrary, "FPDF_InitLibrary"},
		{&l.FPDF_GetLastError, "FPDF_GetLastError"},
		{&l.FPDF_LoadCustomDocument, "FPDF_LoadCustomDocument"},
		{&l.FPDF_CloseDocument, "FPDF_CloseDocument"},
		{&l.FPDF_GetPageCount, "FPDF_GetPageCount"},
		{&l.FPDF_LoadPage, "FPDF_LoadPage"},
		{&l.FPDF_ClosePage, "FPDF_ClosePage"},
		{&l.FPDF_GetPageWidth, "FPDF_GetPageWidth"},
		{&l.FPDF_GetPageHeight, "FPDF_GetPageHeight"},
		{&l.FPDF_PageToDevice, "FPDF_PageToDevice"},
		{&l.FPDF_RenderPageBitmap, "FPDF_RenderPageBitmap"},
		{&l.FPDFPage_HasTransparency, "FPDFPage_HasTransparency"},
		{&l.FPDF_SaveAsCopy, "FPDF_SaveAsCopy"},
		{&l.FPDFBitmap_CreateEx, "FPDFBitmap_CreateEx"},
		{&l.FPDFBitmap_FillRect, "FPDFBitmap_FillRect"},
		{&l.FPDFBitmap_Destroy, "FPDFBitmap_Destroy"},
		{&l.FPDFText_LoadPage, "FPDFText_LoadPage"},
		{&l.FPDFText_ClosePage, "FPDFText_ClosePage"},
		{&l.FPDFText_CountChars, "FPDFText_CountChars"},
		{&l.FPDFText_GetUnicode, "FPDFText_GetUnicode"},
		{&l.FPDFText_GetCharBox, "FPDFText_GetCharBox"},
		{&l.FPDFLink_Enumerate, "FPDFLink_Enumerate"},
		{&l.FPDFLink_GetAnnotRect, "FPDFLink_GetAnnotRect"},
		{&l.FPDFLink_GetDest, "FPDFLink_GetDest"},
		{&l.FPDFLink_GetAction, "FPDFLink_GetAction"},
		{&l.FPDFAction_GetType, "FPDFAction_GetType"},
		{&l.FPDFAction_GetDest, "FPDFAction_GetDest"},
		{&l.FPDFAction_GetURIPath, "FPDFAction_GetURIPath"},
		{&l.FPDFDest_GetDestPageIndex, "FPDFDest_GetDestPageIndex"},
		{&l.FPDFDest_GetLocationInPage, "FPDFDest_GetLocationInPage"},
		{&l.FPDFBookmark_GetFirstChild, "FPDFBookmark_GetFirstChild"},
		{&l.FPDFBookmark_GetNextSibling, "FPDFBookmark_GetNextSibling"},
		{&l.FPDFBookmark_GetTitle, "FPDFBookmark_GetTitle"},
		{&l.FPDFBookmark_GetDest, "FPDFBookmark_GetDest"},
		{&l.FPDFBookmark_GetAction, "FPDFBookmark_GetAction"},
		{&l.FPDFPage_GetAnnotCount, "FPDFPage_GetAnnotCount"},
		{&l.FPDFPage_GetAnnot, "FPDFPage_GetAnnot"},
		{&l.FPDFPage_GetAnnotIndex, "FPDFPage_GetAnnotIndex"},
		{&l.FPDFPage_CreateAnnot, "FPDFPage_CreateAnnot"},
		{&l.FPDFPage_RemoveAnnot, "FPDFPage_RemoveAnnot"},
		{&l.FPDFPage_CloseAnnot, "FPDFPage_CloseAnnot"},
		{&l.FPDFAnnot_GetSubtype, "FPDFAnnot_GetSubtype"},
		{&l.FPDFAnnot_GetRect, "FPDFAnnot_GetRect"},
		{&l.FPDFAnnot_SetRect, "FPDFAnnot_SetRect"},
		{&l.FPDFAnnot_SetFlags, "FPDFAnnot_SetFlags"},
		{&l.FPDFAnnot_GetColor, "FPDFAnnot_GetColor"},
		{&l.FPDFAnnot_SetColor, "FPDFAnnot_SetColor"},
		{&l.FPDFAnnot_HasKey, "FPDFAnnot_HasKey"},
		{&l.FPDFAnnot_GetStringValue, "FPDFAnnot_GetStringValue"},
		{&l.FPDFAnnot_SetStringValue, "FPDFAnnot_SetStringValue"},
		{&l.FPDFAnnot_GetNumberValue, "FPDFAnnot_GetNumberValue"},
		{&l.FPDFAnnot_SetAP, "FPDFAnnot_SetAP"},
		{&l.FPDFAnnot_GetLinkedAnnot, "FPDFAnnot_GetLinkedAnnot"},
		{&l.FPDFAnnot_CountAttachmentPoints, "FPDFAnnot_CountAttachmentPoints"},
		{&l.FPDFAnnot_GetAttachmentPoints, "FPDFAnnot_GetAttachmentPoints"},
		{&l.FPDFAnnot_AppendAttachmentPoints, "FPDFAnnot_AppendAttachmentPoints"},
		{&l.FPDFAnnot_GetObjectCount, "FPDFAnnot_GetObjectCount"},
		{&l.FPDFAnnot_GetObject, "FPDFAnnot_GetObject"},
		{&l.FPDFPageObj_GetFillColor, "FPDFPageObj_GetFillColor"},
		{&l.FPDFPageObj_GetStrokeColor, "FPDFPageObj_GetStrokeColor"},
	}
	for _, f := range fns {
		addr, err := dlsym(handle, f.name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		purego.RegisterFunc(f.fn, addr)
	}
	return errors.Join(errs...)
}
