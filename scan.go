package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

type ScanOptions struct {
	Forks bool `json:"forks"`
	Orgs  bool `json:"orgs"`
}

type RepoResult struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Language string `json:"language"`
	Branch   string `json:"branch"`
	Status   string `json:"status"`
	Days     int    `json:"days"`
	Private  bool   `json:"private"`
}

type Report struct {
	Finished time.Time    `json:"finished"`
	Repos    []RepoResult `json:"repos"`
	Findings []Finding    `json:"findings"`
	Notes    []string     `json:"notes"` // lo que no se pudo analizar
}

const (
	maxFile      = 400 << 10
	maxRepoText  = 40 << 20
	maxRepoKB    = 300 << 10
	maxDupByRepo = 25
)

var skipDirs = []string{"node_modules/", "vendor/", "dist/", "build/", "target/", "__pycache__/", ".git/", "third_party/", ".next/", "venv/"}

var lockNames = map[string]bool{"package-lock.json": true, "yarn.lock": true, "pnpm-lock.yaml": true, "composer.lock": true, "cargo.lock": true}

func skipped(p string) bool {
	for _, d := range skipDirs {
		if strings.HasPrefix(p, d) || strings.Contains(p, "/"+d) {
			return true
		}
	}
	return false
}

func wanted(p string) bool {
	base, ext := path.Base(p), strings.ToLower(path.Ext(p))
	if base == "package-lock.json" {
		return true
	}
	if lockNames[strings.ToLower(base)] || strings.Contains(base, ".min.") {
		return false
	}
	switch ext {
	case ".json", ".txt", ".toml", ".csproj", ".yml", ".yaml", ".config", ".properties", ".ini":
		return true
	}
	return codeExt[ext] || base == "go.mod" || strings.HasPrefix(base, ".env")
}

// readRepo descarga el repositorio en memoria: todas las rutas y el texto útil.
func readRepo(ctx context.Context, c *Client, r Repo) (names []string, text map[string]string, big []string, truncated bool, err error) {
	res, err := c.do(ctx, "GET", c.api+"/repos/"+r.FullName+"/tarball/"+r.Branch, nil, true)
	if err != nil {
		return
	}
	defer res.Body.Close()
	gz, err := gzip.NewReader(io.LimitReader(res.Body, 400<<20))
	if err != nil {
		return
	}
	text = map[string]string{}
	total := 0
	tr := tar.NewReader(gz)
	for {
		h, e := tr.Next()
		if e == io.EOF {
			return
		}
		if e != nil {
			err = e
			return
		}
		_, p, ok := strings.Cut(h.Name, "/") // quita la carpeta raíz
		if !ok || h.Typeflag != tar.TypeReg {
			continue
		}
		names = append(names, p)
		if h.Size > 20<<20 {
			big = append(big, fmt.Sprintf("%s (%d MB)", p, h.Size>>20))
		}
		limit := int64(maxFile)
		if path.Base(p) == "package-lock.json" {
			limit = 8 << 20
		}
		if skipped(p) || !wanted(p) || h.Size > limit {
			continue
		}
		if total+int(h.Size) > maxRepoText {
			truncated = true
			continue
		}
		b, e := io.ReadAll(tr)
		if e != nil {
			err = e
			return
		}
		if strings.IndexByte(string(b), 0) < 0 {
			total += len(b)
			text[p] = string(b)
		}
	}
}

// Scan analiza todos los repositorios del usuario.
func Scan(ctx context.Context, c *Client, opt ScanOptions, progress func(done, total int, current string)) (*Report, error) {
	progress(0, 0, "Buscando repositorios…")
	all, err := c.Repos(ctx, opt.Orgs)
	if err != nil {
		return nil, err
	}
	var repos []Repo
	for _, r := range all {
		if opt.Forks || !r.Fork {
			repos = append(repos, r)
		}
	}
	// El más antiguo primero: así el código copiado se señala en el repositorio más nuevo.
	sort.SliceStable(repos, func(i, j int) bool { return repos[i].PushedAt.Before(repos[j].PushedAt) })

	now := time.Now()
	rep := &Report{Repos: []RepoResult{}, Findings: []Finding{}, Notes: []string{}}
	dups := newDupIndex()
	type used struct {
		repo string
		dep  Dep
	}
	var deps []used

	for i, r := range repos {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		progress(i, len(repos), r.Name)
		status := activity(r, now)
		days := daysSince(r.PushedAt, now)
		rep.Repos = append(rep.Repos, RepoResult{r.Name, r.URL, r.Language, r.Branch, status, days, r.Private})
		if status == "abandonado" {
			rep.Findings = append(rep.Findings, Finding{Repo: r.Name, Kind: KindImprove, Severity: "media", Title: "Proyecto abandonado",
				Detail: fmt.Sprintf("Sin cambios desde hace %d días. Retómalo o archívalo en GitHub.", days)})
		}
		if r.Archived {
			continue
		}
		if r.SizeKB > maxRepoKB {
			rep.Notes = append(rep.Notes, r.Name+": no se analizó el código porque pesa más de 300 MB.")
			continue
		}
		names, text, big, truncated, err := readRepo(ctx, c, r)
		if errors.Is(err, errNotFound) {
			rep.Notes = append(rep.Notes, r.Name+": está vacío o no se puede descargar.")
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			rep.Notes = append(rep.Notes, r.Name+": "+err.Error())
			continue
		}
		if truncated {
			rep.Notes = append(rep.Notes, r.Name+": es muy grande y solo se analizó una parte.")
		}
		rep.Findings = append(rep.Findings, suggestions(r, names)...)
		for _, b := range big {
			rep.Findings = append(rep.Findings, Finding{Repo: r.Name, Kind: KindImprove, Severity: "media", Title: "Archivo muy grande", Detail: b + ". Usa Git LFS o sácalo del repositorio."})
		}
		paths := make([]string, 0, len(text))
		for p := range text {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		todos, dupCount := 0, 0
		for _, p := range paths {
			if path.Base(p) == "package-lock.json" {
				continue
			}
			sample := strings.Contains("/"+p, "/testdata/") || strings.Contains("/"+p, "/fixtures/")
			if !sample {
				rep.Findings = append(rep.Findings, checkFile(r.Name, p, text[p])...)
			}
			todos += len(todoRe.FindAllStringIndex(text[p], -1))
			for _, f := range dups.Add(r.Name, p, text[p]) {
				if dupCount++; dupCount <= maxDupByRepo {
					rep.Findings = append(rep.Findings, f)
				}
			}
		}
		// .env puede no haber entrado como texto, pero su presencia ya es un problema.
		if dupCount > maxDupByRepo {
			rep.Notes = append(rep.Notes, fmt.Sprintf("%s: hay %d bloques repetidos más que no se muestran.", r.Name, dupCount-maxDupByRepo))
		}
		if todos > 0 {
			rep.Findings = append(rep.Findings, Finding{Repo: r.Name, Kind: KindImprove, Severity: "baja", Title: fmt.Sprintf("%d tareas pendientes en el código", todos), Detail: "Revisa los comentarios TODO, FIXME y HACK."})
		}
		for _, d := range parseDeps(text) {
			deps = append(deps, used{r.Name, d})
		}
	}

	progress(len(repos), len(repos), "Comprobando dependencias…")
	latest := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 6)
	asked := map[string]bool{}
	failed := 0
	for _, u := range deps {
		key := u.dep.Eco + ":" + u.dep.Name
		if asked[key] {
			continue
		}
		asked[key] = true
		wg.Add(1)
		sem <- struct{}{}
		go func(d Dep) {
			defer wg.Done()
			defer func() { <-sem }()
			v, err := c.Latest(ctx, d)
			mu.Lock()
			defer mu.Unlock()
			if err != nil && !errors.Is(err, errNotFound) {
				failed++
			}
			latest[key] = v
		}(u.dep)
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if failed > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("No se pudo consultar la versión de %d paquetes.", failed))
	}
	var exact []used
	for _, u := range deps {
		v := latest[u.dep.Eco+":"+u.dep.Name]
		if v != "" && outdated(u.dep, v) {
			sev := "baja"
			if parts(v)[0] > parts(u.dep.Version)[0] {
				sev = "media"
			}
			rep.Findings = append(rep.Findings, Finding{Repo: u.repo, Kind: KindDep, Severity: sev, Path: u.dep.File,
				Title: u.dep.Name + " está anticuado", Detail: fmt.Sprintf("Usas %s y la última es %s (%s).", u.dep.Version, v, u.dep.Eco)})
		}
		if u.dep.Exact {
			exact = append(exact, u)
		}
	}
	list := make([]Dep, len(exact))
	for i, u := range exact {
		list[i] = u.dep
	}
	vulns, err := c.Vulnerable(ctx, list)
	if err != nil {
		rep.Notes = append(rep.Notes, "No se pudieron comprobar las vulnerabilidades: "+err.Error())
	}
	for i, ids := range vulns {
		if len(ids) == 0 {
			continue
		}
		u := exact[i]
		shown := strings.Join(ids[:min(3, len(ids))], ", ")
		rep.Findings = append(rep.Findings, Finding{Repo: u.repo, Kind: KindError, Severity: "alta", Path: u.dep.File,
			Title:  fmt.Sprintf("%s %s tiene fallos de seguridad conocidos", u.dep.Name, u.dep.Version),
			Detail: fmt.Sprintf("%d aviso(s): %s. Actualiza el paquete.", len(ids), shown)})
	}
	rank := map[string]int{"alta": 0, "media": 1, "baja": 2}
	sort.SliceStable(rep.Findings, func(i, j int) bool {
		a, b := rep.Findings[i], rep.Findings[j]
		if a.Severity != b.Severity {
			return rank[a.Severity] < rank[b.Severity]
		}
		return a.Repo < b.Repo
	})
	rep.Finished = now
	return rep, nil
}
