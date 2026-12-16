// Package native runs a PDFium shared library in the process, through
// purego: no cgo, but a library to ship. It makes the calls of go-pdfium
// that ggpdf's PDFium backend makes, as go-pdfium makes them, so that
// the backend is the same on it as on WebAssembly.
package native

import (
	"errors"
	"fmt"
	"io"
	"runtime"
	"strconv"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
)

// Instance is PDFium loaded from a library. The library is loaded and
// started once in a process and stays, but each Instance closes the
// documents it opened when it is closed.
type Instance struct {
	l      *lib
	docs   map[uintptr]*document // guarded by mu
	closed bool                  // guarded by mu
}

// document is an open document: its handle, what it is read from, and
// the page it has loaded.
type document struct {
	handle uintptr
	source *source
	// page and pageIndex are the page loaded, 0 for none. As go-pdfium
	// does, a document keeps one page loaded, and loading another closes
	// it.
	page      uintptr
	pageIndex int
}

// source is the FPDF_FILEACCESS PDFium keeps a pointer to while the
// document is open, pinned, and what it reads.
type source struct {
	access fileAccess
	reader io.ReadSeeker
	pinner runtime.Pinner
}

var (
	// sources are the sources of the open documents, by the param PDFium
	// gives getBlock: a number crosses into C, not a Go pointer. Held
	// here, a source stays reachable while it is pinned, even when its
	// document is dropped unclosed. Guarded by mu.
	sources    = map[uintptr]*source{}
	nextSource uintptr
	// writer is what FPDF_SaveAsCopy writes to while it runs. Guarded by
	// mu.
	writer io.Writer
)

// callbacks are the C functions PDFium reads and writes a document
// through. purego cannot free a callback, so they are made once.
var callbacks = sync.OnceValues(func() (getBlock, writeBlock uintptr) {
	// Both run inside a call into PDFium, with mu held.
	getBlock = purego.NewCallback(func(param, position, buf, size uintptr) (ok uintptr) {
		// A panic must not unwind through PDFium.
		defer func() {
			if recover() != nil {
				ok = 0
			}
		}()
		s := sources[param]
		size = uintptr(ulong(size))
		if s == nil || size == 0 {
			return 0
		}
		if _, err := s.reader.Seek(int64(ulong(position)), io.SeekStart); err != nil {
			return 0
		}
		dst := cMemory(buf, size)
		if _, err := io.ReadFull(s.reader, dst); err != nil {
			return 0
		}
		return 1
	})
	writeBlock = purego.NewCallback(func(this, data, size uintptr) (ok uintptr) {
		defer func() {
			if recover() != nil {
				ok = 0
			}
		}()
		size = uintptr(ulong(size))
		if writer == nil {
			return 0
		}
		if size == 0 {
			return 1
		}
		src := cMemory(data, size)
		if _, err := writer.Write(src); err != nil {
			return 0
		}
		return 1
	})
	return getBlock, writeBlock
})

// cMemory is size bytes of memory at addr that PDFium owns, not Go: the
// Go garbage collector neither moves nor frees it.
func cMemory(addr, size uintptr) []byte {
	return unsafe.Slice((*byte)(unsafe.Add(nil, addr)), size)
}

// Open loads and starts the PDFium library at path, the first time, and
// returns an Instance of it. Every Instance of a process is of the same
// library: one at another path is refused.
func Open(path string) (*Instance, error) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		return nil, fmt.Errorf("PDFium is run natively on amd64 and arm64, not %s", runtime.GOARCH)
	}
	mu.Lock()
	defer mu.Unlock()
	l, err := load(path)
	if err != nil {
		return nil, err
	}
	return &Instance{l: l, docs: map[uintptr]*document{}}, nil
}

// Close closes the documents the instance opened. PDFium itself stays
// started.
func (in *Instance) Close() error {
	mu.Lock()
	defer mu.Unlock()
	if in.closed {
		return nil
	}
	in.closed = true
	for h, d := range in.docs {
		in.close(h, d)
	}
	return nil
}

var errClosed = errors.New("closed")

// enter takes the library for a call, and fails once the instance is
// closed.
func (in *Instance) enter() error {
	mu.Lock()
	if in.closed {
		mu.Unlock()
		return errClosed
	}
	return nil
}

func (in *Instance) leave() { mu.Unlock() }

// ref and handle turn a handle into one of go-pdfium's references and
// back: the reference is the handle, written out.
func ref[T ~string](h uintptr) T { return T(strconv.FormatUint(uint64(h), 16)) }

func handle[T ~string](r T) (uintptr, error) {
	h, err := strconv.ParseUint(string(r), 16, 64)
	if err != nil || h == 0 {
		return 0, fmt.Errorf("no such handle %q", string(r))
	}
	return uintptr(h), nil
}

func (in *Instance) doc(r references.FPDF_DOCUMENT) (*document, uintptr, error) {
	h, err := handle(r)
	if err != nil {
		return nil, 0, err
	}
	d := in.docs[h]
	if d == nil {
		return nil, 0, errors.New("no such document")
	}
	return d, h, nil
}

// page loads a page, as go-pdfium does: the document's page loaded
// already, or that one closed and this one loaded. Loading another page
// ends the annotations got from the one closed, and their handles are
// not tracked: a handle is used only until another page of its document
// is loaded, and closed once.
func (in *Instance) page(p requests.Page) (uintptr, error) {
	if p.ByIndex == nil {
		return 0, errors.New("a page is asked for by its index")
	}
	d, h, err := in.doc(p.ByIndex.Document)
	if err != nil {
		return 0, err
	}
	if d.page != 0 && d.pageIndex == p.ByIndex.Index {
		return d.page, nil
	}
	if d.page != 0 {
		in.l.FPDF_ClosePage(d.page)
		d.page = 0
	}
	page := in.l.FPDF_LoadPage(h, int32(p.ByIndex.Index))
	if page == 0 {
		return 0, fmt.Errorf("cannot load page %d", p.ByIndex.Index)
	}
	d.page, d.pageIndex = page, p.ByIndex.Index
	return page, nil
}

func (in *Instance) OpenDocument(r *requests.OpenDocument) (*responses.OpenDocument, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	if r.FileReader == nil || r.Password != nil {
		return nil, errors.New("a document is opened from a reader, without a password")
	}
	if r.FileReaderSize < 0 || uint64(r.FileReaderSize) > uint64(^ulong(0)) {
		return nil, errors.New("the file is too large for PDFium to read here")
	}
	getBlock, _ := callbacks()
	nextSource++
	id := nextSource
	s := &source{reader: r.FileReader, access: fileAccess{fileLen: ulong(r.FileReaderSize), getBlock: getBlock, param: id}}
	s.pinner.Pin(&s.access)
	sources[id] = s
	h := in.l.FPDF_LoadCustomDocument(&s.access, nil)
	if h == 0 {
		code := in.l.FPDF_GetLastError()
		s.pinner.Unpin()
		delete(sources, id)
		return nil, fmt.Errorf("cannot open the document: %s", lastError(code))
	}
	in.docs[h] = &document{handle: h, source: s}
	return &responses.OpenDocument{Document: ref[references.FPDF_DOCUMENT](h)}, nil
}

// lastError says what FPDF_GetLastError's code means.
func lastError(code ulong) string {
	switch code {
	case 2:
		return "file not found or could not be opened"
	case 3:
		return "file not in PDF format or corrupted"
	case 4:
		return "password required or incorrect password"
	case 5:
		return "unsupported security scheme"
	case 6:
		return "page not found or content error"
	}
	return fmt.Sprintf("error %d", code)
}

// close closes a document. mu is held.
func (in *Instance) close(h uintptr, d *document) {
	if d.page != 0 {
		in.l.FPDF_ClosePage(d.page)
	}
	in.l.FPDF_CloseDocument(h)
	d.source.pinner.Unpin()
	delete(sources, d.source.access.param)
	delete(in.docs, h)
}

func (in *Instance) FPDF_CloseDocument(r *requests.FPDF_CloseDocument) (*responses.FPDF_CloseDocument, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	d, h, err := in.doc(r.Document)
	if err != nil {
		return nil, err
	}
	in.close(h, d)
	return &responses.FPDF_CloseDocument{}, nil
}

func (in *Instance) FPDF_GetPageCount(r *requests.FPDF_GetPageCount) (*responses.FPDF_GetPageCount, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	_, h, err := in.doc(r.Document)
	if err != nil {
		return nil, err
	}
	return &responses.FPDF_GetPageCount{PageCount: int(in.l.FPDF_GetPageCount(h))}, nil
}

func (in *Instance) FPDF_SaveAsCopy(r *requests.FPDF_SaveAsCopy) (*responses.FPDF_SaveAsCopy, error) {
	if err := in.enter(); err != nil {
		return nil, err
	}
	defer in.leave()
	if r.FileWriter == nil {
		return nil, errors.New("a document is saved to a writer")
	}
	_, h, err := in.doc(r.Document)
	if err != nil {
		return nil, err
	}
	_, writeBlock := callbacks()
	w := &fileWrite{version: 1, writeBlock: writeBlock}
	writer = r.FileWriter
	defer func() { writer = nil }()
	if in.l.FPDF_SaveAsCopy(h, w, ulong(r.Flags)) == 0 {
		return nil, errors.New("cannot save the document")
	}
	return &responses.FPDF_SaveAsCopy{}, nil
}
