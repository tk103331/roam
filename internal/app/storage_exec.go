//go:build !(js && wasm)

package app

import (
	"path/filepath"
	"runtime"
)

// openStorage opens the desktop client's data file.
func openStorage(id string) appStorage {
	path := filepath.Join(storageDirs(runtime.GOOS, id), "storage.json")
	return openFileStorage(path)
}
