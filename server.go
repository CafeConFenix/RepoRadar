package main

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed web
var webFiles embed.FS

type Progress struct {
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Current string `json:"current"`
}

type Device struct {
	Code string `json:"code"`
	URL  string `json:"url"`
}

type State struct {
	User     string   `json:"user"`
	Scanning bool     `json:"scanning"`
	Progress Progress `json:"progress"`
	Report   *Report  `json:"report"`
	Error    string   `json:"error"`
	Device   *Device  `json:"device"`
}

type App struct {
	dir, key  string
	client    func(token string) *Client
	open      func(url string)
	mu        sync.Mutex
	state     State
	token     string
	cancel    context.CancelFunc
	stopLogin context.CancelFunc
	tabs      int
	opened    bool
	lastSeen  time.Time
	quit      chan struct{}
	quitOnce  sync.Once
}

func newApp(dir, key string) *App {
	a := &App{dir: dir, key: key, client: newClient, open: openBrowser, quit: make(chan struct{}), lastSeen: time.Now()}
	if data, err := os.ReadFile(a.file("informe.json")); err == nil {
		var saved struct {
			User   string  `json:"user"`
			Report *Report `json:"report"`
		}
		if json.Unmarshal(data, &saved) == nil {
			if t := loadToken(a.file("sesion.bin")); t != "" {
				a.token, a.state.User, a.state.Report = t, saved.User, saved.Report
			}
		}
	}
	if a.token == "" {
		if t := loadToken(a.file("sesion.bin")); t != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			a.login(ctx, t)
		}
	}
	return a
}

func (a *App) file(n string) string { return filepath.Join(a.dir, n) }

func (a *App) login(ctx context.Context, token string) error {
	user, err := a.client(token).User(ctx)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.token, a.state.User, a.state.Error, a.state.Device = token, user, "", nil
	return saveToken(a.file("sesion.bin"), token)
}

func (a *App) logout() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		a.cancel()
	}
	a.token, a.state = "", State{}
	os.Remove(a.file("sesion.bin"))
	os.Remove(a.file("informe.json"))
}

func (a *App) startScan(opt ScanOptions) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.Scanning || a.token == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.state.Scanning, a.state.Error, a.state.Progress = true, "", Progress{}
	client, user := a.client(a.token), a.state.User
	go func() {
		defer cancel()
		rep, err := Scan(ctx, client, opt, func(d, t int, c string) {
			a.mu.Lock()
			a.state.Progress = Progress{d, t, c}
			a.mu.Unlock()
		})
		a.mu.Lock()
		defer a.mu.Unlock()
		a.state.Scanning = false
		if a.state.User != user {
			return // se cerró la sesión mientras tanto
		}
		if err != nil {
			if !errors.Is(err, context.Canceled) {
				a.state.Error = err.Error()
			}
			return
		}
		a.state.Report = rep
		data, _ := json.Marshal(map[string]any{"user": user, "report": rep})
		os.WriteFile(a.file("informe.json"), data, 0o600)
	}()
}

// deviceLogin implementa el inicio de sesión de GitHub con código de un solo uso.
func (a *App) deviceLogin(clientID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	post := func(u string, form url.Values, v any) error {
		req, _ := http.NewRequestWithContext(ctx, "POST", u, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Accept", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return errors.New("sin conexión con GitHub")
		}
		defer res.Body.Close()
		return json.NewDecoder(res.Body).Decode(v)
	}
	var d struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
		URI        string `json:"verification_uri"`
		Interval   int    `json:"interval"`
	}
	err := post("https://github.com/login/device/code", url.Values{"client_id": {clientID}, "scope": {"repo"}}, &d)
	if err != nil || d.UserCode == "" {
		cancel()
		return errors.New("GitHub no acepta ese Client ID. Comprueba que la app tenga activado «Device Flow»")
	}
	a.mu.Lock()
	if a.stopLogin != nil {
		a.stopLogin()
	}
	a.stopLogin = cancel
	a.state.Device = &Device{d.UserCode, d.URI}
	a.mu.Unlock()
	go func() {
		defer cancel()
		wait := time.Duration(max(d.Interval, 5)) * time.Second
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			var t struct {
				Token string `json:"access_token"`
				Error string `json:"error"`
			}
			if post("https://github.com/login/oauth/access_token", url.Values{"client_id": {clientID},
				"device_code": {d.DeviceCode}, "grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}}, &t) != nil {
				continue
			}
			switch {
			case t.Token != "":
				if err := a.login(ctx, t.Token); err != nil {
					a.setError(err.Error())
				}
				return
			case t.Error == "slow_down":
				wait += 5 * time.Second
			case t.Error != "authorization_pending":
				a.setError("No se completó el inicio de sesión. Vuelve a intentarlo.")
				return
			}
		}
	}()
	return nil
}

func (a *App) setError(msg string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.state.Error, a.state.Device = msg, nil
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(webFiles, "web")
	mux.Handle("GET /", http.FileServerFS(static))
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		json.NewEncoder(w).Encode(a.state)
	})
	// Mientras haya una pestaña conectada aquí, el programa sigue vivo.
	mux.HandleFunc("GET /api/alive", func(w http.ResponseWriter, r *http.Request) {
		f, ok := w.(http.Flusher)
		if !ok {
			return
		}
		a.mu.Lock()
		a.tabs++
		a.opened = true
		a.mu.Unlock()
		defer func() {
			a.mu.Lock()
			a.tabs--
			a.lastSeen = time.Now()
			a.mu.Unlock()
		}()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("retry: 2000\n\n"))
		f.Flush()
		select {
		case <-r.Context().Done():
		case <-a.quit:
		}
	})
	post := func(p string, h func(body map[string]any) error) {
		mux.HandleFunc("POST "+p, func(w http.ResponseWriter, r *http.Request) {
			body := map[string]any{}
			json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body)
			if err := h(body); err != nil {
				w.WriteHeader(400)
				json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
				return
			}
			w.Write([]byte("{}"))
		})
	}
	str := func(b map[string]any, k string) string { s, _ := b[k].(string); return strings.TrimSpace(s) }
	post("/api/login", func(b map[string]any) error {
		if str(b, "token") == "" {
			return errors.New("Pega primero el token")
		}
		return a.login(context.Background(), str(b, "token"))
	})
	post("/api/device", func(b map[string]any) error { return a.deviceLogin(str(b, "clientId")) })
	post("/api/logout", func(map[string]any) error { a.logout(); return nil })
	post("/api/scan", func(b map[string]any) error {
		forks, _ := b["forks"].(bool)
		orgs, _ := b["orgs"].(bool)
		a.startScan(ScanOptions{forks, orgs})
		return nil
	})
	post("/api/cancel", func(map[string]any) error {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.cancel != nil {
			a.cancel()
		}
		return nil
	})
	post("/api/quit", func(map[string]any) error {
		time.AfterFunc(300*time.Millisecond, a.stop)
		return nil
	})
	return a.guard(mux)
}

func (a *App) stop() { a.quitOnce.Do(func() { close(a.quit) }) }

// guard deja pasar solo a la pestaña que abrió el programa.
func (a *App) guard(next http.Handler) http.Handler {
	eq := func(s string) bool { return subtle.ConstantTimeCompare([]byte(s), []byte(a.key)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil || host != "127.0.0.1" {
			http.Error(w, "prohibido", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/" && eq(r.URL.Query().Get("k")) {
			http.SetCookie(w, &http.Cookie{Name: "rr", Value: a.key, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		c, err := r.Cookie("rr")
		if err != nil || !eq(c.Value) {
			http.Error(w, "Abre RepoRadar desde su icono.", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// idle indica que ya no queda ninguna pestaña abierta. Nunca durante un análisis,
// porque el navegador puede suspender la pestaña mientras tanto.
func (a *App) idle(now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	wait := 45 * time.Second
	if !a.opened {
		wait = 3 * time.Minute // el navegador puede tardar en arrancar
	}
	return a.tabs == 0 && !a.state.Scanning && now.Sub(a.lastSeen) > wait
}
