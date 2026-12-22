//go:build !darwin && !linux

package ui

// keyWatch has no character mode to offer here, so an effect simply runs to its end.
func keyWatch() (restore func(), pending func() bool) {
	return func() {}, func() bool { return false }
}
