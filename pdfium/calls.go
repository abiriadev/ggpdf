package pdfium

import (
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
)

// calls are the calls into PDFium this package makes, in go-pdfium's
// terms. go-pdfium's WebAssembly instance makes them, and so does the
// native library, so that what is built on them is written once.
type calls interface {
	FPDFAnnot_AppendAttachmentPoints(*requests.FPDFAnnot_AppendAttachmentPoints) (*responses.FPDFAnnot_AppendAttachmentPoints, error)
	FPDFAnnot_CountAttachmentPoints(*requests.FPDFAnnot_CountAttachmentPoints) (*responses.FPDFAnnot_CountAttachmentPoints, error)
	FPDFAnnot_GetAttachmentPoints(*requests.FPDFAnnot_GetAttachmentPoints) (*responses.FPDFAnnot_GetAttachmentPoints, error)
	FPDFAnnot_GetColor(*requests.FPDFAnnot_GetColor) (*responses.FPDFAnnot_GetColor, error)
	FPDFAnnot_GetLinkedAnnot(*requests.FPDFAnnot_GetLinkedAnnot) (*responses.FPDFAnnot_GetLinkedAnnot, error)
	FPDFAnnot_GetNumberValue(*requests.FPDFAnnot_GetNumberValue) (*responses.FPDFAnnot_GetNumberValue, error)
	FPDFAnnot_GetObject(*requests.FPDFAnnot_GetObject) (*responses.FPDFAnnot_GetObject, error)
	FPDFAnnot_GetObjectCount(*requests.FPDFAnnot_GetObjectCount) (*responses.FPDFAnnot_GetObjectCount, error)
	FPDFAnnot_GetRect(*requests.FPDFAnnot_GetRect) (*responses.FPDFAnnot_GetRect, error)
	FPDFAnnot_GetStringValue(*requests.FPDFAnnot_GetStringValue) (*responses.FPDFAnnot_GetStringValue, error)
	FPDFAnnot_GetSubtype(*requests.FPDFAnnot_GetSubtype) (*responses.FPDFAnnot_GetSubtype, error)
	FPDFAnnot_HasKey(*requests.FPDFAnnot_HasKey) (*responses.FPDFAnnot_HasKey, error)
	FPDFAnnot_SetAP(*requests.FPDFAnnot_SetAP) (*responses.FPDFAnnot_SetAP, error)
	FPDFAnnot_SetColor(*requests.FPDFAnnot_SetColor) (*responses.FPDFAnnot_SetColor, error)
	FPDFAnnot_SetFlags(*requests.FPDFAnnot_SetFlags) (*responses.FPDFAnnot_SetFlags, error)
	FPDFAnnot_SetRect(*requests.FPDFAnnot_SetRect) (*responses.FPDFAnnot_SetRect, error)
	FPDFAnnot_SetStringValue(*requests.FPDFAnnot_SetStringValue) (*responses.FPDFAnnot_SetStringValue, error)
	FPDF_CloseDocument(*requests.FPDF_CloseDocument) (*responses.FPDF_CloseDocument, error)
	FPDFDest_GetLocationInPage(*requests.FPDFDest_GetLocationInPage) (*responses.FPDFDest_GetLocationInPage, error)
	FPDF_GetPageCount(*requests.FPDF_GetPageCount) (*responses.FPDF_GetPageCount, error)
	FPDFLink_Enumerate(*requests.FPDFLink_Enumerate) (*responses.FPDFLink_Enumerate, error)
	FPDFLink_GetAction(*requests.FPDFLink_GetAction) (*responses.FPDFLink_GetAction, error)
	FPDFLink_GetAnnotRect(*requests.FPDFLink_GetAnnotRect) (*responses.FPDFLink_GetAnnotRect, error)
	FPDFLink_GetDest(*requests.FPDFLink_GetDest) (*responses.FPDFLink_GetDest, error)
	FPDFPage_CloseAnnot(*requests.FPDFPage_CloseAnnot) (*responses.FPDFPage_CloseAnnot, error)
	FPDFPage_CreateAnnot(*requests.FPDFPage_CreateAnnot) (*responses.FPDFPage_CreateAnnot, error)
	FPDFPage_GetAnnot(*requests.FPDFPage_GetAnnot) (*responses.FPDFPage_GetAnnot, error)
	FPDFPage_GetAnnotCount(*requests.FPDFPage_GetAnnotCount) (*responses.FPDFPage_GetAnnotCount, error)
	FPDFPage_GetAnnotIndex(*requests.FPDFPage_GetAnnotIndex) (*responses.FPDFPage_GetAnnotIndex, error)
	FPDFPageObj_GetFillColor(*requests.FPDFPageObj_GetFillColor) (*responses.FPDFPageObj_GetFillColor, error)
	FPDFPageObj_GetStrokeColor(*requests.FPDFPageObj_GetStrokeColor) (*responses.FPDFPageObj_GetStrokeColor, error)
	FPDFPage_RemoveAnnot(*requests.FPDFPage_RemoveAnnot) (*responses.FPDFPage_RemoveAnnot, error)
	FPDF_PageToDevice(*requests.FPDF_PageToDevice) (*responses.FPDF_PageToDevice, error)
	FPDF_SaveAsCopy(*requests.FPDF_SaveAsCopy) (*responses.FPDF_SaveAsCopy, error)
	GetActionInfo(*requests.GetActionInfo) (*responses.GetActionInfo, error)
	FPDFBookmark_GetFirstChild(*requests.FPDFBookmark_GetFirstChild) (*responses.FPDFBookmark_GetFirstChild, error)
	FPDFBookmark_GetNextSibling(*requests.FPDFBookmark_GetNextSibling) (*responses.FPDFBookmark_GetNextSibling, error)
	FPDFBookmark_GetTitle(*requests.FPDFBookmark_GetTitle) (*responses.FPDFBookmark_GetTitle, error)
	FPDFBookmark_GetDest(*requests.FPDFBookmark_GetDest) (*responses.FPDFBookmark_GetDest, error)
	FPDFBookmark_GetAction(*requests.FPDFBookmark_GetAction) (*responses.FPDFBookmark_GetAction, error)
	GetDestInfo(*requests.GetDestInfo) (*responses.GetDestInfo, error)
	GetPageSize(*requests.GetPageSize) (*responses.GetPageSize, error)
	GetPageTextStructured(*requests.GetPageTextStructured) (*responses.GetPageTextStructured, error)
	OpenDocument(*requests.OpenDocument) (*responses.OpenDocument, error)
	RenderPageInPixels(*requests.RenderPageInPixels) (*responses.RenderPageInPixels, error)
	Close() error
}
