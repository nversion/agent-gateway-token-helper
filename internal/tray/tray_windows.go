package tray

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The notification area icon, written against the Win32 API directly so
// the build needs no cgo, resource compiler or .syso file.

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW         = user32.NewProc("RegisterClassExW")
	procCreateWindowExW          = user32.NewProc("CreateWindowExW")
	procDestroyWindow            = user32.NewProc("DestroyWindow")
	procDefWindowProcW           = user32.NewProc("DefWindowProcW")
	procGetMessageW              = user32.NewProc("GetMessageW")
	procTranslateMessage         = user32.NewProc("TranslateMessage")
	procDispatchMessageW         = user32.NewProc("DispatchMessageW")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procPostQuitMessage          = user32.NewProc("PostQuitMessage")
	procRegisterWindowMessageW   = user32.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu          = user32.NewProc("CreatePopupMenu")
	procAppendMenuW              = user32.NewProc("AppendMenuW")
	procTrackPopupMenu           = user32.NewProc("TrackPopupMenu")
	procDestroyMenu              = user32.NewProc("DestroyMenu")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procGetCursorPos             = user32.NewProc("GetCursorPos")
	procGetSystemMetrics         = user32.NewProc("GetSystemMetrics")
	procCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon              = user32.NewProc("DestroyIcon")
	procMessageBoxW              = user32.NewProc("MessageBoxW")
	procShellNotifyIconW         = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW         = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmDestroy     = 0x0002
	wmClose       = 0x0010
	wmNull        = 0x0000
	wmLButtonUp   = 0x0202
	wmRButtonUp   = 0x0205
	wmContextMenu = 0x007b
	wmApp         = 0x8000

	wmTray   = wmApp + 1 // notification icon callbacks
	wmUpdate = wmApp + 2 // a new State is waiting
	wmStop   = wmApp + 3 // ctx is done

	nimAdd    = 0
	nimModify = 1
	nimDelete = 2

	nifMessage = 0x1
	nifIcon    = 0x2
	nifTip     = 0x4

	mfString    = 0x0
	mfGrayed    = 0x1
	mfSeparator = 0x800

	tpmRightButton = 0x2
	tpmReturnCmd   = 0x100

	mbIconInformation = 0x40
	mbSetForeground   = 0x10000
	mbTopmost         = 0x40000

	smCxSmIcon = 49
	smCySmIcon = 50

	// statusID is the status line's menu ID; it is disabled.
	statusID = 100
)

type notifyIconData struct {
	Size            uint32
	Wnd             windows.HWND
	ID              uint32
	Flags           uint32
	CallbackMessage uint32
	Icon            windows.Handle
	Tip             [128]uint16
	State           uint32
	StateMask       uint32
	Info            [256]uint16
	Version         uint32
	InfoTitle       [64]uint16
	InfoFlags       uint32
	GUIDItem        windows.GUID
	BalloonIcon     windows.Handle
}

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   windows.Handle
	Icon       windows.Handle
	Cursor     windows.Handle
	Background windows.Handle
	MenuName   *uint16
	ClassName  *uint16
	IconSm     windows.Handle
}

type point struct{ X, Y int32 }

type msg struct {
	Wnd     windows.HWND
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	Private uint32
}

// win is the one tray of the process. Its fields other than pending are
// only used on the window's thread.
type win struct {
	opts           Options
	wnd            windows.HWND
	taskbarCreated uint32
	icon           windows.Handle
	state          State
	added          bool

	mu      sync.Mutex
	pending *State
}

// current is the tray the window procedure talks to; Windows calls the
// procedure without a pointer of ours.
var current *win

var wndProc = windows.NewCallback(func(hwnd windows.HWND, m uint32, wParam, lParam uintptr) uintptr {
	if w := current; w != nil {
		if r, ok := w.handle(m, wParam, lParam); ok {
			return r
		}
	}
	r, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(m), wParam, lParam)
	return r
})

func run(ctx context.Context, o Options) error {
	if current != nil {
		return errors.New("tray: already running")
	}
	// The window, its messages and the menu belong to one OS thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	w := &win{opts: o, state: o.Initial}
	current = w
	defer func() { current = nil }()
	if err := w.create(); err != nil {
		return err
	}
	w.addIcon()

	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case s := <-o.Updates:
				w.mu.Lock()
				w.pending = &s
				w.mu.Unlock()
				w.post(wmUpdate)
			case <-ctx.Done():
				w.post(wmStop)
				return
			case <-done:
				return
			}
		}
	}()

	var m msg
	for {
		r, _, err := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		switch int32(r) {
		case -1:
			return fmt.Errorf("tray: GetMessage: %w", err)
		case 0: // WM_QUIT
			return nil
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (w *win) post(m uint32) {
	_, _, _ = procPostMessageW.Call(uintptr(w.wnd), uintptr(m), 0, 0)
}

func (w *win) create() error {
	instance, _, _ := procGetModuleHandleW.Call(0)
	className, _ := windows.UTF16PtrFromString("agw-token-tray")
	wc := wndClassEx{
		WndProc:   wndProc,
		Instance:  windows.Handle(instance),
		ClassName: className,
	}
	wc.Size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return fmt.Errorf("tray: RegisterClassEx: %w", err)
	}
	msgName, _ := windows.UTF16PtrFromString("TaskbarCreated")
	r, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(msgName)))
	w.taskbarCreated = uint32(r)

	// A hidden top-level window rather than a message-only one: only
	// top-level windows receive the TaskbarCreated broadcast, which says
	// Explorer restarted and the icon must be added again.
	title, _ := windows.UTF16PtrFromString(w.opts.Title)
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(title)),
		0, 0, 0, 0, 0, 0, 0, instance, 0)
	if hwnd == 0 {
		return fmt.Errorf("tray: CreateWindowEx: %w", err)
	}
	w.wnd = windows.HWND(hwnd)
	return nil
}

func (w *win) data(flags uint32) *notifyIconData {
	d := &notifyIconData{Wnd: w.wnd, ID: 1, Flags: flags, CallbackMessage: wmTray, Icon: w.icon}
	d.Size = uint32(unsafe.Sizeof(*d))
	tip, _ := windows.UTF16FromString(w.opts.Title + "\n" + w.state.Status)
	if len(tip) > len(d.Tip) {
		tip = append(tip[:len(d.Tip)-1], 0)
	}
	copy(d.Tip[:], tip)
	return d
}

// addIcon adds the icon to the notification area, at start and again
// after Explorer restarts.
func (w *win) addIcon() {
	w.loadIcon()
	r, _, err := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(w.data(nifMessage|nifIcon|nifTip))))
	w.added = r != 0
	if !w.added {
		// Explorer may not be running yet; TaskbarCreated will follow.
		w.opts.Logf("tray: adding the notification icon failed: %v", err)
	}
}

func (w *win) loadIcon() {
	cx, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	cy, _, _ := procGetSystemMetrics.Call(smCySmIcon)
	if cx == 0 {
		cx, cy = 16, 16
	}
	// Windows accepts PNG data in place of an icon resource.
	img := iconPNG(w.state.Icon, int(cx), false)
	h, _, err := procCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&img[0])), uintptr(len(img)), 1, 0x00030000, cx, cy, 0)
	if h == 0 {
		w.opts.Logf("tray: creating the icon failed: %v", err)
		return
	}
	if w.icon != 0 {
		_, _, _ = procDestroyIcon.Call(uintptr(w.icon))
	}
	w.icon = windows.Handle(h)
}

func (w *win) update() {
	w.mu.Lock()
	s := w.pending
	w.pending = nil
	w.mu.Unlock()
	if s == nil {
		return
	}
	iconChanged := s.Icon != w.state.Icon
	w.state = *s
	if iconChanged {
		w.loadIcon()
	}
	if w.added {
		_, _, _ = procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(w.data(nifIcon|nifTip))))
	}
}

func (w *win) handle(m uint32, wParam, lParam uintptr) (uintptr, bool) {
	switch m {
	case wmTray:
		switch lParam & 0xffff {
		case wmLButtonUp, wmRButtonUp, wmContextMenu:
			w.showMenu()
		}
		return 0, true
	case wmUpdate:
		w.update()
		return 0, true
	case wmStop:
		_, _, _ = procDestroyWindow.Call(uintptr(w.wnd))
		return 0, true
	case wmClose:
		// Nobody closes a hidden window but a logoff; quit like the menu.
		go w.opts.OnClick(ItemQuit)
		return 0, true
	case wmDestroy:
		if w.added {
			_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(w.data(0))))
		}
		if w.icon != 0 {
			_, _, _ = procDestroyIcon.Call(uintptr(w.icon))
		}
		_, _, _ = procPostQuitMessage.Call(0)
		return 0, true
	case w.taskbarCreated:
		w.addIcon()
		return 0, true
	}
	return 0, false
}

func (w *win) showMenu() {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer func() { _, _, _ = procDestroyMenu.Call(menu) }()
	add := func(flags uint32, id uintptr, label string) {
		var text uintptr
		if label != "" {
			p, _ := windows.UTF16PtrFromString(label)
			text = uintptr(unsafe.Pointer(p))
		}
		_, _, _ = procAppendMenuW.Call(menu, uintptr(flags), id, text)
	}
	add(mfString|mfGrayed, statusID, w.state.Status)
	add(mfSeparator, 0, "")
	add(mfString, uintptr(ItemSignIn), menuLabels[ItemSignIn])
	signedIn := uint32(mfString)
	if !w.state.SignedIn {
		signedIn |= mfGrayed
	}
	add(signedIn, uintptr(ItemSignOut), menuLabels[ItemSignOut])
	add(signedIn, uintptr(ItemShowToken), menuLabels[ItemShowToken])
	add(mfString, uintptr(ItemOpenLog), menuLabels[ItemOpenLog])
	add(mfSeparator, 0, "")
	add(mfString, uintptr(ItemQuit), menuLabels[ItemQuit])

	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	// Without this the menu does not close when the user clicks elsewhere.
	_, _, _ = procSetForegroundWindow.Call(uintptr(w.wnd))
	cmd, _, _ := procTrackPopupMenu.Call(menu, tpmRightButton|tpmReturnCmd, uintptr(pt.X), uintptr(pt.Y), 0, uintptr(w.wnd), 0)
	_, _, _ = procPostMessageW.Call(uintptr(w.wnd), wmNull, 0, 0)
	switch item := Item(cmd); item {
	case ItemSignIn, ItemSignOut, ItemShowToken, ItemOpenLog, ItemQuit:
		go w.opts.OnClick(item)
	}
}

// showText uses a standard message box: Ctrl+C in it copies the whole text.
// It has no fixed-width font, which JSON survives.
func showText(title, info, text string) error {
	t, err := windows.UTF16PtrFromString(title)
	if err != nil {
		return err
	}
	body, err := windows.UTF16PtrFromString(strings.ReplaceAll(info+"\n\n"+text, "\n", "\r\n"))
	if err != nil {
		return err
	}
	go func() {
		_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(t)), mbIconInformation|mbSetForeground|mbTopmost)
	}()
	return nil
}
