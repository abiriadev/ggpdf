package pdfium_test

import (
	"context"
	"os"
	"runtime"
	"sync"
	"testing"

	"github.com/abiriadev/ggpdf/internal/conformance"
	"github.com/abiriadev/ggpdf/pdfium"
)

// library is the native PDFium the tests run, or they are skipped.
func library(t *testing.T) string {
	t.Helper()
	path := os.Getenv("GGPDF_PDFIUM_LIBRARY")
	if path == "" {
		t.Skip("GGPDF_PDFIUM_LIBRARY names no PDFium library")
	}
	return path
}

func TestNativeEnginesShareTheLibrary(t *testing.T) {
	path := library(t)
	a, err := pdfium.New(pdfium.Options{Library: path})
	if err != nil {
		t.Fatal(err)
	}
	b, err := pdfium.New(pdfium.Options{Library: path})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	// Drawn at once on both, which share the library.
	var wg sync.WaitGroup
	for _, e := range []*pdfium.Engine{a, b} {
		doc, err := e.Open(conformance.Fixture("lines.pdf"))
		if err != nil {
			t.Fatal(err)
		}
		defer doc.Close()
		wg.Go(func() {
			for range 20 {
				if _, err := doc.Render(context.Background(), 0, 1); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()

	// Closed, an engine closes its documents; the library stays, for
	// the other and for one started after.
	doc, err := a.Open(conformance.Fixture("lines.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	a.Close()
	if _, err := doc.Render(context.Background(), 0, 1); err == nil {
		t.Error("a document of a closed engine draws")
	}
	doc.Close()
	c, err := pdfium.New(pdfium.Options{Library: path})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if doc, err := c.Open(conformance.Fixture("lines.pdf")); err != nil {
		t.Error(err)
	} else {
		doc.Close()
	}
}

func TestANativeEngineOfAnotherLibraryIsRefused(t *testing.T) {
	path := library(t)
	e, err := pdfium.New(pdfium.Options{Library: path})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	if other, err := pdfium.New(pdfium.Options{Library: path + ".other"}); err == nil {
		other.Close()
		t.Error("a second library was loaded")
	}
}

func TestANativeDocumentDroppedUnclosedDoesNoHarm(t *testing.T) {
	e, err := pdfium.New(pdfium.Options{Library: library(t)})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	func() {
		doc, err := e.Open(conformance.Fixture("lines.pdf"))
		if err != nil {
			t.Fatal(err)
		}
		doc.NumPages()
	}()
	// Its memory pinned for PDFium is not collected under it.
	runtime.GC()
	runtime.GC()
	doc, err := e.Open(conformance.Fixture("lines.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	defer doc.Close()
	if _, err := doc.Render(context.Background(), 0, 1); err != nil {
		t.Fatal(err)
	}
}
