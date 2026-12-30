package change

import (
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Registry is a set of values directly under one registry key.
type Registry struct {
	// Machine selects HKEY_LOCAL_MACHINE instead of HKEY_CURRENT_USER.
	Machine bool
	Key     string
	Values  []Value
	// Owned lists every value name this program may write. Apply deletes
	// those that are not in Values, and Remove deletes them all.
	Owned []string
	// Ours, if set, reports whether the current values were written by this
	// program; Remove leaves others alone. It gets the strings only.
	Ours func(current map[string]string) bool
	// Notify tells running programs that environment variables changed, so
	// that what they start from now on gets them.
	Notify bool
	// DropKey deletes the key itself in Remove once nothing is left in it.
	DropKey bool
}

func (r *Registry) root() (registry.Key, string) {
	if r.Machine {
		return registry.LOCAL_MACHINE, "HKLM"
	}
	return registry.CURRENT_USER, "HKCU"
}

// path names the key.
func (r *Registry) path() string {
	_, name := r.root()
	return name + `\` + r.Key
}

// Target implements Change. It names the value if there is only one, since
// others may own the rest of the key.
func (r *Registry) Target() string {
	if len(r.Owned) == 1 {
		return r.path() + `\` + r.Owned[0]
	}
	return r.path()
}

// Preview implements Change.
func (r *Registry) Preview() string {
	var b strings.Builder
	for _, v := range r.Values {
		if v.IsInt {
			fmt.Fprintf(&b, "%s = REG_DWORD %d\n", v.Name, v.Int)
		} else {
			fmt.Fprintf(&b, "%s = REG_SZ %s\n", v.Name, v.Str)
		}
	}
	return b.String()
}

// current reads the owned values that exist.
func (r *Registry) current() (map[string]Value, error) {
	root, _ := r.root()
	k, err := registry.OpenKey(root, r.Key, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", r.path(), err)
	}
	defer func() { _ = k.Close() }()
	out := map[string]Value{}
	for _, name := range r.Owned {
		_, typ, err := k.GetValue(name, nil)
		if errors.Is(err, registry.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf(`reading %s\%s: %w`, r.path(), name, err)
		}
		switch typ {
		case registry.SZ:
			if s, _, err := k.GetStringValue(name); err == nil {
				out[name] = Value{Name: name, Str: s}
				continue
			}
		case registry.DWORD:
			if n, _, err := k.GetIntegerValue(name); err == nil {
				out[name] = Value{Name: name, Int: uint32(n), IsInt: true}
				continue
			}
		}
		// A type this program never writes: present, but equal to nothing.
		out[name] = Value{}
	}
	return out, nil
}

// Diff implements Change.
func (r *Registry) Diff() (string, error) {
	cur, err := r.current()
	if err != nil {
		return "", err
	}
	want := map[string]bool{}
	for _, v := range r.Values {
		want[v.Name] = true
		got, ok := cur[v.Name]
		if !ok {
			return r.path() + `\` + v.Name + " is missing", nil
		}
		if got != v {
			return r.path() + `\` + v.Name + " has another value", nil
		}
	}
	for _, name := range r.Owned {
		if _, ok := cur[name]; ok && !want[name] {
			return r.path() + `\` + name + " is left over", nil
		}
	}
	return "", nil
}

// Apply implements Change.
func (r *Registry) Apply() error {
	root, _ := r.root()
	k, _, err := registry.CreateKey(root, r.Key, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("opening %s for writing: %w", r.path(), err)
	}
	defer func() { _ = k.Close() }()
	want := map[string]bool{}
	for _, v := range r.Values {
		want[v.Name] = true
		if v.IsInt {
			err = k.SetDWordValue(v.Name, v.Int)
		} else {
			err = k.SetStringValue(v.Name, v.Str)
		}
		if err != nil {
			return fmt.Errorf(`writing %s\%s: %w`, r.path(), v.Name, err)
		}
	}
	for _, name := range r.Owned {
		if !want[name] {
			if err := r.delete(k, name); err != nil {
				return err
			}
		}
	}
	r.notify()
	return nil
}

var sendMessageTimeout = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW")

func (r *Registry) notify() {
	if !r.Notify {
		return
	}
	const hwndBroadcast, wmSettingChange, smtoAbortIfHung = 0xffff, 0x1a, 2
	name, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	// A program that does not answer only misses the news.
	_, _, _ = sendMessageTimeout.Call(hwndBroadcast, wmSettingChange, 0, uintptr(unsafe.Pointer(name)), smtoAbortIfHung, 1000, 0)
}

func (r *Registry) delete(k registry.Key, name string) error {
	if err := k.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return fmt.Errorf(`deleting %s\%s: %w`, r.path(), name, err)
	}
	return nil
}

// Installed implements Change.
func (r *Registry) Installed() (bool, error) {
	cur, err := r.current()
	if err != nil || len(cur) == 0 {
		return false, err
	}
	if r.Ours == nil {
		return true, nil
	}
	strs := map[string]string{}
	for name, v := range cur {
		strs[name] = v.Str
	}
	return r.Ours(strs), nil
}

// Remove implements Change.
func (r *Registry) Remove() error {
	ok, err := r.Installed()
	if err != nil || !ok {
		return err
	}
	root, _ := r.root()
	k, err := registry.OpenKey(root, r.Key, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return fmt.Errorf("opening %s for writing: %w", r.path(), err)
	}
	defer func() { _ = k.Close() }()
	for _, name := range r.Owned {
		if err := r.delete(k, name); err != nil {
			return err
		}
	}
	r.notify()
	if !r.DropKey {
		return nil
	}
	info, err := k.Stat()
	if err != nil || info.ValueCount > 0 || info.SubKeyCount > 0 {
		return err
	}
	return registry.DeleteKey(root, r.Key)
}

// HasValues reports whether a key exists and holds any value or subkey.
func HasValues(machine bool, key string) (bool, error) {
	root, _ := (&Registry{Machine: machine}).root()
	k, err := registry.OpenKey(root, key, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer func() { _ = k.Close() }()
	info, err := k.Stat()
	if err != nil {
		return false, err
	}
	return info.ValueCount > 0 || info.SubKeyCount > 0, nil
}
