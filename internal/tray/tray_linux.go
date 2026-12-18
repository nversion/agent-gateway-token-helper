package tray

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

// The Linux tray is a StatusNotifierItem (KDE, GNOME with the AppIndicator
// extension, most other panels) with its menu served over the dbusmenu
// protocol, on the session bus. godbus is pure Go, so the build stays
// cgo-free. This is the only file that may import it.

const (
	itemPath    = dbus.ObjectPath("/StatusNotifierItem")
	itemIface   = "org.kde.StatusNotifierItem"
	menuPath    = dbus.ObjectPath("/MenuBar")
	menuIface   = "com.canonical.dbusmenu"
	watcherName = "org.kde.StatusNotifierWatcher"
	watcherPath = dbus.ObjectPath("/StatusNotifierWatcher")
)

// The menu's item IDs. 0 is the root.
const (
	idStatus int32 = iota + 1
	idSep1
	idSignIn
	idSignOut
	idShowToken
	idOpenLog
	idSep2
	idQuit
)

var idItems = map[int32]Item{idSignIn: ItemSignIn, idSignOut: ItemSignOut, idShowToken: ItemShowToken, idOpenLog: ItemOpenLog, idQuit: ItemQuit}

// needsSignIn reports whether an entry is only enabled while signed in.
func needsSignIn(it Item) bool {
	return it == ItemSignOut || it == ItemShowToken
}

type pixmap struct {
	Width, Height int32
	Data          []byte
}

type tooltip struct {
	IconName string
	Pixmaps  []pixmap
	Title    string
	Text     string
}

// iconARGB is the icon as 32-bit ARGB pixels in network byte order, the
// StatusNotifierItem IconPixmap format.
func iconARGB(icon Icon, size int) []byte {
	img := drawIcon(icon, size, false)
	out := make([]byte, 0, size*size*4)
	for i := 0; i < len(img.Pix); i += 4 {
		out = append(out, img.Pix[i+3], img.Pix[i], img.Pix[i+1], img.Pix[i+2])
	}
	return out
}

func pixmaps(icon Icon) []pixmap {
	var out []pixmap
	for _, size := range []int{16, 22, 24, 32, 48, 64} {
		out = append(out, pixmap{int32(size), int32(size), iconARGB(icon, size)})
	}
	return out
}

func run(ctx context.Context, o Options) error {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		o.Logf("tray: no session bus (%v); running without a tray icon", err)
		return ErrUnavailable
	}
	defer func() { _ = conn.Close() }()

	name := fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid())
	if reply, err := conn.RequestName(name, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		return fmt.Errorf("tray: requesting bus name %s: %v", name, err)
	}

	m := &menu{o: o, state: o.Initial, conn: conn}
	if err := conn.Export(&item{}, itemPath, itemIface); err != nil {
		return err
	}
	itemProps, err := prop.Export(conn, itemPath, prop.Map{itemIface: {
		"Category":            {Value: "ApplicationStatus"},
		"Id":                  {Value: "agw-token"},
		"Title":               {Value: o.Title},
		"Status":              {Value: "Active"},
		"WindowId":            {Value: int32(0)},
		"IconName":            {Value: ""},
		"IconThemePath":       {Value: ""},
		"IconPixmap":          {Value: pixmaps(o.Initial.Icon)},
		"OverlayIconName":     {Value: ""},
		"OverlayIconPixmap":   {Value: []pixmap{}},
		"AttentionIconName":   {Value: ""},
		"AttentionIconPixmap": {Value: []pixmap{}},
		"AttentionMovieName":  {Value: ""},
		"ToolTip":             {Value: tooltip{Title: o.Title, Text: o.Initial.Status, Pixmaps: []pixmap{}}},
		"ItemIsMenu":          {Value: true},
		"Menu":                {Value: menuPath},
	}})
	if err != nil {
		return err
	}
	if err := conn.Export(m, menuPath, menuIface); err != nil {
		return err
	}
	if _, err := prop.Export(conn, menuPath, prop.Map{menuIface: {
		"Version":       {Value: uint32(3)},
		"TextDirection": {Value: "ltr"},
		"Status":        {Value: "normal"},
		"IconThemePath": {Value: []string{}},
	}}); err != nil {
		return err
	}
	for path, xml := range map[dbus.ObjectPath]string{itemPath: itemXML, menuPath: menuXML} {
		if err := conn.Export(introspect.Introspectable(xml), path, "org.freedesktop.DBus.Introspectable"); err != nil {
			return err
		}
	}

	// A panel that restarts gets a new watcher; register with it again.
	if err := conn.AddMatchSignal(
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, watcherName),
	); err != nil {
		return err
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	defer conn.RemoveSignal(signals)

	register := func() {
		err := conn.Object(watcherName, watcherPath).Call(watcherName+".RegisterStatusNotifierItem", 0, name).Err
		if err != nil {
			// Stock GNOME has no watcher without the AppIndicator
			// extension. That is not an error: the proxy works without
			// an icon, and one appears if a watcher starts later.
			o.Logf("tray: no StatusNotifierWatcher on the session bus (%v); running without a tray icon until a panel provides one", err)
			return
		}
		o.Logf("tray: registered with the StatusNotifierWatcher")
	}
	register()

	for {
		select {
		case <-ctx.Done():
			return nil
		case sig, ok := <-signals:
			if !ok {
				return nil
			}
			if sig.Name == "org.freedesktop.DBus.NameOwnerChanged" && len(sig.Body) == 3 {
				if owner, _ := sig.Body[2].(string); owner != "" {
					register()
				}
			}
		case s := <-o.Updates:
			m.set(s)
			itemProps.SetMust(itemIface, "IconPixmap", pixmaps(s.Icon))
			itemProps.SetMust(itemIface, "ToolTip", tooltip{Title: o.Title, Text: s.Status, Pixmaps: []pixmap{}})
			_ = conn.Emit(itemPath, itemIface+".NewIcon")
			_ = conn.Emit(itemPath, itemIface+".NewToolTip")
		}
	}
}

// item serves the StatusNotifierItem methods. ItemIsMenu tells hosts to show
// the menu on click, so they have nothing to do.
type item struct{}

func (item) Activate(x, y int32) *dbus.Error          { return nil }
func (item) SecondaryActivate(x, y int32) *dbus.Error { return nil }
func (item) ContextMenu(x, y int32) *dbus.Error       { return nil }
func (item) Scroll(delta int32, orientation string) *dbus.Error {
	return nil
}

// menuItem is a dbusmenu layout node: (ia{sv}av).
type menuItem struct {
	ID       int32
	Props    map[string]dbus.Variant
	Children []dbus.Variant
}

type itemProps struct {
	ID    int32
	Props map[string]dbus.Variant
}

type menuEvent struct {
	ID        int32
	EventID   string
	Data      dbus.Variant
	Timestamp uint32
}

// menu serves com.canonical.dbusmenu.
type menu struct {
	o    Options
	conn *dbus.Conn

	mu       sync.Mutex
	state    State
	revision uint32
}

func (m *menu) set(s State) {
	m.mu.Lock()
	m.state = s
	m.revision++
	rev := m.revision
	m.mu.Unlock()
	_ = m.conn.Emit(menuPath, menuIface+".LayoutUpdated", rev, int32(0))
}

// props returns an item's properties. Callers hold m.mu.
func (m *menu) props(id int32) map[string]dbus.Variant {
	v := dbus.MakeVariant
	switch id {
	case 0:
		return map[string]dbus.Variant{"children-display": v("submenu")}
	case idStatus:
		return map[string]dbus.Variant{"label": v(m.state.Status), "enabled": v(false)}
	case idSep1, idSep2:
		return map[string]dbus.Variant{"type": v("separator")}
	}
	if it, ok := idItems[id]; ok {
		return map[string]dbus.Variant{"label": v(menuLabels[it]), "enabled": v(!needsSignIn(it) || m.state.SignedIn)}
	}
	return nil
}

func (m *menu) node(id int32) menuItem {
	return menuItem{ID: id, Props: m.props(id), Children: []dbus.Variant{}}
}

func (m *menu) GetLayout(parentID, recursionDepth int32, propertyNames []string) (uint32, menuItem, *dbus.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if parentID != 0 {
		if m.props(parentID) == nil {
			return 0, menuItem{}, dbus.MakeFailedError(fmt.Errorf("no menu item %d", parentID))
		}
		return m.revision, m.node(parentID), nil
	}
	root := m.node(0)
	if recursionDepth != 0 {
		for id := idStatus; id <= idQuit; id++ {
			root.Children = append(root.Children, dbus.MakeVariant(m.node(id)))
		}
	}
	return m.revision, root, nil
}

func (m *menu) GetGroupProperties(ids []int32, propertyNames []string) ([]itemProps, *dbus.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(ids) == 0 {
		for id := int32(0); id <= idQuit; id++ {
			ids = append(ids, id)
		}
	}
	out := []itemProps{}
	for _, id := range ids {
		if p := m.props(id); p != nil {
			out = append(out, itemProps{id, p})
		}
	}
	return out, nil
}

func (m *menu) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.props(id)[name]
	if !ok {
		return dbus.Variant{}, dbus.MakeFailedError(fmt.Errorf("no property %q on menu item %d", name, id))
	}
	return v, nil
}

func (m *menu) Event(id int32, eventID string, data dbus.Variant, timestamp uint32) *dbus.Error {
	if it, ok := idItems[id]; ok && eventID == "clicked" {
		m.mu.Lock()
		enabled := !needsSignIn(it) || m.state.SignedIn
		m.mu.Unlock()
		if enabled {
			go m.o.OnClick(it)
		}
	}
	return nil
}

func (m *menu) EventGroup(events []menuEvent) ([]int32, *dbus.Error) {
	for _, e := range events {
		_ = m.Event(e.ID, e.EventID, e.Data, e.Timestamp)
	}
	return []int32{}, nil
}

func (m *menu) AboutToShow(id int32) (bool, *dbus.Error) {
	return false, nil
}

func (m *menu) AboutToShowGroup(ids []int32) ([]int32, []int32, *dbus.Error) {
	return []int32{}, []int32{}, nil
}

const itemXML = `<node>
 <interface name="org.kde.StatusNotifierItem">
  <property name="Category" type="s" access="read"/>
  <property name="Id" type="s" access="read"/>
  <property name="Title" type="s" access="read"/>
  <property name="Status" type="s" access="read"/>
  <property name="WindowId" type="i" access="read"/>
  <property name="IconName" type="s" access="read"/>
  <property name="IconThemePath" type="s" access="read"/>
  <property name="IconPixmap" type="a(iiay)" access="read"/>
  <property name="OverlayIconName" type="s" access="read"/>
  <property name="OverlayIconPixmap" type="a(iiay)" access="read"/>
  <property name="AttentionIconName" type="s" access="read"/>
  <property name="AttentionIconPixmap" type="a(iiay)" access="read"/>
  <property name="AttentionMovieName" type="s" access="read"/>
  <property name="ToolTip" type="(sa(iiay)ss)" access="read"/>
  <property name="ItemIsMenu" type="b" access="read"/>
  <property name="Menu" type="o" access="read"/>
  <method name="Activate"><arg name="x" type="i" direction="in"/><arg name="y" type="i" direction="in"/></method>
  <method name="SecondaryActivate"><arg name="x" type="i" direction="in"/><arg name="y" type="i" direction="in"/></method>
  <method name="ContextMenu"><arg name="x" type="i" direction="in"/><arg name="y" type="i" direction="in"/></method>
  <method name="Scroll"><arg name="delta" type="i" direction="in"/><arg name="orientation" type="s" direction="in"/></method>
  <signal name="NewIcon"/>
  <signal name="NewToolTip"/>
  <signal name="NewStatus"><arg name="status" type="s"/></signal>
 </interface>
 <interface name="org.freedesktop.DBus.Properties">
  <method name="Get"><arg name="interface" type="s" direction="in"/><arg name="property" type="s" direction="in"/><arg name="value" type="v" direction="out"/></method>
  <method name="GetAll"><arg name="interface" type="s" direction="in"/><arg name="props" type="a{sv}" direction="out"/></method>
 </interface>
</node>`

const menuXML = `<node>
 <interface name="com.canonical.dbusmenu">
  <property name="Version" type="u" access="read"/>
  <property name="TextDirection" type="s" access="read"/>
  <property name="Status" type="s" access="read"/>
  <property name="IconThemePath" type="as" access="read"/>
  <method name="GetLayout"><arg type="i" name="parentId" direction="in"/><arg type="i" name="recursionDepth" direction="in"/><arg type="as" name="propertyNames" direction="in"/><arg type="u" name="revision" direction="out"/><arg type="(ia{sv}av)" name="layout" direction="out"/></method>
  <method name="GetGroupProperties"><arg type="ai" name="ids" direction="in"/><arg type="as" name="propertyNames" direction="in"/><arg type="a(ia{sv})" name="properties" direction="out"/></method>
  <method name="GetProperty"><arg type="i" name="id" direction="in"/><arg type="s" name="name" direction="in"/><arg type="v" name="value" direction="out"/></method>
  <method name="Event"><arg type="i" name="id" direction="in"/><arg type="s" name="eventId" direction="in"/><arg type="v" name="data" direction="in"/><arg type="u" name="timestamp" direction="in"/></method>
  <method name="EventGroup"><arg type="a(isvu)" name="events" direction="in"/><arg type="ai" name="idErrors" direction="out"/></method>
  <method name="AboutToShow"><arg type="i" name="id" direction="in"/><arg type="b" name="needUpdate" direction="out"/></method>
  <method name="AboutToShowGroup"><arg type="ai" name="ids" direction="in"/><arg type="ai" name="updatesNeeded" direction="out"/><arg type="ai" name="idErrors" direction="out"/></method>
  <signal name="ItemsPropertiesUpdated"><arg type="a(ia{sv})" name="updatedProps"/><arg type="a(ias)" name="removedProps"/></signal>
  <signal name="LayoutUpdated"><arg type="u" name="revision"/><arg type="i" name="parent"/></signal>
  <signal name="ItemActivationRequested"><arg type="i" name="id"/><arg type="u" name="timestamp"/></signal>
 </interface>
</node>`

// showText uses zenity or kdialog when one is installed: talking to the
// desktop's toolkit directly would take a GUI library.
func showText(title, info, text string) error {
	var cmd *exec.Cmd
	if p, err := exec.LookPath("zenity"); err == nil {
		cmd = exec.Command(p, "--text-info", "--title="+title, "--font=monospace", "--width=640", "--height=520")
		cmd.Stdin = strings.NewReader(info + "\n\n" + text)
	} else if p, err := exec.LookPath("kdialog"); err == nil {
		cmd = exec.Command(p, "--title", title, "--msgbox", info+"\n\n"+text)
	} else {
		return ErrUnavailable
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
