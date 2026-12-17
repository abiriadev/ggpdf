// Package native runs a PDFium shared library in the process, through
// purego: no cgo, but a library to ship. It makes the calls of go-pdfium
// that ggpdf's PDFium backend makes, as go-pdfium makes them, so that
// the backend is the same on it as on WebAssembly.
//
// It is built on Linux, macOS and Windows, on amd64 and arm64: where
// purego calls into C without cgo, and where PDFium is built for.
package native
