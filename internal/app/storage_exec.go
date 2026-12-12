//go:build !(js && wasm)

package app

import (
	"os"
	"path/filepath"
	"runtime"
)

// openStorage imports accessible desktop settings into the Roam data directory.
func openStorage(id string) appStorage {
	path := filepath.Join(storageDirs(runtime.GOOS, id), "storage.json")
	if _, err := os.Stat(path); id == appID && os.IsNotExist(err) {
		for _, oldID := range []string{"dev.nsgo.roam", "dev.nsgo.t3go"} {
			legacy := filepath.Join(storageDirs(runtime.GOOS, oldID), "storage.json")
			if _, err := os.Stat(legacy); err == nil {
				return openFileStorage(path, legacy)
			}
		}
	}
	return openFileStorage(path, path)
}
