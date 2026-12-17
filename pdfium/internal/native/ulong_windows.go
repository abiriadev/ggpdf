//go:build windows && (amd64 || arm64)

package native

// ulong is C's unsigned long, which is 32 bits on Windows.
type ulong = uint32
