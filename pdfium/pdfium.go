// Package pdfium opens PDF documents with PDFium, the engine of Chromium's
// PDF viewer, compiled to WebAssembly and run in the process by wazero:
// no cgo and no library to install. An application that ships a PDFium
// library may run it natively instead, with Options.Library.
//
// PDFium draws the widest range of documents faithfully and is the
// backend that can change one. Its cost is its start. The first Engine a
// machine makes compiles the WebAssembly module, which takes seconds and
// a few hundred megabytes; with Options.CacheDir set, the compiled code
// is kept and every later start takes a fraction of a second.
//
// An Engine runs one call at a time, whichever of its documents the call
// is on; native engines, one between them all.
package pdfium

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"
	"os"
	"sync"
	"time"

	"github.com/abiriadev/ggpdf"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/responses"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

// Options configure an Engine.
type Options struct {
	// CacheDir is a directory to keep the compiled engine in, so that only
	// the first start on a machine compiles it. Empty compiles on every
	// start.
	CacheDir string
	// Fonts is a host directory the engine may read, shown to it where it
	// looks for system fonts. Empty gives the engine no files at all.
	Fonts string

	// Library is the path of a PDFium shared library, such as
	// libpdfium.so, to run natively instead of the WebAssembly build. Empty
	// runs WebAssembly, which needs nothing installed. It is run on Linux,
	// macOS and Windows, on amd64 and arm64.
	//
	// A native PDFium starts at once and draws about twice as fast, but the
	// application must ship the library for each system it runs on, and a
	// document that crashes PDFium crashes the application with it: it runs
	// in no sandbox. A process loads one library, and keeps it loaded: an
	// Engine for another path fails. Native engines share the library and
	// run one call at a time between them, so that more of them draw no
	// faster, and a document read slowly holds up the others. CacheDir and
	// Fonts are not used; the library finds the system's fonts itself.
	Library string
}

// Engine is a running PDFium. Make one for the application, not one for
// each document: starting it is the expensive part.
type Engine struct {
	mu       sync.Mutex // PDFium is not safe for concurrent use
	instance calls
	closers  []func()
	closed   bool
}

// New starts an engine. It blocks while the module is compiled or read
// from the cache, so an application starts it on a worker.
func New(o Options) (*Engine, error) {
	e := &Engine{}
	if o.Library != "" {
		in, closeIt, err := openNative(o.Library)
		if err != nil {
			return nil, fmt.Errorf("ggpdf/pdfium: %w", err)
		}
		e.instance = in
		e.closers = append(e.closers, closeIt)
		return e, nil
	}
	fs := wazero.NewFSConfig()
	if o.Fonts != "" {
		fs = fs.WithReadOnlyDirMount(o.Fonts, "/usr/share/fonts")
	}
	// Left nil, go-pdfium would mount the host's root directory.
	config := webassembly.Config{MinIdle: 1, MaxIdle: 1, MaxTotal: 1, FSConfig: fs}
	if o.CacheDir != "" {
		if err := os.MkdirAll(o.CacheDir, 0o755); err != nil {
			return nil, fmt.Errorf("ggpdf/pdfium: %w", err)
		}
		cache, err := wazero.NewCompilationCacheWithDir(o.CacheDir)
		if err != nil {
			return nil, fmt.Errorf("ggpdf/pdfium: %w", err)
		}
		e.closers = append(e.closers, func() { cache.Close(context.Background()) })
		config.RuntimeConfig = wazero.NewRuntimeConfig().
			WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
			WithCompilationCache(cache)
	}
	pool, err := webassembly.Init(config)
	if err != nil {
		e.Close()
		return nil, fmt.Errorf("ggpdf/pdfium: %w", err)
	}
	e.closers = append(e.closers, func() { pool.Close() })
	e.instance, err = pool.GetInstance(time.Minute)
	if err != nil {
		e.Close()
		return nil, fmt.Errorf("ggpdf/pdfium: %w", err)
	}
	e.closers = append(e.closers, func() { e.instance.Close() })
	return e, nil
}

// Close stops the engine. Documents it opened fail from then on.
func (e *Engine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	e.closed = true
	for i := len(e.closers) - 1; i >= 0; i-- {
		e.closers[i]()
	}
	return nil
}

var errClosed = errors.New("ggpdf/pdfium: closed")

// Open opens the PDF file at path. The file is read as pages need it and
// stays open until the document is closed.
func (e *Engine) Open(path string) (ggpdf.Document, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("ggpdf/pdfium: %w", err)
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("ggpdf/pdfium: %w", err)
	}
	doc, err := e.open(file, info.Size())
	if err != nil {
		file.Close()
		return nil, err
	}
	doc.source = file
	return doc, nil
}

// OpenReader opens the PDF of size bytes that r reads. It is read as
// pages need it, so a large file costs no more to open than a small one,
// and must stay readable until the document is closed.
func (e *Engine) OpenReader(r io.ReadSeeker, size int64) (ggpdf.Document, error) {
	return e.open(r, size)
}

func (e *Engine) open(r io.ReadSeeker, size int64) (*document, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil, errClosed
	}
	opened, err := e.instance.OpenDocument(&requests.OpenDocument{FileReader: r, FileReaderSize: size})
	if err != nil {
		return nil, fmt.Errorf("ggpdf/pdfium: %w", err)
	}
	d := &document{engine: e, handle: opened.Document, reader: r, size: size}
	count, err := e.instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: d.handle})
	if err != nil {
		e.instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: d.handle})
		return nil, fmt.Errorf("ggpdf/pdfium: %w", err)
	}
	d.pages = count.PageCount
	return d, nil
}

type document struct {
	engine *Engine
	handle references.FPDF_DOCUMENT
	pages  int
	source io.Closer // the file Open opened
	// reader reads the file as it was opened, of size bytes, under
	// engine.mu: what PDFium reads, and what Save appends to.
	reader io.ReadSeeker
	size   int64
	closed bool // guarded by engine.mu
	// changed are the pages whose annotations changed since the last
	// save, guarded by engine.mu.
	changed map[int]bool
}

func (d *document) NumPages() int { return d.pages }

func (d *document) Close() error {
	d.engine.mu.Lock()
	defer d.engine.mu.Unlock()
	if d.closed {
		return nil
	}
	d.closed = true
	var err error
	if !d.engine.closed {
		_, err = d.engine.instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: d.handle})
	}
	if d.source != nil {
		err = errors.Join(err, d.source.Close())
	}
	return err
}

// with runs fn with the engine to itself.
func (d *document) with(ctx context.Context, what string, fn func(calls) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	d.engine.mu.Lock()
	defer d.engine.mu.Unlock()
	// The wait for the engine may have outlasted the caller's interest.
	if err := ctx.Err(); err != nil {
		return err
	}
	if d.closed || d.engine.closed {
		return errClosed
	}
	if err := fn(d.engine.instance); err != nil {
		return fmt.Errorf("ggpdf/pdfium: %s: %w", what, err)
	}
	return nil
}

func (d *document) page(i int) requests.Page {
	return requests.Page{ByIndex: &requests.PageByIndex{Document: d.handle, Index: i}}
}

func (d *document) checkPage(i int) error {
	if i < 0 || i >= d.pages {
		return fmt.Errorf("ggpdf/pdfium: no page %d in a document of %d", i+1, d.pages)
	}
	return nil
}

func (d *document) PageSize(page int) (ggpdf.Size, error) {
	if err := d.checkPage(page); err != nil {
		return ggpdf.Size{}, err
	}
	var size ggpdf.Size
	err := d.with(context.Background(), fmt.Sprintf("page %d", page+1), func(p calls) error {
		out, err := p.GetPageSize(&requests.GetPageSize{Page: d.page(page)})
		if err == nil {
			size = ggpdf.Size{W: out.Width, H: out.Height}
		}
		return err
	})
	return size, err
}

func (d *document) Render(ctx context.Context, page int, scale float64) (*image.RGBA, error) {
	if err := d.checkPage(page); err != nil {
		return nil, err
	}
	if scale <= 0 {
		return nil, errors.New("ggpdf/pdfium: scale must be positive")
	}
	var img *image.RGBA
	err := d.with(ctx, fmt.Sprintf("page %d", page+1), func(p calls) error {
		size, err := p.GetPageSize(&requests.GetPageSize{Page: d.page(page)})
		if err != nil {
			return err
		}
		out, err := p.RenderPageInPixels(&requests.RenderPageInPixels{
			Page:        d.page(page),
			Width:       max(1, int(math.Round(size.Width*scale))),
			Height:      max(1, int(math.Round(size.Height*scale))),
			RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT,
		})
		if err != nil {
			return err
		}
		// Pixels drawn into Go's memory are the image already.
		if rgba, ok := out.Result.RenderedImage.(*image.RGBA); ok && out.CleanupFunc == nil {
			img = rgba
			return nil
		}
		// The engine owns these pixels until Cleanup.
		defer out.Cleanup()
		src := out.Result.RenderedImage
		img = image.NewRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
		draw.Draw(img, img.Bounds(), src, src.Bounds().Min, draw.Src)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return img, nil
}

// toPage is the map from the page's own PDF coordinates, with their
// origin at the bottom left before rotation and cropping, into page
// space. PDFium answers in whole device pixels, so it is asked about a
// device unitsPerPoint times the page's size and about points far apart.
func (d *document) toPage(p calls, page int) (ggpdf.Affine, error) {
	const unitsPerPoint, far = 64, 1024
	size, err := p.GetPageSize(&requests.GetPageSize{Page: d.page(page)})
	if err != nil {
		return ggpdf.Affine{}, err
	}
	w := max(1, int(math.Round(size.Width*unitsPerPoint)))
	h := max(1, int(math.Round(size.Height*unitsPerPoint)))
	at := func(x, y float64) (ggpdf.Point, error) {
		out, err := p.FPDF_PageToDevice(&requests.FPDF_PageToDevice{Page: d.page(page), SizeX: w, SizeY: h, PageX: x, PageY: y})
		if err != nil {
			return ggpdf.Point{}, err
		}
		return ggpdf.Point{X: float64(out.DeviceX) * size.Width / float64(w), Y: float64(out.DeviceY) * size.Height / float64(h)}, nil
	}
	o, err := at(0, 0)
	if err != nil {
		return ggpdf.Affine{}, err
	}
	x, err := at(far, 0)
	if err != nil {
		return ggpdf.Affine{}, err
	}
	y, err := at(0, far)
	if err != nil {
		return ggpdf.Affine{}, err
	}
	return ggpdf.AffineFrom(o, x, y, far), nil
}

func (d *document) Text(ctx context.Context, page int) (*ggpdf.Text, error) {
	if err := d.checkPage(page); err != nil {
		return nil, err
	}
	text := &ggpdf.Text{}
	err := d.with(ctx, fmt.Sprintf("text of page %d", page+1), func(p calls) error {
		m, err := d.toPage(p, page)
		if err != nil {
			return err
		}
		out, err := p.GetPageTextStructured(&requests.GetPageTextStructured{Page: d.page(page), Mode: requests.GetPageTextStructuredModeChars})
		if err != nil {
			return err
		}
		text.Chars = make([]ggpdf.Char, 0, len(out.Chars))
		for i, ch := range out.Chars {
			c := ggpdf.Char{S: ch.Text}
			// A space or a break the engine made up has no extent.
			if pos := ch.PointPosition; pos.Left != pos.Right && pos.Top != pos.Bottom {
				c.Box = m.ApplyRect(pos.Left, pos.Top, pos.Right, pos.Bottom)
			}
			// It makes up a break as "\r" then "\n"; the text has "\n" alone.
			if c.S == "\r" && c.Box.Empty() && i+1 < len(out.Chars) && out.Chars[i+1].Text == "\n" {
				continue
			}
			text.Chars = append(text.Chars, c)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return text, nil
}

// target is where a destination leads. The engine is already held.
func (d *document) target(p calls, dest *responses.DestInfo) ggpdf.Target {
	if dest == nil || dest.PageIndex < 0 || dest.PageIndex >= d.pages {
		return ggpdf.NoTarget
	}
	t := ggpdf.Target{Page: dest.PageIndex}
	loc, err := p.FPDFDest_GetLocationInPage(&requests.FPDFDest_GetLocationInPage{Dest: dest.Reference})
	if err != nil || loc.X == nil || loc.Y == nil {
		return t
	}
	m, err := d.toPage(p, dest.PageIndex)
	if err != nil {
		return t
	}
	t.At, t.HasAt = m.Apply(ggpdf.Point{X: float64(*loc.X), Y: float64(*loc.Y)}), true
	return t
}

func (d *document) Links(ctx context.Context, page int) ([]ggpdf.Link, error) {
	if err := d.checkPage(page); err != nil {
		return nil, err
	}
	var links []ggpdf.Link
	err := d.with(ctx, fmt.Sprintf("links of page %d", page+1), func(p calls) error {
		m, err := d.toPage(p, page)
		if err != nil {
			return err
		}
		for pos := 0; ; {
			next, err := p.FPDFLink_Enumerate(&requests.FPDFLink_Enumerate{Page: d.page(page), StartPos: pos})
			if err != nil {
				return err
			}
			if next.Link == nil || next.NextStartPos == nil {
				return nil
			}
			pos = *next.NextStartPos
			area, err := p.FPDFLink_GetAnnotRect(&requests.FPDFLink_GetAnnotRect{Link: *next.Link})
			if err != nil || area.Rect == nil {
				continue
			}
			r := area.Rect
			link := ggpdf.Link{
				Area:   m.ApplyRect(float64(r.Left), float64(r.Top), float64(r.Right), float64(r.Bottom)),
				Target: ggpdf.NoTarget,
			}
			if dest, err := p.FPDFLink_GetDest(&requests.FPDFLink_GetDest{Document: d.handle, Link: *next.Link}); err == nil && dest.Dest != nil {
				if info, err := p.GetDestInfo(&requests.GetDestInfo{Document: d.handle, Dest: *dest.Dest}); err == nil {
					link.Target = d.target(p, &info.DestInfo)
				}
			} else if action, err := p.FPDFLink_GetAction(&requests.FPDFLink_GetAction{Link: *next.Link}); err == nil && action.Action != nil {
				if info, err := p.GetActionInfo(&requests.GetActionInfo{Document: d.handle, Action: *action.Action}); err == nil {
					link.Target = d.target(p, info.ActionInfo.DestInfo)
					if info.ActionInfo.URIPath != nil {
						link.URI = *info.ActionInfo.URIPath
					}
				}
			}
			links = append(links, link)
		}
	})
	if err != nil {
		return nil, err
	}
	return links, nil
}

func (d *document) Outline(ctx context.Context) ([]ggpdf.OutlineItem, error) {
	var items []ggpdf.OutlineItem
	err := d.with(ctx, "outline", func(p calls) error {
		items = d.outline(p)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return items, nil
}

// mostBookmarks is the most items of an outline read, and
// deepestBookmarks the most levels, more than any outline has: an outline
// that loops back on itself ends there.
const (
	mostBookmarks    = 1 << 15
	deepestBookmarks = 64
)

// bookmark is an item of an outline being read, and the bookmark it is.
type bookmark struct {
	ref      references.FPDF_BOOKMARK
	item     ggpdf.OutlineItem
	children []*bookmark
}

// outline reads a document's outline. It walks the bookmarks itself, not
// with go-pdfium's GetBookmarks, which follows a loop for ever and drops
// the action of every bookmark. It reads a level whole before the next:
// on WebAssembly a bookmark seen before is not known again, and an
// outline that loops is cut where the items run out, which leaves it its
// first levels.
func (d *document) outline(p calls) []ggpdf.OutlineItem {
	seen := map[references.FPDF_BOOKMARK]bool{}
	left := mostBookmarks
	root := &bookmark{}
	level := []*bookmark{root}
	for depth := 0; depth < deepestBookmarks && len(level) > 0 && left > 0; depth++ {
		var next []*bookmark
		for _, parent := range level {
			req := &requests.FPDFBookmark_GetFirstChild{Document: d.handle}
			if parent != root {
				req.Bookmark = &parent.ref
			}
			first, err := p.FPDFBookmark_GetFirstChild(req)
			if err != nil {
				continue
			}
			for b := first.Bookmark; b != nil && !seen[*b] && left > 0; {
				seen[*b] = true
				left--
				child := &bookmark{ref: *b, item: d.bookmarkItem(p, *b)}
				parent.children = append(parent.children, child)
				next = append(next, child)
				sibling, err := p.FPDFBookmark_GetNextSibling(&requests.FPDFBookmark_GetNextSibling{Document: d.handle, Bookmark: *b})
				if err != nil {
					break
				}
				b = sibling.Bookmark
			}
		}
		level = next
	}
	return root.items()
}

// items are the items under a bookmark read, with theirs.
func (b *bookmark) items() []ggpdf.OutlineItem {
	if len(b.children) == 0 {
		return nil
	}
	items := make([]ggpdf.OutlineItem, len(b.children))
	for i, c := range b.children {
		items[i] = c.item
		items[i].Children = c.items()
	}
	return items
}

// bookmarkItem is the item of a bookmark, without its children: its
// title, where it leads and the URI it opens.
func (d *document) bookmarkItem(p calls, b references.FPDF_BOOKMARK) ggpdf.OutlineItem {
	item := ggpdf.OutlineItem{Target: ggpdf.NoTarget}
	if t, err := p.FPDFBookmark_GetTitle(&requests.FPDFBookmark_GetTitle{Bookmark: b}); err == nil {
		item.Title = t.Title
	}
	if dest, err := p.FPDFBookmark_GetDest(&requests.FPDFBookmark_GetDest{Document: d.handle, Bookmark: b}); err == nil && dest.Dest != nil {
		if info, err := p.GetDestInfo(&requests.GetDestInfo{Document: d.handle, Dest: *dest.Dest}); err == nil {
			item.Target = d.target(p, &info.DestInfo)
		}
	}
	if action, err := p.FPDFBookmark_GetAction(&requests.FPDFBookmark_GetAction{Bookmark: b}); err == nil && action.Action != nil {
		if info, err := p.GetActionInfo(&requests.GetActionInfo{Document: d.handle, Action: *action.Action}); err == nil {
			if item.Target.Page < 0 {
				item.Target = d.target(p, info.ActionInfo.DestInfo)
			}
			if info.ActionInfo.URIPath != nil {
				item.URI = *info.ActionInfo.URIPath
			}
		}
	}
	return item
}
