//go:build (linux || darwin) && !android && !ios && (amd64 || arm64)

package native

import "github.com/ebitengine/purego"

// dlopen, dlsym and dlclose open a shared library, find a symbol in it
// and close it.
func dlopen(path string) (uintptr, error) {
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
}

func dlsym(handle uintptr, name string) (uintptr, error) { return purego.Dlsym(handle, name) }

func dlclose(handle uintptr) { purego.Dlclose(handle) }
