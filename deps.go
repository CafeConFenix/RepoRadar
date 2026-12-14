package main

import (
	"encoding/json"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type Dep struct {
	Eco, Name, Version, File string
	Exact                    bool
}

var (
	verRe   = regexp.MustCompile(`\d+(\.\d+)*`)
	exactRe = regexp.MustCompile(`^v?=?=?\d+\.\d+\.\d+([-+][\w.]+)?$`)
	pyRe    = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)\s*(\[[^\]]*\])?\s*(==|>=|~=)\s*([0-9][0-9A-Za-z.]*)`)
	goReqRe = regexp.MustCompile(`^(?:require\s+)?([\w.\-]+\.[\w.\-]+/\S+)\s+v(\S+)`)
	cargoRe = regexp.MustCompile(`^([\w-]+)\s*=\s*(?:"([^"]+)"|\{.*?version\s*=\s*"([^"]+)")`)
	nugetRe = regexp.MustCompile(`<PackageReference\s+Include="([^"]+)"\s+Version="([^"]+)"`)
)

// parseDeps lee los manifiestos de un repositorio (ruta -> contenido).
func parseDeps(files map[string]string) []Dep {
	var out []Dep
	seen := map[string]bool{}
	add := func(d Dep) {
		key := d.Eco + ":" + d.Name
		if d.Version != "" && !seen[key] {
			seen[key] = true
			out = append(out, d)
		}
	}
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		body := files[p]
		base := path.Base(p)
		switch {
		case base == "package.json":
			var pkg struct {
				Dependencies    map[string]string `json:"dependencies"`
				DevDependencies map[string]string `json:"devDependencies"`
			}
			var lock struct {
				Packages map[string]struct {
					Version string `json:"version"`
				} `json:"packages"`
			}
			json.Unmarshal([]byte(body), &pkg)
			json.Unmarshal([]byte(files[path.Join(path.Dir(p), "package-lock.json")]), &lock)
			for _, group := range []map[string]string{pkg.Dependencies, pkg.DevDependencies} {
				for name, spec := range group {
					if strings.ContainsAny(spec, ":/") || verRe.FindString(spec) == "" {
						continue // rutas locales, git, workspaces, "latest"
					}
					if v := lock.Packages["node_modules/"+name].Version; v != "" {
						add(Dep{"npm", name, v, p, true})
					} else {
						add(Dep{"npm", name, verRe.FindString(spec), p, exactRe.MatchString(spec)})
					}
				}
			}
		case strings.HasPrefix(base, "requirements") && strings.HasSuffix(base, ".txt"):
			for _, l := range strings.Split(body, "\n") {
				if m := pyRe.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
					add(Dep{"PyPI", m[1], m[4], p, m[3] == "=="})
				}
			}
		case base == "go.mod":
			for _, l := range strings.Split(body, "\n") {
				if m := goReqRe.FindStringSubmatch(strings.TrimSpace(l)); m != nil && !strings.Contains(l, "// indirect") {
					add(Dep{"Go", m[1], m[2], p, true})
				}
			}
		case base == "Cargo.toml":
			in := false
			for _, l := range strings.Split(body, "\n") {
				l = strings.TrimSpace(l)
				if strings.HasPrefix(l, "[") {
					in = strings.HasSuffix(l, "dependencies]")
				} else if m := cargoRe.FindStringSubmatch(l); in && m != nil {
					spec := m[2] + m[3]
					add(Dep{"crates.io", m[1], verRe.FindString(spec), p, strings.HasPrefix(spec, "=")})
				}
			}
		case strings.HasSuffix(base, ".csproj"):
			for _, m := range nugetRe.FindAllStringSubmatch(body, -1) {
				add(Dep{"NuGet", m[1], verRe.FindString(m[2]), p, true})
			}
		case base == "composer.json":
			var pkg struct {
				Require    map[string]string `json:"require"`
				RequireDev map[string]string `json:"require-dev"`
			}
			json.Unmarshal([]byte(body), &pkg)
			for _, group := range []map[string]string{pkg.Require, pkg.RequireDev} {
				for name, spec := range group {
					if strings.Contains(name, "/") {
						add(Dep{"Packagist", name, verRe.FindString(spec), p, exactRe.MatchString(spec)})
					}
				}
			}
		}
	}
	return out
}

func parts(v string) [3]int {
	var p [3]int
	for i, s := range strings.SplitN(verRe.FindString(v), ".", 4) {
		if i < 3 {
			p[i], _ = strconv.Atoi(s)
		}
	}
	return p
}

// outdated: una versión fijada está anticuada si hay cualquier versión posterior;
// un rango solo si la última queda fuera (cambio de versión mayor).
func outdated(d Dep, latest string) bool {
	c, l := parts(d.Version), parts(latest)
	newer := false
	for i := range c {
		if c[i] != l[i] {
			newer = l[i] > c[i]
			break
		}
	}
	if !newer || d.Exact {
		return newer
	}
	if c[0] == 0 {
		return l[0] > 0 || l[1] > c[1]
	}
	return l[0] > c[0]
}
