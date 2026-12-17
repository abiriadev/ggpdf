//go:build (linux || darwin) && !android && !ios && (amd64 || arm64)

package native

// ulong is C's unsigned long, the size of a pointer on the systems that
// are not Windows, as uint is.
type ulong = uint
