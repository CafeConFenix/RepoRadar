"use strict";
const $ = id => document.getElementById(id);
const KINDS = [["", "Todo"], ["error", "Errores"], ["duplicado", "Duplicado"], ["dependencia", "Dependencias"], ["mejora", "Mejoras"]];
const SVG = "http://www.w3.org/2000/svg";
const params = new URLSearchParams(location.hash.slice(1));
let state = {}, kind = params.get("tipo") || "", repo = params.get("repo") || "", drawn = "";

function el(tag, props = {}, ...children) {
  const n = document.createElement(tag);
  Object.assign(n, props);
  n.append(...children);
  return n;
}

async function api(path, body) {
  const res = await fetch("/api/" + path, body === undefined ? {} : { method: "POST", body: JSON.stringify(body) });
  const data = await res.json();
  if (!res.ok) throw new Error(data.error);
  return data;
}

function toast(msg) {
  $("toast").textContent = msg;
  clearTimeout(toast.t);
  toast.t = setTimeout(() => ($("toast").textContent = ""), 2200);
}

const findings = () => (state.report?.findings || []).filter(f => (!kind || f.kind === kind) && (!repo || f.repo === repo));

function place(f) { return f.path ? f.path + (f.line ? ":" + f.line : "") : ""; }

function line(f) {
  const where = place(f) ? ` (${place(f)})` : "";
  return `- [ ] [${f.severity}] ${f.title}. ${f.detail}${where}`;
}

function markdown(list) {
  const groups = Map.groupBy ? Map.groupBy(list, f => f.repo)
    : list.reduce((m, f) => m.set(f.repo, [...(m.get(f.repo) || []), f]), new Map());
  const date = new Intl.DateTimeFormat("es-ES", { dateStyle: "long" }).format(new Date(state.report.finished));
  let out = `# Informe de RepoRadar (${date})\n`;
  for (const [name, items] of groups) out += `\n## ${name}\n${items.map(line).join("\n")}\n`;
  return out;
}

async function copy(text, msg) {
  try {
    await navigator.clipboard.writeText(text);
    toast(msg);
  } catch {
    toast("No se pudo copiar. Usa «Guardar .md».");
  }
}

function fileLink(f) {
  const r = state.report.repos.find(r => r.name === f.repo);
  if (!r?.url?.startsWith("https://")) return el("span", { textContent: f.repo });
  let href = r.url;
  if (f.path) href += `/blob/${encodeURIComponent(r.branch)}/${f.path.split("/").map(encodeURIComponent).join("/")}${f.line ? "#L" + f.line : ""}`;
  return el("a", { href, target: "_blank", rel: "noreferrer", textContent: [f.repo, place(f)].filter(Boolean).join(" / ") });
}

function choose(name) {
  repo = repo === name ? "" : name;
  render();
}

function renderRadar(repos) {
  const blips = repos.map((r, i) => {
    // 180 días caen en el anillo de 6 meses y 365 en el de 1 año.
    const d = r.days, radius = d <= 180 ? 14 + d / 180 * 58 : d <= 365 ? 72 + (d - 180) / 185 * 40 : 112 + Math.min(d - 365, 730) / 730 * 36;
    const angle = i * 2.39996;
    const g = document.createElementNS(SVG, "g");
    g.setAttribute("class", `blip ${r.status}${repo === r.name ? " sel" : ""}`);
    const c = document.createElementNS(SVG, "circle");
    c.setAttribute("cx", (Math.cos(angle) * radius).toFixed(1));
    c.setAttribute("cy", (Math.sin(angle) * radius).toFixed(1));
    c.setAttribute("r", "6");
    const t = document.createElementNS(SVG, "title");
    t.textContent = `${r.name}: ${r.status}, ${r.days} días sin cambios`;
    g.append(t, c);
    g.addEventListener("click", () => choose(r.name));
    return g;
  });
  $("blips").replaceChildren(...blips);
}

function render() {
  const rep = state.report;
  history.replaceState(null, "", "#" + new URLSearchParams({ tipo: kind, repo }));
  const all = (rep?.findings || []).filter(f => !repo || f.repo === repo);
  $("tabs").replaceChildren(...KINDS.map(([k, label]) => el("button", {
    textContent: rep ? `${label} ${all.filter(f => !k || f.kind === k).length}` : label,
    ariaPressed: String(kind === k), onclick: () => { kind = k; render(); },
  })));

  const repos = [...(rep?.repos || [])].sort((a, b) => b.days - a.days);
  renderRadar(repos);
  $("repos").replaceChildren(...repos.map(r => el("li", {}, el("button", {
    className: r.status, ariaPressed: String(repo === r.name), onclick: () => choose(r.name), title: `${r.name}: ${r.status}`,
  }, el("i", { ariaHidden: "true" }), el("span", { textContent: r.name, translate: false }), el("small", { textContent: `${r.status}, ${r.days} d` })))));

  const list = findings();
  $("findings").replaceChildren(...list.map(f => el("li", {},
    el("span", { className: "sev " + f.severity, textContent: f.severity[0].toUpperCase() + f.severity.slice(1) }),
    el("div", {}, el("h2", { textContent: f.title }), el("p", { textContent: f.detail }), fileLink(f)),
    el("button", { className: "secondary", textContent: "Copiar", ariaLabel: "Copiar: " + f.title,
      onclick: () => copy(`${f.repo}: ${line(f).slice(6)}`, "Línea copiada") }),
  )));

  $("copy").disabled = $("save").disabled = !list.length;
  $("scope").textContent = repo ? `Solo ${repo}. Pulsa otra vez el repositorio para ver todos.`
    : rep ? "Último análisis: " + new Intl.DateTimeFormat("es-ES", { dateStyle: "medium", timeStyle: "short" }).format(new Date(rep.finished)) : "";
  $("empty").textContent = list.length ? "" : !rep ? "Pulsa «Analizar repositorios» para empezar. Tarda unos minutos si tienes muchos."
    : !rep.repos.length ? "No hay repositorios que analizar. Prueba a incluir forks o equipos, o revisa los permisos del token." : "No hay nada en esta categoría.";
  $("notes").hidden = !rep?.notes?.length;
  $("notes").querySelector("ul").replaceChildren(...(rep?.notes || []).map(n => el("li", { textContent: n })));
}

function update(s) {
  state = s;
  $("login").hidden = !!s.user;
  $("panel").hidden = $("bar").hidden = !s.user;
  $("who").textContent = s.user ? "@" + s.user : "";
  $("loginError").textContent = s.user ? "" : s.error;
  $("error").textContent = s.error;
  $("device").hidden = !s.device;
  if (s.device) {
    $("code").textContent = s.device.code;
    if (s.device.url.startsWith("https://github.com/")) $("codeUrl").href = s.device.url;
  }
  $("radar").classList.toggle("scanning", s.scanning);
  $("scan").textContent = s.scanning ? "Cancelar análisis" : "Analizar repositorios";
  const p = s.progress;
  $("status").textContent = !s.scanning ? "" : p.total && p.done < p.total ? `${p.done + 1} de ${p.total}: ${p.current}…` : p.current || "Empezando…";
  // Redibuja solo si cambian los datos, para no perder el foco ni el desplazamiento.
  const key = s.user + (s.report?.finished || "");
  if (key !== drawn) { drawn = key; render(); }
}

async function refresh() {
  clearTimeout(refresh.t);
  try {
    update(await api("state"));
  } catch { /* el programa se ha cerrado */ }
  if (state.scanning || state.device) refresh.t = setTimeout(refresh, 800);
}

function action(fn) {
  return async e => {
    e.preventDefault();
    try { await fn(); } catch (err) { $("loginError").textContent = $("error").textContent = err.message; return; }
    refresh();
  };
}

$("tokenForm").onsubmit = action(async () => { await api("login", { token: $("token").value }); $("token").value = ""; });
$("deviceForm").onsubmit = action(() => api("device", { clientId: $("clientId").value }));
$("scan").onclick = action(() => state.scanning ? api("cancel", {}) : api("scan", { forks: $("forks").checked, orgs: $("orgs").checked }));
$("logout").onclick = action(async () => {
  if (confirm("¿Cerrar sesión? Se borrarán el token y el informe guardados en este PC.")) { repo = ""; await api("logout", {}); }
});
$("quit").onclick = async () => { await api("quit", {}); events.close(); $("bye").hidden = false; };
$("copy").onclick = () => copy(markdown(findings()), `${findings().length} elementos copiados`);
$("save").onclick = () => {
  const a = el("a", { href: URL.createObjectURL(new Blob([markdown(findings())], { type: "text/markdown" })), download: "informe-reporadar.md" });
  a.click();
  URL.revokeObjectURL(a.href);
};

const events = new EventSource("/api/alive");
events.onopen = refresh;
