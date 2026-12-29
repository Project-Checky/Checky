// Saves the pages of a running dashboard as files for GitHub Pages. demo/build.sh starts it.
// usage: CHECKY_RESULTS_DIR=<results> node demo/record.mjs <origin,origin...> <output folder>
// Several servers of the same build share the work.
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { promisify } from "node:util";
import { gzip } from "node:zlib";

const [servers, out] = process.argv.slice(2);
if (!servers || !out) throw new Error("usage: record.mjs <origin> <output folder>");
const origins = servers.split(",");
const origin = origins[0];
let turn = 0;
const nextOrigin = () => origins[turn++ % origins.length];
const BASE = process.env.NEXT_PUBLIC_BASE_PATH ?? "";
const MAX_MB = Number(process.env.DEMO_MAX_MB ?? 700); // GitHub Pages stops at 1 GB
/** For a quick try: the pages of single notes are most of the work. */
const SKIP_NOTES = process.env.DEMO_SKIP_NOTES === "1";
const PARALLEL = 5 * origins.length;
const root = path.resolve(import.meta.dirname, "..");
const RESULTS = path.resolve(process.env.CHECKY_RESULTS_DIR ?? path.join(root, "results"));
const PERSONAS = ["cto", "engineer"];
const started = performance.now();

fs.rmSync(out, { recursive: true, force: true });
const write = (file, data) => {
  const target = path.join(out, file);
  fs.mkdirSync(path.dirname(target), { recursive: true });
  fs.writeFileSync(target, data);
};
const gzipAsync = promisify(gzip);
const gz = (text) => gzipAsync(text, { level: 9 });
const hash = (text) => crypto.createHash("sha1").update(text).digest("hex").slice(0, 16);
const results = (repo, file) => JSON.parse(fs.readFileSync(path.join(RESULTS, repo, file), "utf8"));
const notesOf = (repo, kind) => {
  try {
    return results(repo, `notes/${kind}.json`).notes;
  } catch (error) {
    if (error.code === "ENOENT") return [];
    throw error;
  }
};
const errors = [];
const stats = { pages: 0, variants: 0, html: 0, edges: 0, answers: 0 };

async function pool(next) {
  await Promise.all(
    Array.from({ length: PARALLEL }, async () => {
      for (let job = next(); job; job = next()) await job();
    }),
  );
}

// --- pages

/** [path, sorted query] of a link inside the dashboard, else null. The browser side (shim.js) sorts the same way. */
function address(href, from) {
  const url = new URL(href.replaceAll("&amp;", "&"), origin + BASE + from);
  if (url.origin !== origin || !(url.pathname === BASE || url.pathname.startsWith(`${BASE}/`))) return null;
  const page = decodeURI(url.pathname.slice(BASE.length)).replace(/\/+$/, "") || "/";
  if (/^\/(_next|api|login|logout)(\/|$)|\.svg$/.test(page)) return null;
  const pairs = [...url.searchParams].filter(([key, value]) => value !== "" && key !== "_rsc");
  pairs.sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));
  return [page, new URLSearchParams(pairs).toString()];
}
const query = (entries) => new URLSearchParams(Object.entries(entries).filter(([, value]) => value).sort((a, b) => (a[0] < b[0] ? -1 : 1))).toString();

const variants = {};
const redirects = {};
/** Some topics of the briefing exist only for one role or for an earlier `since`, so a 404 is fine while one address works. */
const TOPIC = /^\/[^/]+\/briefing\/[^/]+$/;
const absentTopics = [];
/** The pages whose text depends on the role. Links do not name it, the browser adds it. */
const BY_ROLE = /^\/[^/]+(\/(insights|adrs|briefing\/[^/]+))?$/;
/** Params a link takes along from page to page. */
const CARRIED = new Set(["since", "persona", "snapshot"]);
const graphs = new Map();
const seen = new Set();
const queue = [];
/** `depth` counts the changed params on the way here: one step from every page, so the crawl ends. */
function add(page, search, depth) {
  const key = `${page}?${search}`;
  const isFindings = /^\/[^/]+\/findings$/.test(page);
  const filters = [...new URLSearchParams(search).keys()].filter((name) => name !== "snapshot").length;
  if (seen.has(key) || (search && /\/notes\//.test(page)) || !(depth <= 1 || (isFindings && filters <= 1))) return;
  seen.add(key);
  if (SKIP_NOTES && /\/notes\//.test(page)) return;
  queue.push([page, search, depth]);
  const params = new URLSearchParams(search);
  if (BY_ROLE.test(page) && page !== "/checky" && [...params.keys()].every((name) => name === "since")) add(page, query({ ...Object.fromEntries(params), persona: "engineer" }), 1);
}

function follow(href, page, depth) {
  if (href.startsWith("#") || !URL.canParse(href, origin)) return;
  const link = address(href, page);
  if (!link) return;
  add(link[0], "", 0);
  const carried = link[0] !== page && [...new URLSearchParams(link[1]).keys()].every((name) => CARRIED.has(name));
  if (link[1]) add(link[0], link[1], carried ? 1 : depth + 1);
}

/** The JSON value in `text` that starts at `at`. */
function valueAt(text, at) {
  const [open, close] = text[at] === "{" ? ["{", "}"] : ["[", "]"];
  let depth = 0;
  let quoted = false;
  for (let i = at; i < text.length; i++) {
    const char = text[i];
    if (quoted) {
      if (char === "\\") i++;
      else if (char === '"') quoted = false;
    } else if (char === '"') quoted = true;
    else if (char === open) depth++;
    else if (char === close && --depth === 0) return JSON.parse(text.slice(at, i + 1));
  }
  throw new Error("unfinished value");
}

async function rscOf(url) {
  let reply = await fetch(url, { headers: { rsc: "1" }, redirect: "manual" });
  // Next answers with a redirect to the same address with its _rsc param.
  if (reply.status === 307) reply = await fetch(new URL(reply.headers.get("location"), url), { headers: { rsc: "1" }, redirect: "manual" });
  if (reply.status !== 200) throw new Error(`rsc ${reply.status} ${url}`);
  return reply.text();
}

// Notes and findings of older snapshots get no HTML file. They open through 404.html, which saves about half of the space.
const headFindings = new Set();
const wantsHtml = (page) => !/\/notes\//.test(page) && (!/\/findings\//.test(page) || headFindings.has(page.split("/").at(-1)));
const withShim = (html, mode) => html.replace("<head>", `<head><script src="${BASE}/_snap/shim.js" data-base="${BASE}" data-mode="${mode}"></script>`);

async function record([page, search, depth]) {
  const url = nextOrigin() + (BASE + (page === "/" ? "" : encodeURI(page)) || "/") + (search ? `?${search}` : "");
  // A note gets no HTML file, and its data names the same links, so one request is enough.
  if (/\/notes\//.test(page)) {
    const rsc = await rscOf(url);
    stats.pages++;
    write(`_snap/rsc${page}/index.rsc.gz`, await gz(rsc));
    for (const [, href] of rsc.matchAll(/"href":"(\/[^"\\]*)"/g)) follow(href.startsWith(`${BASE}/`) ? href : BASE + href, page, depth);
    return;
  }
  const reply = await fetch(url, { redirect: "manual" });
  if (reply.status >= 300 && reply.status < 400) {
    const target = new URL(reply.headers.get("location"), url);
    const [to, params] = address(target.pathname + target.search, page);
    redirects[page] = to + (params ? `?${params}` : "");
    add(to, params, 1);
    return;
  }
  const html = await reply.text();
  if (reply.status === 404 && TOPIC.test(page)) {
    absentTopics.push(page);
    return;
  }
  if (reply.status !== 200) throw new Error(`${reply.status} ${page}?${search}`);
  const rsc = await rscOf(url);
  const folder = `_snap/rsc${page === "/" ? "" : page}`;
  stats.pages++;
  if (search) {
    (variants[page] ??= []).push(search);
    stats.variants++;
    write(`${folder}/${hash(search)}.rsc.gz`, await gz(rsc));
  } else {
    write(`${folder}/index.rsc.gz`, await gz(rsc));
    if (wantsHtml(page)) {
      stats.html++;
      write(path.join(page.slice(1), "index.html"), withShim(html, "page"));
    }
    if (page === "/") write("404.html", withShim(html, "404"));
  }

  for (const [, href] of html.replace(/<script[\s\S]*?<\/script>/g, "").matchAll(/<a\b[^>]*?\shref="([^"]*)"/g)) {
    follow(href, page, depth);
  }
  // Selects change a param without a link in the page.
  for (const match of rsc.matchAll(/"param":"([a-zA-Z_]+)"/g)) {
    const at = rsc.indexOf('"options":[', match.index);
    if (at < 0 || at - match.index > 600) continue;
    for (const option of valueAt(rsc, at + 10)) {
      if (!option?.value) continue;
      const params = Object.fromEntries(new URLSearchParams(search));
      delete params.page;
      add(page, query({ ...params, [match[1]]: option.value }), depth + 1);
    }
  }
  // The source lines behind the edges of a map come from the API, one request per edge.
  if (/^\/[^/]+\/map$/.test(page)) {
    for (const match of rsc.matchAll(/"graphNote":"(n_[0-9a-f]{16})"/g)) {
      const key = `${page.split("/")[1]} ${match[1]}`;
      const at = rsc.lastIndexOf('"data":{', match.index);
      if (at >= 0 && !graphs.has(key)) graphs.set(key, valueAt(rsc, at + 7));
    }
  }
}

/** Every combination of filters that leaves at least one finding, for the newest snapshot. */
function addFindings(repo, manifest) {
  const head = manifest.snapshots.find((entry) => entry.label === "head");
  const page = `/${repo}/findings`;
  const counts = new Map();
  for (const note of notesOf(repo, "finding.ranked").filter((entry) => entry.frame === head?.frame && entry.current)) {
    headFindings.add(note.id);
    headFindings.add(note.payload.finding);
    const { detector, category, score } = note.payload;
    const points = Math.round((score ?? 0) * 100);
    const bands = ["", ...(points >= 10 ? ["medium"] : []), ...(points >= 25 ? ["high"] : []), ...(points >= 50 ? ["very-high"] : [])];
    const modules = ["", ...new Set(note.subject.filter((entry) => entry.type === "module").map((entry) => entry.ref))];
    for (const d of ["", detector]) for (const c of ["", category]) for (const module of modules) for (const band of bands) {
      const key = query({ detector: d, category: c, module, band });
      counts.set(key, (counts.get(key) ?? 0) + 1);
    }
  }
  for (const [search, count] of counts) {
    for (let number = 1; number <= Math.ceil(count / 50); number++) {
      const full = query({ ...Object.fromEntries(new URLSearchParams(search)), page: number > 1 ? String(number) : "" });
      if (full) add(page, full, 1);
    }
  }
}

const repos = JSON.parse(fs.readFileSync(path.join(RESULTS, "index.json"), "utf8")).repos.map((entry) => entry.name);
add("/", "", 0);
for (const repo of repos) {
  const manifest = results(repo, "manifest.json");
  for (const view of ["", "/findings", "/map", "/adrs", "/drift", "/runs", "/runs/cost", "/insights", "/bonus", "/ask"]) {
    add(`/${repo}${view}`, "", 0);
    if (view !== "/ask") add(`/${repo}${view}`, "persona=engineer", 1);
  }
  addFindings(repo, manifest);
  const labels = manifest.snapshots.map((entry) => entry.label);
  labels.forEach((from, i) => labels.slice(i + 1).forEach((to) => add(`/${repo}/drift`, query({ pair: `${from}..${to}` }), 1)));
}
// A page adds its links when it is done, so an empty queue ends the crawl only when no page is under way.
let active = 0;
await new Promise((resolve) => {
  const fill = () => {
    while (active < PARALLEL && queue.length > 0) {
      active++;
      const job = queue.shift();
      record(job)
        .catch((error) => errors.push(error.message))
        .finally(() => {
          active--;
          fill();
        });
    }
    if (active === 0 && queue.length === 0) resolve();
  };
  fill();
});

for (const page of absentTopics) if (!variants[page] && !fs.existsSync(path.join(out, "_snap/rsc", page, "index.rsc.gz"))) errors.push(`404 ${page}`);

// --- the API

for (const [key, graph] of graphs) {
  const [repo, id] = key.split(" ");
  const edges = {};
  let at = 0;
  await pool(() => {
    const edge = graph.edges[at++];
    if (!edge) return null;
    return async () => {
      const [src, dst] = [graph.nodes[edge[0]].id, graph.nodes[edge[1]].id];
      const reply = await fetch(`${nextOrigin()}${BASE}/api/${repo}/edge?${query({ src, dst, graph: id, snapshot: graph.snapshot })}`);
      if (reply.ok) edges[`${src}->${dst}`] = await reply.json();
      else errors.push(`edge ${reply.status} ${src}->${dst}`);
      stats.edges++;
    };
  });
  write(`_snap/api/${repo}/edge-${id}.json.gz`, await gz(JSON.stringify(edges)));
}
for (const repo of repos) {
  for (const [from, to] of [["checky", "checky"], ["checky?persona=engineer", "checky-engineer"], ["questions", "questions"], ["stamp", "stamp"]]) {
    const reply = await fetch(`${origin}${BASE}/api/${repo}/${from}`);
    if (!reply.ok) throw new Error(`api ${from} ${reply.status}`);
    write(`_snap/api/${repo}/${to}.json.gz`, await gz(await reply.text()));
  }
}

// --- stored answers: openAnswer is a server action that calls no model

const actions = JSON.parse(fs.readFileSync(path.join(root, "dashboard/.next/server/server-reference-manifest.json"), "utf8")).node;
const openAnswer = Object.entries(actions).find(([, entry]) => entry.exportedName === "openAnswer")?.[0];
if (!openAnswer) throw new Error("the build has no server action openAnswer");
for (const repo of repos) {
  for (const note of notesOf(repo, "answer")) {
    for (const persona of PERSONAS) {
      const body = JSON.stringify([repo, note.id, persona]);
      const reply = await fetch(`${origin}${BASE}/${repo}`, { method: "POST", body, headers: { "next-action": openAnswer, accept: "text/x-component", "content-type": "text/plain;charset=UTF-8", origin } });
      const text = await reply.text();
      if (!reply.ok || !text.includes('"answerId"')) throw new Error(`answer ${note.id}: ${reply.status} ${text.slice(0, 200)}`);
      write(`_snap/actions/${hash(body)}.gz`, await gz(text));
      stats.answers++;
    }
  }
}

// --- the files around the pages

write("_snap/manifest.json.gz", await gz(JSON.stringify({ variants, redirects })));
fs.copyFileSync(path.join(import.meta.dirname, "shim.js"), path.join(out, "_snap/shim.js"));
write("_snap/missing.html", fs.readFileSync(path.join(import.meta.dirname, "missing.html"), "utf8").replaceAll("%BASE%", BASE));
fs.cpSync(path.join(root, "dashboard/.next/static"), path.join(out, "_next/static"), { recursive: true });
fs.cpSync(path.join(root, "dashboard/public"), out, { recursive: true });

const size = fs.readdirSync(out, { recursive: true, withFileTypes: true }).filter((entry) => entry.isFile()).reduce((sum, entry) => sum + fs.statSync(path.join(entry.parentPath, entry.name)).size, 0) / 1e6;
console.log(JSON.stringify({ seconds: Math.round((performance.now() - started) / 1000), ...stats, graphs: graphs.size, megabytes: Math.round(size), errors: errors.length, redirects }, null, 1));
if (errors.length > 0) throw new Error(`${errors.length} pages failed, first: ${errors.slice(0, 5).join("; ")}`);
if (size > MAX_MB) throw new Error(`the site has ${Math.round(size)} MB, the limit is ${MAX_MB}`);
