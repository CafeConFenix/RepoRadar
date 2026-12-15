package main

import (
	"strings"
	"testing"
	"time"
)

func has(fs []Finding, kind, sub string) bool {
	for _, f := range fs {
		if f.Kind == kind && strings.Contains(f.Title+" "+f.Detail+" "+f.Path, sub) {
			return true
		}
	}
	return false
}

func TestAbandonment(t *testing.T) {
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		days     int
		archived bool
		want     string
	}{{10, false, "activo"}, {200, false, "parado"}, {500, false, "abandonado"}, {500, true, "archivado"}}
	for _, c := range cases {
		got := activity(Repo{PushedAt: now.AddDate(0, 0, -c.days), Archived: c.archived}, now)
		if got != c.want {
			t.Errorf("days=%d archived=%v: got %s want %s", c.days, c.archived, got, c.want)
		}
	}
}

func block(prefix string, n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		b.WriteString(prefix + " := computeSomething(value, " + strings.Repeat("x", i+1) + ")\n")
	}
	return b.String()
}

func TestDuplicatesAcrossReposMergedIntoOneFinding(t *testing.T) {
	d := newDupIndex()
	code := block("total", 20)
	if got := d.Add("uno", "a.go", "package a\n"+code); len(got) != 0 {
		t.Fatalf("first file should not be duplicate: %v", got)
	}
	got := d.Add("dos", "b.go", "package b\n\n// comentario\n"+code)
	if len(got) != 1 || !has(got, KindDuplicate, "uno/a.go") {
		t.Fatalf("want one merged duplicate, got %+v", got)
	}
}

func TestDuplicatesWithinSameFile(t *testing.T) {
	d := newDupIndex()
	code := block("total", 20)
	got := d.Add("uno", "a.go", "package a\\n"+code+"\\n// segunda copia\\n"+code)
	if len(got) != 1 || !has(got, KindDuplicate, "a.go") {
		t.Fatalf("want one duplicate finding in the same file, got %+v", got)
	}
	if !strings.Contains(got[0].Detail, "a.go") {
		t.Fatalf("finding should point to its origin, got %+v", got[0])
	}
}

func TestShortRepetitionIsIgnored(t *testing.T) {
	d := newDupIndex()
	d.Add("uno", "a.go", block("v", 5))
	if got := d.Add("uno", "b.go", block("v", 5)); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestCodeProblems(t *testing.T) {
	token := "ghp_" + strings.Repeat("a1B2", 9)
	files := map[string]string{
		"main.go":       "package main\nfunc main( {\n",
		"data.json":     "{\"a\":1,}",
		"tsconfig.json": "{ // comentario\n}",
		"cfg.py":        "TOKEN = '" + token + "'\n",
		"m.js":          "<<<<<<< HEAD\nlet a\n=======\nlet b\n>>>>>>> rama\n",
		".env":          "PASS=1\n",
		".env.example":  "PASS=\n",
	}
	var fs []Finding
	for p, c := range files {
		fs = append(fs, checkFile("r", p, c)...)
	}
	for _, p := range []string{"main.go", "data.json", "cfg.py", "m.js"} {
		if !has(fs, KindError, p) {
			t.Errorf("missing error for %s", p)
		}
	}
	if has(fs, KindError, "tsconfig.json") || has(fs, KindError, ".env.example") {
		t.Errorf("false positive: %+v", fs)
	}
	for _, f := range fs {
		if strings.Contains(f.Title+f.Detail, token) {
			t.Error("secret must never be copied into the report")
		}
	}
}

func TestSuggestions(t *testing.T) {
	fs := suggestions(Repo{Name: "r"}, []string{"main.py"})
	for _, w := range []string{"README", "licencia", ".gitignore", "pruebas", "descripción"} {
		if !has(fs, KindImprove, w) {
			t.Errorf("missing %s", w)
		}
	}
	ok := suggestions(Repo{Name: "r", Description: "d"}, []string{"README.md", "LICENSE", ".gitignore", "tests/test_a.py", ".github/workflows/ci.yml", "main.py"})
	if len(ok) != 0 {
		t.Errorf("unexpected %+v", ok)
	}
}

func TestParseManifests(t *testing.T) {
	deps := parseDeps(map[string]string{
		"package.json":      `{"dependencies":{"react":"^17.0.0","local":"file:../x"},"devDependencies":{"vite":"4.0.0"}}`,
		"package-lock.json": `{"packages":{"node_modules/react":{"version":"17.0.2"}}}`,
		"requirements.txt":  "requests==2.19.0\n# x\nflask>=2.0 ; python_version>'3'\n-r other.txt\n",
		"go.mod":            "module x\nrequire (\n\tgithub.com/a/b v1.2.0\n\tgithub.com/c/d v0.1.0 // indirect\n)\n",
		"Cargo.toml":        "[dependencies]\nserde = \"1.0.1\"\ntokio = { version = \"0.2\", features=[\"full\"] }\n[package]\nname=\"x\"\n",
		"app/x.csproj":      `<Project><ItemGroup><PackageReference Include="Newtonsoft.Json" Version="9.0.1" /></ItemGroup></Project>`,
		"composer.json":     `{"require":{"php":">=8","monolog/monolog":"^1.0"}}`,
	})
	got := map[string]Dep{}
	for _, d := range deps {
		got[d.Eco+":"+d.Name] = d
	}
	want := map[string]string{"npm:react": "17.0.2", "npm:vite": "4.0.0", "PyPI:requests": "2.19.0", "PyPI:flask": "2.0",
		"Go:github.com/a/b": "1.2.0", "crates.io:serde": "1.0.1", "crates.io:tokio": "0.2", "NuGet:Newtonsoft.Json": "9.0.1", "Packagist:monolog/monolog": "1.0"}
	for k, v := range want {
		if got[k].Version != v {
			t.Errorf("%s: got %q want %q", k, got[k].Version, v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %d deps: %+v", len(got), got)
	}
	if !got["npm:react"].Exact || got["PyPI:flask"].Exact {
		t.Error("exactness wrong")
	}
}

func TestOutdated(t *testing.T) {
	cases := []struct {
		cur    string
		exact  bool
		latest string
		want   bool
	}{{"1.0.0", true, "1.0.1", true}, {"1.0.0", false, "1.9.0", false}, {"1.0.0", false, "2.0.0", true},
		{"0.2", false, "0.9.0", true}, {"2.0.0", true, "2.0.0", false}, {"3.0.0", true, "2.0.0", false}, {"2.0", true, "2.0.0", false}}
	for _, c := range cases {
		if got := outdated(Dep{Version: c.cur, Exact: c.exact}, c.latest); got != c.want {
			t.Errorf("%s->%s exact=%v got %v", c.cur, c.latest, c.exact, got)
		}
	}
}
