//go:build !(darwin && cgo)

package codesign

// RunningBinary is nil off macOS: no other platform ties a credential to the
// binary's signature.
func RunningBinary() *Signing { return nil }
