//go:build js && wasm

package app

import (
	"github.com/tk103331/roam/internal/app/webstore"
)

// openStorage imports existing browser data into Roam's storage namespace.
func openStorage(_ string) appStorage {
	store := webstore.New("roam:default:")
	store.MigrateFrom("nsgo:default:")
	return store
}
