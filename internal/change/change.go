// Package change describes edits to a machine's configuration that can be
// previewed, checked, applied and undone: files this program owns as a whole
// and, on Windows, registry values.
package change

// Change is one edit. Its methods read the current state every time, so
// applying twice, or checking after applying, is safe.
type Change interface {
	// Target names what is changed: a path or a registry key.
	Target() string
	// Preview shows what Apply writes, for people.
	Preview() string
	// Diff says how the current state differs from the wanted one, or
	// returns "" if it does not. An error means Apply would refuse.
	Diff() (string, error)
	Apply() error
	// Installed reports whether there is something for Remove to remove.
	Installed() (bool, error)
	Remove() error
}

// Value is a registry value: a DWORD if IsInt, else a string.
type Value struct {
	Name  string
	Str   string
	Int   uint32
	IsInt bool
}
