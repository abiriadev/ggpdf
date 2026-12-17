//go:build (linux || darwin || windows) && !android && !ios && (amd64 || arm64)

package native

import (
	"errors"
	"image"
	"math"
	"runtime"
	"unicode/utf16"
	"unsafe"

	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
	"github.com/klippa-app/go-pdfium/structs"
)

const fpdfBitmapBGRA = 4

func (in *Instance) GetPageSize(r *requests.GetPageSize) (*responses.GetPageSize, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	page, err := in.page(r.Page)
	if err != nil {
		return nil, err
	}
	return &responses.GetPageSize{Page: r.Page.ByIndex.Index, Width: in.l.FPDF_GetPageWidth(page), Height: in.l.FPDF_GetPageHeight(page)}, nil
}

func (in *Instance) FPDF_PageToDevice(r *requests.FPDF_PageToDevice) (*responses.FPDF_PageToDevice, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	page, err := in.page(r.Page)
	if err != nil {
		return nil, err
	}
	var x, y int32
	if in.l.FPDF_PageToDevice(page, int32(r.StartX), int32(r.StartY), int32(r.SizeX), int32(r.SizeY), int32(r.Rotate), r.PageX, r.PageY, &x, &y) == 0 {
		return nil, errors.New("could not calculate from page to device")
	}
	return &responses.FPDF_PageToDevice{DeviceX: int(x), DeviceY: int(y)}, nil
}

// RenderPageInPixels draws a page as go-pdfium does, straight into the
// pixels of the image it returns, which needs no Cleanup.
func (in *Instance) RenderPageInPixels(r *requests.RenderPageInPixels) (*responses.RenderPageInPixels, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	if r.Width <= 0 || r.Height <= 0 || r.ImageFormat != "" && r.ImageFormat != requests.RenderImageFormatRGBA {
		return nil, errors.New("a page is drawn in RGBA at a size")
	}
	page, err := in.page(r.Page)
	if err != nil {
		return nil, err
	}
	w, h := fit(in.l.FPDF_GetPageWidth(page), in.l.FPDF_GetPageHeight(page), r.Width, r.Height)
	if w <= 0 || h <= 0 {
		return nil, errors.New("the page has no size to draw at")
	}
	// As go-pdfium limits it, and as PDFium takes a size.
	if int64(w)*4*int64(h) > math.MaxUint32 || int64(w)*4 > math.MaxInt32 || int64(h) > math.MaxInt32 {
		return nil, errors.New("the image to render is too large")
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	var pin runtime.Pinner
	pin.Pin(&img.Pix[0])
	defer pin.Unpin()
	bitmap := in.l.FPDFBitmap_CreateEx(int32(w), int32(h), fpdfBitmapBGRA, unsafe.Pointer(&img.Pix[0]), int32(img.Stride))
	if bitmap == 0 {
		return nil, errors.New("could not create a bitmap")
	}
	defer in.l.FPDFBitmap_Destroy(bitmap)
	// White, or for a page with transparency, transparent.
	fill := ulong(0xFFFFFFFF)
	if in.l.FPDFPage_HasTransparency(page) != 0 {
		fill = 0
	}
	in.l.FPDFBitmap_FillRect(bitmap, 0, 0, int32(w), int32(h), fill)
	// The bytes come out the other way round, so that BGRA is RGBA.
	flags := r.RenderFlags | enums.FPDF_RENDER_FLAG_REVERSE_BYTE_ORDER
	in.l.FPDF_RenderPageBitmap(bitmap, page, 0, 0, int32(w), int32(h), 0, int32(flags))
	return &responses.RenderPageInPixels{Result: responses.RenderPage{
		Page:          r.Page.ByIndex.Index,
		Image:         img,
		RenderedImage: img,
		Width:         w,
		Height:        h,
	}}, nil
}

// fit is the size go-pdfium draws a page of a size in points at, asked
// for one of width by height pixels: the most of it the page fills, at
// its own proportions, rounded up.
func fit(pw, ph float64, width, height int) (int, int) {
	tw, th := float64(width), float64(height)
	if ratio := ph / pw; tw*ratio < th {
		th = tw * ratio
	} else if ratio := pw / ph; th*ratio < tw {
		tw = th * ratio
	}
	return int(math.Ceil(tw)), int(math.Ceil(th))
}

// GetPageTextStructured reads the characters of a page, as go-pdfium
// does: their text and boxes alone.
func (in *Instance) GetPageTextStructured(r *requests.GetPageTextStructured) (*responses.GetPageTextStructured, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	if r.Mode != requests.GetPageTextStructuredModeChars || r.PixelPositions.Calculate || r.CollectFontInformation {
		return nil, errors.New("the text of a page is read as its characters alone")
	}
	page, err := in.page(r.Page)
	if err != nil {
		return nil, err
	}
	text := in.l.FPDFText_LoadPage(page)
	if text == 0 {
		return nil, errors.New("could not load the text of the page")
	}
	defer in.l.FPDFText_ClosePage(text)
	n := int(in.l.FPDFText_CountChars(text))
	out := &responses.GetPageTextStructured{Page: r.Page.ByIndex.Index, Chars: make([]*responses.GetPageTextStructuredChar, 0, max(n, 0))}
	// Kept from one character to the next, as go-pdfium keeps them: a
	// character without a box has the one before's.
	var left, right, bottom, top float64
	for i := range n {
		in.l.FPDFText_GetCharBox(text, int32(i), &left, &right, &bottom, &top)
		c := &responses.GetPageTextStructuredChar{PointPosition: responses.CharPosition{Left: left, Top: top, Right: right, Bottom: bottom}}
		if u := in.l.FPDFText_GetUnicode(text, int32(i)); u != 0 {
			c.Text = string(rune(u))
		}
		out.Chars = append(out.Chars, c)
	}
	return out, nil
}

func (in *Instance) FPDFLink_Enumerate(r *requests.FPDFLink_Enumerate) (*responses.FPDFLink_Enumerate, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	page, err := in.page(r.Page)
	if err != nil {
		return nil, err
	}
	pos := int32(r.StartPos)
	var link uintptr
	if in.l.FPDFLink_Enumerate(page, &pos, &link) == 0 {
		return &responses.FPDFLink_Enumerate{}, nil
	}
	next, l := int(pos), ref[references.FPDF_LINK](link)
	return &responses.FPDFLink_Enumerate{Link: &l, NextStartPos: &next}, nil
}

func (in *Instance) FPDFLink_GetAnnotRect(r *requests.FPDFLink_GetAnnotRect) (*responses.FPDFLink_GetAnnotRect, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	link, err := handle(r.Link)
	if err != nil {
		return nil, err
	}
	var rect rectF
	if in.l.FPDFLink_GetAnnotRect(link, &rect) == 0 {
		return &responses.FPDFLink_GetAnnotRect{}, nil
	}
	return &responses.FPDFLink_GetAnnotRect{Rect: &structs.FPDF_FS_RECTF{Left: rect.Left, Top: rect.Top, Right: rect.Right, Bottom: rect.Bottom}}, nil
}

func (in *Instance) FPDFLink_GetDest(r *requests.FPDFLink_GetDest) (*responses.FPDFLink_GetDest, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	_, doc, err := in.doc(r.Document)
	if err != nil {
		return nil, err
	}
	link, err := handle(r.Link)
	if err != nil {
		return nil, err
	}
	dest := in.l.FPDFLink_GetDest(doc, link)
	if dest == 0 {
		return &responses.FPDFLink_GetDest{}, nil
	}
	d := ref[references.FPDF_DEST](dest)
	return &responses.FPDFLink_GetDest{Dest: &d}, nil
}

func (in *Instance) FPDFLink_GetAction(r *requests.FPDFLink_GetAction) (*responses.FPDFLink_GetAction, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	link, err := handle(r.Link)
	if err != nil {
		return nil, err
	}
	action := in.l.FPDFLink_GetAction(link)
	if action == 0 {
		return &responses.FPDFLink_GetAction{}, nil
	}
	a := ref[references.FPDF_ACTION](action)
	return &responses.FPDFLink_GetAction{Action: &a}, nil
}

func (in *Instance) FPDFDest_GetLocationInPage(r *requests.FPDFDest_GetLocationInPage) (*responses.FPDFDest_GetLocationInPage, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	dest, err := handle(r.Dest)
	if err != nil {
		return nil, err
	}
	var hasX, hasY, hasZoom int32
	var x, y, zoom float32
	if in.l.FPDFDest_GetLocationInPage(dest, &hasX, &hasY, &hasZoom, &x, &y, &zoom) == 0 {
		return nil, errors.New("could not successfully read the /XYZ value")
	}
	out := &responses.FPDFDest_GetLocationInPage{}
	if hasX != 0 {
		out.X = &x
	}
	if hasY != 0 {
		out.Y = &y
	}
	if hasZoom != 0 {
		out.Zoom = &zoom
	}
	return out, nil
}

// destInfo is where a destination leads. mu is held.
func (in *Instance) destInfo(doc, dest uintptr) *responses.DestInfo {
	return &responses.DestInfo{Reference: ref[references.FPDF_DEST](dest), PageIndex: int(in.l.FPDFDest_GetDestPageIndex(doc, dest))}
}

// actionInfo is what an action does, of what is read here: where it
// leads, and the URI it opens. mu is held.
func (in *Instance) actionInfo(doc, action uintptr) *responses.ActionInfo {
	info := &responses.ActionInfo{Reference: ref[references.FPDF_ACTION](action), Type: enums.FPDF_ACTION_ACTION(in.l.FPDFAction_GetType(action))}
	switch info.Type {
	case enums.FPDF_ACTION_ACTION_GOTO:
		if dest := in.l.FPDFAction_GetDest(doc, action); dest != 0 {
			info.DestInfo = in.destInfo(doc, dest)
		}
	case enums.FPDF_ACTION_ACTION_URI:
		if n := in.l.FPDFAction_GetURIPath(doc, action, nil, 0); n > 0 {
			buf := make([]byte, n)
			in.l.FPDFAction_GetURIPath(doc, action, unsafe.Pointer(&buf[0]), n)
			uri := string(buf[:n-1]) // without its NUL
			info.URIPath = &uri
		}
	}
	return info
}

func (in *Instance) GetDestInfo(r *requests.GetDestInfo) (*responses.GetDestInfo, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	_, doc, err := in.doc(r.Document)
	if err != nil {
		return nil, err
	}
	dest, err := handle(r.Dest)
	if err != nil {
		return nil, err
	}
	return &responses.GetDestInfo{DestInfo: *in.destInfo(doc, dest)}, nil
}

func (in *Instance) GetActionInfo(r *requests.GetActionInfo) (*responses.GetActionInfo, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	_, doc, err := in.doc(r.Document)
	if err != nil {
		return nil, err
	}
	action, err := handle(r.Action)
	if err != nil {
		return nil, err
	}
	return &responses.GetActionInfo{ActionInfo: *in.actionInfo(doc, action)}, nil
}

func (in *Instance) FPDFBookmark_GetFirstChild(r *requests.FPDFBookmark_GetFirstChild) (*responses.FPDFBookmark_GetFirstChild, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	_, doc, err := in.doc(r.Document)
	if err != nil {
		return nil, err
	}
	var parent uintptr
	if r.Bookmark != nil {
		if parent, err = handle(*r.Bookmark); err != nil {
			return nil, err
		}
	}
	child := in.l.FPDFBookmark_GetFirstChild(doc, parent)
	if child == 0 {
		return &responses.FPDFBookmark_GetFirstChild{}, nil
	}
	b := ref[references.FPDF_BOOKMARK](child)
	return &responses.FPDFBookmark_GetFirstChild{Bookmark: &b}, nil
}

func (in *Instance) FPDFBookmark_GetNextSibling(r *requests.FPDFBookmark_GetNextSibling) (*responses.FPDFBookmark_GetNextSibling, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	_, doc, err := in.doc(r.Document)
	if err != nil {
		return nil, err
	}
	b, err := handle(r.Bookmark)
	if err != nil {
		return nil, err
	}
	next := in.l.FPDFBookmark_GetNextSibling(doc, b)
	if next == 0 {
		return &responses.FPDFBookmark_GetNextSibling{}, nil
	}
	n := ref[references.FPDF_BOOKMARK](next)
	return &responses.FPDFBookmark_GetNextSibling{Bookmark: &n}, nil
}

func (in *Instance) FPDFBookmark_GetTitle(r *requests.FPDFBookmark_GetTitle) (*responses.FPDFBookmark_GetTitle, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	b, err := handle(r.Bookmark)
	if err != nil {
		return nil, err
	}
	return &responses.FPDFBookmark_GetTitle{Title: in.title(b)}, nil
}

func (in *Instance) FPDFBookmark_GetDest(r *requests.FPDFBookmark_GetDest) (*responses.FPDFBookmark_GetDest, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	_, doc, err := in.doc(r.Document)
	if err != nil {
		return nil, err
	}
	b, err := handle(r.Bookmark)
	if err != nil {
		return nil, err
	}
	dest := in.l.FPDFBookmark_GetDest(doc, b)
	if dest == 0 {
		return &responses.FPDFBookmark_GetDest{}, nil
	}
	d := ref[references.FPDF_DEST](dest)
	return &responses.FPDFBookmark_GetDest{Dest: &d}, nil
}

func (in *Instance) FPDFBookmark_GetAction(r *requests.FPDFBookmark_GetAction) (*responses.FPDFBookmark_GetAction, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	b, err := handle(r.Bookmark)
	if err != nil {
		return nil, err
	}
	action := in.l.FPDFBookmark_GetAction(b)
	if action == 0 {
		return &responses.FPDFBookmark_GetAction{}, nil
	}
	a := ref[references.FPDF_ACTION](action)
	return &responses.FPDFBookmark_GetAction{Action: &a}, nil
}

// title is a bookmark's title. mu is held.
func (in *Instance) title(b uintptr) string {
	n := in.l.FPDFBookmark_GetTitle(b, nil, 0)
	if n < 2 {
		return ""
	}
	buf := make([]uint16, n/2)
	in.l.FPDFBookmark_GetTitle(b, unsafe.Pointer(&buf[0]), ulong(len(buf)*2))
	return fromUTF16(buf)
}

// fromUTF16 is the text of UTF-16 up to its NUL.
func fromUTF16(s []uint16) string {
	for i, c := range s {
		if c == 0 {
			s = s[:i]
			break
		}
	}
	return string(utf16.Decode(s))
}

// toUTF16 is s as UTF-16 with a NUL after it, as PDFium takes text.
func toUTF16(s string) []uint16 { return append(utf16.Encode([]rune(s)), 0) }
