package engine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func dying(t *testing.T) *conn {
	t.Helper()
	upgrade := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrade.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		_, _, _ = ws.ReadMessage()
		_ = ws.Close()
	}))
	t.Cleanup(srv.Close)
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	return newConn(ws)
}

func TestARequestFailsWhenTheEngineDiesBeforeAnswering(t *testing.T) {
	c := dying(t)
	go func() { _ = c.read() }()
	done := make(chan error, 1)
	go func() {
		_, err := c.request(context.Background(), "", "Target.createTarget", nil)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the request succeeded on a dead connection")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the request is still waiting on a dead connection")
	}
}

func TestARequestOnAClosedConnectionFailsAtOnce(t *testing.T) {
	c := dying(t)
	c.close()
	_, err := c.request(context.Background(), "", "Target.createTarget", nil)
	if !errors.Is(err, errClosed) {
		t.Fatalf("err %v", err)
	}
}
