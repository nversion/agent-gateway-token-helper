package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nversion/agent-gateway-token-helper/internal/config"
	"github.com/nversion/agent-gateway-token-helper/internal/oidctest"
	"github.com/nversion/agent-gateway-token-helper/internal/store"
	"github.com/nversion/agent-gateway-token-helper/internal/tokens"
)

func TestWriteDecodedFile(t *testing.T) {
	home := t.TempDir()
	cfg, err := config.Load(config.Sources{
		Flags: map[string]string{"issuer": "https://issuer.example", "client-id": "c", "store": "file"},
		Getenv: func(k string) string {
			if k == "AGW_HOME" {
				return home
			}
			return ""
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.Store, cfg.Dirs.State)
	if err != nil {
		t.Fatal(err)
	}
	m := &tokens.Manager{Config: cfg, Store: st}
	path := filepath.Join(t.TempDir(), "decoded-token.json")

	if err := writeDecodedFile(m, path); err == nil {
		t.Fatal("no error without a stored token")
	}

	p := oidctest.Start(t, oidctest.Options{})
	raw := p.Sign(map[string]any{"sub": "alice", "email": "alice@example.com", "exp": time.Now().Add(time.Hour).Unix()})
	if err := st.Set(cfg.Key(), &store.Entry{IDToken: raw, Subject: "alice", Expiry: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	// A file left behind with wider permissions is replaced, not reused.
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeDecodedFile(m, path); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Header  map[string]any `json:"header"`
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("%v in %s", err, b)
	}
	if got.Payload["email"] != "alice@example.com" || got.Header["alg"] == nil {
		t.Errorf("decoded %s", b)
	}
	if sig := raw[strings.LastIndex(raw, ".")+1:]; strings.Contains(string(b), sig) {
		t.Error("the file contains the signature")
	}
	if fi, err := os.Stat(path); err != nil {
		t.Fatal(err)
	} else if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", fi.Mode().Perm())
	}
}
