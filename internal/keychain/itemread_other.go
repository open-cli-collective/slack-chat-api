//go:build !(darwin && cgo)

package keychain

// newKeychainItem has no native reader here: a macOS build without cgo has
// no Keychain backend, so ItemReader falls back to the store's own read.
func newKeychainItem(_ *Store, _ string) ItemReader { return nil }
