//go:build windows && (amd64 || arm64)

package native

import "syscall"

// dlopen, dlsym and dlclose open a DLL, find a symbol in it and close
// it.
func dlopen(path string) (uintptr, error) {
	h, err := syscall.LoadLibrary(path)
	return uintptr(h), err
}

func dlsym(handle uintptr, name string) (uintptr, error) {
	return syscall.GetProcAddress(syscall.Handle(handle), name)
}

func dlclose(handle uintptr) { syscall.FreeLibrary(syscall.Handle(handle)) }
