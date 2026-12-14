package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func tarball(w io.Writer, files map[string]string) {
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: "owner-repo-abc/" + name, Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
}

func fakeGitHub(now time.Time) *httptest.Server {
	code := block("total", 24)
	repos := map[string]map[string]string{
		"tienda-web": {"README.md": "x", "package.json": `{"dependencies":{"react":"17.0.2","lodash":"4.17.15"}}`, "src/util.js": code, ".env": "K=1"},
		"bot-viejo":  {"bot.py": code, "requirements.txt": "requests==2.19.0\n", "config.json": "{\"a\":1,}"},
		"vacio-fork": {},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/user", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good" {
			w.WriteHeader(401)
			return
		}
		io.WriteString(w, `{"login":"luis"}`)
	})
	mux.HandleFunc("/user/repos", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]Repo{
			{Name: "tienda-web", FullName: "luis/tienda-web", PushedAt: now.AddDate(0, 0, -12), Branch: "main", SizeKB: 40},
			{Name: "bot-viejo", FullName: "luis/bot-viejo", PushedAt: now.AddDate(-2, 0, 0), Branch: "main", SizeKB: 12},
			{Name: "vacio-fork", FullName: "luis/vacio-fork", Fork: true, PushedAt: now, Branch: "main", SizeKB: 1},
		})
	})
	mux.HandleFunc("/repos/luis/", func(w http.ResponseWriter, r *http.Request) {
		tarball(w, repos[strings.Split(r.URL.Path, "/")[3]])
	})
	mux.HandleFunc("/npm/", func(w http.ResponseWriter, r *http.Request) {
		v := map[string]string{"react": "19.2.0", "lodash": "4.17.21"}[strings.Split(r.URL.Path, "/")[2]]
		io.WriteString(w, `{"version":"`+v+`"}`)
	})
	mux.HandleFunc("/pypi/", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"info":{"version":"2.32.3"}}`) })
	mux.HandleFunc("/osv", func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Queries []struct{ Package struct{ Name string } }
		}
		json.NewDecoder(r.Body).Decode(&q)
		var res []string
		for _, x := range q.Queries {
			if x.Package.Name == "lodash" {
				res = append(res, `{"vulns":[{"id":"GHSA-test-1"}]}`)
			} else {
				res = append(res, `{}`)
			}
		}
		io.WriteString(w, `{"results":[`+strings.Join(res, ",")+`]}`)
	})
	return httptest.NewServer(mux)
}

func fakeClient(url, token string) *Client {
	c := newClient(token)
	c.api, c.npm, c.pypi, c.osv = url, url+"/npm", url+"/pypi", url+"/osv"
	return c
}

func TestScanEndToEnd(t *testing.T) {
	now := time.Now()
	srv := fakeGitHub(now)
	defer srv.Close()
	rep, err := Scan(context.Background(), fakeClient(srv.URL, "good"), ScanOptions{}, func(int, int, string) {})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Repos) != 2 {
		t.Fatalf("forks must be skipped: %+v", rep.Repos)
	}
	for _, w := range []struct{ kind, sub string }{
		{KindDep, "react"}, {KindDep, "requests"}, {KindError, "GHSA-test-1"}, {KindError, ".env"},
		{KindError, "config.json"}, {KindDuplicate, "líneas repetidas"}, {KindImprove, "abandonado"},
	} {
		if !has(rep.Findings, w.kind, w.sub) {
			t.Errorf("missing %s %s", w.kind, w.sub)
		}
	}
}

func TestBadToken(t *testing.T) {
	srv := fakeGitHub(time.Now())
	defer srv.Close()
	if _, err := fakeClient(srv.URL, "bad").User(context.Background()); err == nil || !strings.Contains(err.Error(), "token") {
		t.Fatalf("got %v", err)
	}
}

func TestServerRejectsForeignRequests(t *testing.T) {
	app := newApp(t.TempDir(), "clave")
	h := app.routes()
	try := func(host, cookie, method, path string) int {
		r := httptest.NewRequest(method, "http://"+host+path, strings.NewReader("{}"))
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: "rr", Value: cookie})
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if c := try("127.0.0.1:5000", "", "GET", "/api/state"); c != 403 {
		t.Errorf("no cookie: %d", c)
	}
	if c := try("evil.example", "clave", "GET", "/api/state"); c != 403 {
		t.Errorf("dns rebinding: %d", c)
	}
	if c := try("127.0.0.1:5000", "clave", "GET", "/api/state"); c != 200 {
		t.Errorf("valid: %d", c)
	}
	if c := try("127.0.0.1:5000", "", "GET", "/?k=clave"); c != 303 {
		t.Errorf("entry link: %d", c)
	}
}

func TestIdle(t *testing.T) {
	a := newApp(t.TempDir(), "k")
	later := time.Now().Add(10 * time.Minute)
	if !a.idle(later) {
		t.Error("should exit with no tabs")
	}
	a.state.Scanning = true
	if a.idle(later) {
		t.Error("must not exit while scanning")
	}
}
