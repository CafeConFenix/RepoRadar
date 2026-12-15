package main

import (
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"hash/fnv"
	"path"
	"regexp"
	"strings"
	"time"
)

const (
	KindError     = "error"
	KindDuplicate = "duplicado"
	KindDep       = "dependencia"
	KindImprove   = "mejora"
)

type Repo struct {
	Name        string    `json:"name"`
	FullName    string    `json:"full_name"`
	Description string    `json:"description"`
	URL         string    `json:"html_url"`
	Branch      string    `json:"default_branch"`
	Language    string    `json:"language"`
	PushedAt    time.Time `json:"pushed_at"`
	Archived    bool      `json:"archived"`
	Fork        bool      `json:"fork"`
	Private     bool      `json:"private"`
	SizeKB      int       `json:"size"`
}

type Finding struct {
	Repo     string `json:"repo"`
	Kind     string `json:"kind"`
	Severity string `json:"severity"` // alta, media, baja
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	Path     string `json:"path"`
	Line     int    `json:"line"`
}

func daysSince(t, now time.Time) int { return int(now.Sub(t).Hours() / 24) }

func activity(r Repo, now time.Time) string {
	switch d := daysSince(r.PushedAt, now); {
	case r.Archived:
		return "archivado"
	case d > 365:
		return "abandonado"
	case d > 180:
		return "parado"
	}
	return "activo"
}

var codeExt = map[string]bool{".go": true, ".py": true, ".js": true, ".ts": true, ".jsx": true, ".tsx": true, ".java": true,
	".kt": true, ".cs": true, ".c": true, ".cpp": true, ".h": true, ".hpp": true, ".rs": true, ".php": true, ".rb": true,
	".swift": true, ".vue": true, ".svelte": true, ".dart": true, ".lua": true, ".sh": true, ".ps1": true}

// Ventana mínima de líneas significativas iguales para considerar código duplicado.
const dupWindow = 10

type location struct {
	file  string
	line  int
	index int // posición entre las líneas significativas del archivo
}

type dupIndex struct{ seen map[uint64]location }

func newDupIndex() *dupIndex { return &dupIndex{seen: map[uint64]location{}} }

type srcLine struct {
	text string
	n    int
}

func significant(content string) []srcLine {
	var out []srcLine
	for i, l := range strings.Split(content, "\n") {
		l = strings.Join(strings.Fields(l), " ")
		if len(l) < 4 {
			continue
		}
		skip := false
		for _, p := range []string{"//", "#", "/*", "*", "<!--", "import ", "from ", "using ", "use "} {
			if strings.HasPrefix(l, p) {
				skip = true
				break
			}
		}
		if !skip {
			out = append(out, srcLine{l, i + 1})
		}
	}
	return out
}

// Add indexa un archivo y devuelve los bloques que ya existían en otro sitio.
func (d *dupIndex) Add(repo, file, content string) []Finding {
	if !codeExt[strings.ToLower(path.Ext(file))] {
		return nil
	}
	lines := significant(content)
	me := repo + "/" + file
	var out []Finding
	start, end, origin := -1, -1, location{}
	flush := func() {
		if start < 0 {
			return
		}
		n := end - start + 1
		sev := "media"
		if n >= 40 {
			sev = "alta"
		}
		out = append(out, Finding{Repo: repo, Kind: KindDuplicate, Severity: sev, Path: file, Line: lines[start].n,
			Title:  fmt.Sprintf("%d líneas repetidas", n),
			Detail: fmt.Sprintf("Igual que %s (línea %d). Muévelo a una función o módulo compartido.", origin.file, origin.line)})
		start = -1
	}
	for i := 0; i+dupWindow <= len(lines); i++ {
		h := fnv.New64a()
		for _, l := range lines[i : i+dupWindow] {
			h.Write([]byte(l.text))
			h.Write([]byte{'\n'})
		}
		key := h.Sum64()
		prev, ok := d.seen[key]
		if !ok {
			d.seen[key] = location{me, lines[i].n, i}
			continue
		}
		// En el mismo archivo, solo cuenta una copia que empieza después
		// de terminar la ventana original; evita marcar solapamientos.
		if prev.file == me && i < prev.index+dupWindow {
			continue
		}
		{
			if start >= 0 && i <= end+1 && prev.file == origin.file {
				end = i + dupWindow - 1
				continue
			}
			if start >= 0 && i <= end {
				continue
			}
			flush()
			start, end, origin = i, i+dupWindow-1, prev
		}
	}
	flush()
	return out
}

var secrets = []struct {
	name string
	re   *regexp.Regexp
}{
	{"token de GitHub", regexp.MustCompile(`\b(ghp|gho|ghs)_[A-Za-z0-9]{36}\b|github_pat_[A-Za-z0-9_]{60,}`)},
	{"clave de acceso de AWS", regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{"clave privada", regexp.MustCompile(`-----BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY-----\r?\n[A-Za-z0-9+/]{20}`)},
	{"clave de API de Google", regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}\b`)},
	{"clave secreta de Stripe", regexp.MustCompile(`\bsk_live_[0-9A-Za-z]{24,}\b`)},
}

var conflictRe = regexp.MustCompile(`(?m)^<<<<<<< .+$`)
var todoRe = regexp.MustCompile(`(?m)(//|#|/\*|<!--)\s*(TODO|FIXME|HACK)\b`)

func lineOf(s string, idx int) int { return strings.Count(s[:idx], "\n") + 1 }

// checkFile busca errores comprobables sin ejecutar el código.
func checkFile(repo, file, content string) []Finding {
	var out []Finding
	add := func(sev, title, detail string, line int) {
		out = append(out, Finding{Repo: repo, Kind: KindError, Severity: sev, Title: title, Detail: detail, Path: file, Line: line})
	}
	base := path.Base(file)
	ext := strings.ToLower(path.Ext(file))

	if base == ".env" || base == ".env.local" || base == ".env.production" {
		add("alta", "Archivo de entorno subido al repositorio", "Sácalo con git rm --cached, añádelo a .gitignore y cambia las claves que contenga.", 0)
	}
	for _, s := range secrets {
		if m := s.re.FindStringIndex(content); m != nil {
			add("alta", "Posible "+s.name+" a la vista", "Revoca esta clave y cárgala desde una variable de entorno.", lineOf(content, m[0]))
		}
	}
	if m := conflictRe.FindStringIndex(content); m != nil && strings.Contains(content, "\n>>>>>>> ") {
		add("alta", "Conflicto de Git sin resolver", "Quedan marcas <<<<<<< y >>>>>>> en el archivo.", lineOf(content, m[0]))
	}
	switch ext {
	case ".go":
		if _, err := parser.ParseFile(token.NewFileSet(), file, content, parser.SkipObjectResolution); err != nil && !strings.Contains(file, "testdata/") {
			add("alta", "Error de sintaxis en Go", err.Error(), 0)
		}
	case ".json":
		// Estos archivos admiten comentarios, no son JSON estricto.
		jsonc := strings.HasPrefix(base, "tsconfig") || strings.HasPrefix(base, "jsconfig") || strings.Contains(file, ".vscode/") ||
			strings.Contains(file, ".devcontainer") || base == "devcontainer.json" || strings.HasPrefix(base, ".eslintrc")
		body := strings.TrimPrefix(content, "\ufeff")
		if !jsonc && strings.TrimSpace(body) != "" {
			var v any
			if err := json.Unmarshal([]byte(body), &v); err != nil {
				line := 0
				if se, ok := err.(*json.SyntaxError); ok {
					line = lineOf(body, int(min(se.Offset, int64(len(body)))))
				}
				add("media", "JSON mal formado", err.Error(), line)
			}
		}
	}
	return out
}

var testRe = regexp.MustCompile(`(?i)(^|/)(tests?|specs?|__tests__)/|_test\.|\.test\.|\.spec\.|(^|/)test_|Tests?\.(java|cs|kt)$`)

// suggestions propone mejoras de mantenimiento a partir de la lista de archivos.
func suggestions(r Repo, files []string) []Finding {
	var readme, license, ignore, tests, ci, vendored, code bool
	for _, f := range files {
		l := strings.ToLower(f)
		switch {
		case strings.HasPrefix(l, "readme"):
			readme = true
		case strings.HasPrefix(l, "license"), strings.HasPrefix(l, "licence"), strings.HasPrefix(l, "copying"):
			license = true
		case l == ".gitignore":
			ignore = true
		case strings.HasPrefix(l, ".github/workflows/"), l == ".gitlab-ci.yml":
			ci = true
		}
		if strings.Contains("/"+l, "/node_modules/") || strings.Contains("/"+l, "/__pycache__/") {
			vendored = true
		}
		if testRe.MatchString(f) {
			tests = true
		}
		if codeExt[path.Ext(l)] {
			code = true
		}
	}
	var out []Finding
	add := func(missing bool, sev, title, detail string) {
		if missing {
			out = append(out, Finding{Repo: r.Name, Kind: KindImprove, Severity: sev, Title: title, Detail: detail})
		}
	}
	add(vendored, "alta", "Carpetas generadas subidas al repositorio", "Quita node_modules o __pycache__ y añádelos a .gitignore.")
	add(!readme, "media", "Falta el README", "Explica qué hace el proyecto y cómo se ejecuta.")
	add(code && !tests, "media", "No hay pruebas", "Añade pruebas para las partes importantes.")
	add(code && !ignore, "baja", "Falta .gitignore", "Evita subir archivos temporales o secretos.")
	add(code && tests && !ci, "baja", "Las pruebas no se ejecutan solas", "Añade un flujo de GitHub Actions.")
	add(!license, "baja", "Falta la licencia", "Sin licencia nadie puede reutilizar el código legalmente.")
	add(r.Description == "", "baja", "Falta la descripción", "Añádela en la página del repositorio.")
	return out
}
