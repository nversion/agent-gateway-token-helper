//go:build !linux && !darwin && !windows

package caller

// Ancestors returns nothing: there is no reader for this system.
func Ancestors(int) []Process {
	return nil
}
