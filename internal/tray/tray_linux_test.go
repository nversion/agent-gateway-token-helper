package tray

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// startBus runs a private session bus and points the process at it. The
// test is skipped where dbus-daemon is not installed.
func startBus(t *testing.T) {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon not installed")
	}
	cmd := exec.Command(daemon, "--session", "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	addr, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(addr))
}

// watcher plays the panel's StatusNotifierWatcher.
type watcher struct{ registered chan string }

func (w *watcher) RegisterStatusNotifierItem(service string) *dbus.Error {
	w.registered <- service
	return nil
}

func TestStatusNotifierItem(t *testing.T) {
	startBus(t)
	panel, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = panel.Close() }()

	updates := make(chan State)
	clicks := make(chan Item, 4)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Options{
			Title:   "Agent Gateway proxy",
			Updates: updates,
			Initial: State{Icon: IconSignInRequired, Status: "Not signed in"},
			OnClick: func(it Item) { clicks <- it },
			Logf:    t.Logf,
		})
	}()

	// The watcher starts after the item, as when a panel restarts.
	time.Sleep(200 * time.Millisecond)
	w := &watcher{registered: make(chan string, 4)}
	if err := panel.Export(w, watcherPath, watcherName); err != nil {
		t.Fatal(err)
	}
	if _, err := panel.RequestName(watcherName, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	var service string
	select {
	case service = <-w.registered:
	case <-time.After(5 * time.Second):
		t.Fatal("the item did not register with a watcher that started later")
	}

	obj := panel.Object(service, itemPath)
	v, err := obj.GetProperty(itemIface + ".IconPixmap")
	if err != nil {
		t.Fatal(err)
	}
	if pm, ok := v.Value().([][]any); !ok || len(pm) == 0 {
		t.Fatalf("IconPixmap %v", v)
	}
	if v, err := obj.GetProperty(itemIface + ".Menu"); err != nil || v.Value() != menuPath {
		t.Fatalf("Menu %v, %v", v, err)
	}

	layout := func() []string {
		t.Helper()
		var rev uint32
		var root menuItem
		call := panel.Object(service, menuPath).Call(menuIface+".GetLayout", 0, int32(0), int32(-1), []string{})
		if err := call.Store(&rev, &root); err != nil {
			t.Fatal(err)
		}
		var labels []string
		for _, c := range root.Children {
			var it menuItem
			if err := dbus.Store([]any{c.Value()}, &it); err != nil {
				t.Fatal(err)
			}
			label, _ := it.Props["label"].Value().(string)
			if en, ok := it.Props["enabled"].Value().(bool); ok && !en {
				label += " (disabled)"
			}
			labels = append(labels, label)
		}
		return labels
	}
	if got := strings.Join(layout(), "|"); got != "Not signed in (disabled)||Sign in|Sign out (disabled)|Show decoded token (disabled)|Open log||Quit" {
		t.Fatalf("menu %q", got)
	}

	if err := panel.AddMatchSignal(dbus.WithMatchObjectPath(menuPath), dbus.WithMatchMember("LayoutUpdated")); err != nil {
		t.Fatal(err)
	}
	sigs := make(chan *dbus.Signal, 8)
	panel.Signal(sigs)
	updates <- State{Icon: IconSignedIn, Status: "Signed in as alice@example.com", SignedIn: true}
	select {
	case <-sigs:
	case <-time.After(5 * time.Second):
		t.Fatal("no LayoutUpdated after a state change")
	}
	if got := layout(); got[0] != "Signed in as alice@example.com (disabled)" || got[3] != "Sign out" || got[4] != "Show decoded token" {
		t.Fatalf("menu after update %q", got)
	}

	call := panel.Object(service, menuPath).Call(menuIface+".Event", 0, idQuit, "clicked", dbus.MakeVariant(""), uint32(0))
	if call.Err != nil {
		t.Fatal(call.Err)
	}
	select {
	case it := <-clicks:
		if it != ItemQuit {
			t.Fatalf("click %v, want Quit", it)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no click")
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestNoSessionBus(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/bus")
	if _, err := os.Stat("/nonexistent"); err == nil {
		t.Skip("unexpected /nonexistent")
	}
	err := Run(context.Background(), Options{Updates: make(chan State)})
	if err != ErrUnavailable {
		t.Fatalf("Run without a bus: %v, want ErrUnavailable", err)
	}
}
