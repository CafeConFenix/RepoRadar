// RepoRadar analiza tus repositorios de GitHub desde el navegador, en local.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"
)

func main() {
	debug.SetGCPercent(50) // prioriza poca memoria

	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "RepoRadar")
	os.MkdirAll(dir, 0o700)

	// Si ya está abierto, solo se abre otra pestaña.
	running := filepath.Join(dir, "activo.url")
	if old, err := os.ReadFile(running); err == nil {
		c := http.Client{Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		if res, err := c.Get(string(old)); err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusSeeOther {
				openBrowser(string(old))
				return
			}
		}
	}

	secret := make([]byte, 24)
	rand.Read(secret)
	app := newApp(dir, hex.EncodeToString(secret))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fatal("No se pudo iniciar RepoRadar: " + err.Error())
	}
	url := "http://" + ln.Addr().String() + "/?k=" + app.key
	os.WriteFile(running, []byte(url), 0o600)
	defer os.Remove(running)

	go http.Serve(ln, app.routes())
	app.open(url)

	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-app.quit:
			return
		case now := <-tick.C:
			if app.idle(now) {
				return
			}
		}
	}
}
