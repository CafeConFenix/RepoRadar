package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Client habla con GitHub y con los registros públicos de paquetes.
type Client struct {
	token string
	http  *http.Client
	// Direcciones sustituibles en las pruebas.
	api, npm, pypi, goproxy, crates, nuget, packagist, osv string
}

func newClient(token string) *Client {
	return &Client{token: token, http: &http.Client{Timeout: 5 * time.Minute},
		api: "https://api.github.com", npm: "https://registry.npmjs.org", pypi: "https://pypi.org/pypi",
		goproxy: "https://proxy.golang.org", crates: "https://crates.io/api/v1/crates",
		nuget: "https://api.nuget.org/v3-flatcontainer", packagist: "https://repo.packagist.org/p2",
		osv: "https://api.osv.dev/v1/querybatch"}
}

var errNotFound = errors.New("no encontrado")

func (c *Client) do(ctx context.Context, method, u string, body []byte, github bool) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "RepoRadar/1.0")
	if github { // el token solo viaja a GitHub
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Accept", "application/vnd.github+json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("sin conexión con %s", req.URL.Host)
	}
	if res.StatusCode < 300 {
		return res, nil
	}
	defer res.Body.Close()
	switch {
	case github && res.StatusCode == 401:
		return nil, errors.New("GitHub no acepta el token. Crea uno nuevo y vuelve a entrar")
	case github && (res.StatusCode == 403 || res.StatusCode == 429) && res.Header.Get("X-RateLimit-Remaining") == "0":
		return nil, errors.New("has llegado al límite de consultas de GitHub. Espera una hora y repite")
	case res.StatusCode == 404 || res.StatusCode == 409 || res.StatusCode == 410:
		return nil, errNotFound
	}
	return nil, fmt.Errorf("%s respondió %d", req.URL.Host, res.StatusCode)
}

func (c *Client) getJSON(ctx context.Context, u string, github bool, v any) error {
	res, err := c.do(ctx, "GET", u, nil, github)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	return json.NewDecoder(io.LimitReader(res.Body, 30<<20)).Decode(v)
}

func (c *Client) User(ctx context.Context) (string, error) {
	var u struct {
		Login string `json:"login"`
	}
	err := c.getJSON(ctx, c.api+"/user", true, &u)
	return u.Login, err
}

func (c *Client) Repos(ctx context.Context, orgs bool) ([]Repo, error) {
	aff := "owner"
	if orgs {
		aff = "owner,collaborator,organization_member"
	}
	var all []Repo
	for page := 1; page <= 30; page++ {
		var batch []Repo
		if err := c.getJSON(ctx, fmt.Sprintf("%s/user/repos?affiliation=%s&sort=pushed&per_page=100&page=%d", c.api, aff, page), true, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < 100 {
			break
		}
	}
	return all, nil
}

var stableRe = regexp.MustCompile(`^v?\d+(\.\d+)*$`)

// Latest devuelve la última versión publicada de un paquete.
func (c *Client) Latest(ctx context.Context, d Dep) (string, error) {
	switch d.Eco {
	case "npm":
		var r struct{ Version string }
		err := c.getJSON(ctx, c.npm+"/"+d.Name+"/latest", false, &r)
		return r.Version, err
	case "PyPI":
		var r struct{ Info struct{ Version string } }
		err := c.getJSON(ctx, c.pypi+"/"+url.PathEscape(d.Name)+"/json", false, &r)
		return r.Info.Version, err
	case "Go":
		var esc strings.Builder
		for _, r := range d.Name {
			if unicode.IsUpper(r) {
				esc.WriteByte('!')
			}
			esc.WriteRune(unicode.ToLower(r))
		}
		var r struct{ Version string }
		err := c.getJSON(ctx, c.goproxy+"/"+esc.String()+"/@latest", false, &r)
		return strings.TrimPrefix(r.Version, "v"), err
	case "crates.io":
		var r struct {
			Crate struct {
				Max string `json:"max_stable_version"`
			}
		}
		err := c.getJSON(ctx, c.crates+"/"+d.Name, false, &r)
		return r.Crate.Max, err
	case "NuGet":
		var r struct{ Versions []string }
		err := c.getJSON(ctx, c.nuget+"/"+strings.ToLower(d.Name)+"/index.json", false, &r)
		for i := len(r.Versions) - 1; i >= 0; i-- {
			if stableRe.MatchString(r.Versions[i]) {
				return r.Versions[i], err
			}
		}
		return "", err
	case "Packagist":
		var r struct {
			Packages map[string][]struct{ Version string }
		}
		err := c.getJSON(ctx, c.packagist+"/"+d.Name+".json", false, &r)
		for _, v := range r.Packages[d.Name] {
			if stableRe.MatchString(v.Version) {
				return strings.TrimPrefix(v.Version, "v"), err
			}
		}
		return "", err
	}
	return "", errNotFound
}

// Vulnerable consulta OSV y devuelve los avisos de cada dependencia.
func (c *Client) Vulnerable(ctx context.Context, deps []Dep) ([][]string, error) {
	type pkg struct {
		Name      string `json:"name"`
		Ecosystem string `json:"ecosystem"`
	}
	type query struct {
		Package pkg    `json:"package"`
		Version string `json:"version"`
	}
	out := make([][]string, len(deps))
	for from := 0; from < len(deps); from += 500 {
		to := min(from+500, len(deps))
		var qs []query
		for _, d := range deps[from:to] {
			v := d.Version
			if d.Eco == "Go" {
				v = strings.TrimSuffix(v, "+incompatible")
			}
			qs = append(qs, query{pkg{d.Name, d.Eco}, v})
		}
		body, _ := json.Marshal(map[string]any{"queries": qs})
		res, err := c.do(ctx, "POST", c.osv, body, false)
		if err != nil {
			return out, err
		}
		var r struct {
			Results []struct{ Vulns []struct{ ID string } }
		}
		err = json.NewDecoder(res.Body).Decode(&r)
		res.Body.Close()
		if err != nil {
			return out, err
		}
		for i, x := range r.Results {
			for _, v := range x.Vulns {
				if from+i < len(out) {
					out[from+i] = append(out[from+i], v.ID)
				}
			}
		}
	}
	return out, nil
}
