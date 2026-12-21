package connection

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

// A deflated frame is tiny on the wire, so the limit has to hold after
// decompression, not only on wire bytes.
func TestReadLimitAppliesAfterDecompression(t *testing.T) {
	results := make(chan error, 2)
	upgrader := websocket.Upgrader{EnableCompression: true, CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			results <- err
			return
		}
		sc := NewSafeConn(raw)
		defer sc.Close()
		sc.SetReadLimit(4096)
		if _, data, err := sc.ReadMessage(); err != nil || len(data) != 4096 {
			results <- errors.New("message at the limit was not accepted")
			return
		}
		_, _, err = sc.ReadMessage()
		results <- err
	}))
	defer server.Close()

	dialer := websocket.Dialer{EnableCompression: true}
	client, _, err := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.WriteMessage(websocket.TextMessage, bytes.Repeat([]byte("a"), 4096)); err != nil {
		t.Fatal(err)
	}
	// 8 MiB of zeros deflates to a few KiB.
	// The server may close mid-write once the limit is passed.
	_ = client.WriteMessage(websocket.TextMessage, make([]byte, 8<<20))
	if err := <-results; !errors.Is(err, ErrMessageTooBig) {
		t.Fatalf("expected ErrMessageTooBig, got %v", err)
	}
}
