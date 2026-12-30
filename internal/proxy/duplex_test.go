package proxy

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A gateway may start to answer before it has the whole request. The rest of
// the request must still reach it, and the answer must not be cut off.
func TestAnswerBeforeRequestEnds(t *testing.T) {
	e := newEnv(t)
	e.mustOK("/v1/messages", nil) // sign in first
	got := make(chan string, 1)
	e.handle = func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).EnableFullDuplex()
		_, _ = io.WriteString(w, "data: first\n")
		w.(http.Flusher).Flush()
		body, _ := io.ReadAll(r.Body)
		got <- string(body)
		_, _ = io.WriteString(w, "data: second\n")
	}

	addr := strings.TrimPrefix(e.url, "http://")
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.WriteString(conn, "POST /v1/messages HTTP/1.1\r\nHost: "+addr+
		"\r\nAuthorization: Bearer "+testKey+"\r\nContent-Length: 10\r\n\r\n01234")
	// The other half follows once the answer has begun, or after a moment if
	// the proxy holds the answer back.
	r := bufio.NewReader(conn)
	_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
	if _, err := r.Peek(1); err != nil {
		t.Errorf("no answer before the request ended: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.WriteString(conn, "56789")

	resp, err := http.ReadResponse(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(resp.Body)
	if err != nil || string(answer) != "data: first\ndata: second\n" {
		t.Errorf("answer %q, %v", answer, err)
	}
	if body := <-got; body != "0123456789" {
		t.Errorf("the gateway got the request %q", body)
	}
}
