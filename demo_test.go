package main

import (
	"net"
	"net/http"
	"os"
	"testing"
	"time"
)

// Solo para revisar la interfaz con datos simulados: RR_DEMO=1 go test -run Demo
func TestDemoServer(t *testing.T) {
	if os.Getenv("RR_DEMO") == "" {
		t.Skip()
	}
	gh := fakeGitHub(time.Now())
	app := newApp(t.TempDir(), "demo")
	app.client = func(tok string) *Client { return fakeClient(gh.URL, tok) }
	ln, _ := net.Listen("tcp", "127.0.0.1:8765")
	go http.Serve(ln, app.routes())
	<-app.quit
}
