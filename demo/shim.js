// GitHub Pages only serves files. This script loads before Next.js and answers its requests (pages, API, stored answers)
// from the files of demo/record.mjs. It depends on internals of Next.js: the RSC content type, "q" in the first row of an
// RSC answer, window.next.router and history.state.__NA. demo/check.sh notices when an update changes them.
(() => {
  const { base: BASE, mode: MODE } = document.currentScript.dataset;
  const HERE = window.location;
  const NOTICE = "demo-notice";
  const RSC = "text/x-component";
  const realFetch = window.fetch.bind(window);
  const log = (window.__demo = { missing: [], replaced: [] });

  const norm = (params) => {
    const pairs = [...params].filter(([key, value]) => value !== "" && key !== "_rsc");
    pairs.sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0));
    return new URLSearchParams(pairs).toString();
  };
  const hash = async (text) => {
    const bytes = new Uint8Array(await crypto.subtle.digest("SHA-1", new TextEncoder().encode(text)));
    return [...bytes.slice(0, 8)].map((byte) => byte.toString(16).padStart(2, "0")).join("");
  };
  /** The text of a recorded file, or null when it was not recorded. */
  const load = async (file) => {
    const reply = await realFetch(`${BASE}/_snap/${file}`);
    if (!reply.ok) return null;
    return new Response(reply.body.pipeThrough(new DecompressionStream("gzip"))).text();
  };
  let index;
  const manifest = () => (index ??= load("manifest.json.gz").then((text) => JSON.parse(text)));
  const pagePath = (pathname) => decodeURI(pathname).slice(BASE.length).replace(/\/+$/, "") || "/";
  const folder = (page) => `rsc${page === "/" ? "" : encodeURI(page)}`;

  let box;
  const toast = (text) => {
    box ??= document.body.appendChild(Object.assign(document.createElement("div"), { role: "status" }));
    box.style.cssText = "position:fixed;left:50%;bottom:20px;transform:translateX(-50%);max-width:90vw;background:#17222c;color:#fff;padding:10px 16px;border-radius:8px;font:14px system-ui;z-index:9999";
    box.textContent = text;
    box.hidden = false;
    clearTimeout(toast.timer);
    toast.timer = setTimeout(() => (box.hidden = true), 5000);
  };

  /** An answer that makes the router leave with a normal page load, the way it follows a redirect of the server. */
  const leaveTo = (address) => {
    const reply = new Response("", { headers: { "content-type": "text/html" } });
    Object.defineProperty(reply, "url", { value: HERE.origin + BASE + address });
    return reply;
  };

  /** The recorded query that keeps most of the wanted one. */
  const nearest = (recorded, query) => {
    const all = [...new URLSearchParams(query)];
    if (all.length > 10) return "";
    let best = "";
    let size = 0;
    for (let mask = (1 << all.length) - 1; mask > 0; mask--) {
      const part = all.filter((_, at) => (mask >> at) & 1);
      if (part.length <= size) continue;
      const text = new URLSearchParams(part).toString();
      if (recorded.has(text)) [best, size] = [text, part.length];
    }
    return best;
  };

  async function page(url) {
    const path = pagePath(url.pathname);
    const wanted = norm(url.searchParams);
    const { variants, redirects } = await manifest();
    if (redirects[path]) return leaveTo(redirects[path]);
    const used = nearest(new Set(variants[path] ?? []), wanted);
    let text = await load(`${folder(path)}/${used ? await hash(used) : "index"}.rsc.gz`);
    if (text === null) {
      log.missing.push(`${path}?${wanted}`);
      return leaveTo("/_snap/missing.html");
    }
    const kept = new URLSearchParams(used);
    // The browser reads answer and desk itself, and a role that changes nothing on a page is not recorded for it.
    const lost = [...new URLSearchParams(wanted).keys()].filter((key) => !["persona", "answer", "desk"].includes(key) && !kept.has(key));
    if (lost.length > 0) {
      log.replaced.push([path, wanted, used]);
      // The address must not name a filter the page does not apply.
      sessionStorage.setItem(NOTICE, `This combination is not part of the demo. Left out: ${lost.join(", ")}.`);
      return leaveTo(`${path}${used ? `?${used}` : ""}`);
    }
    const search = url.search.replace(/([?&])_rsc(=[^&]*)?(&|$)/, (_, before, value, after) => (after ? before : ""));
    text = text.replace(/^0:\{"q":"(?:[^"\\]|\\.)*"/m, () => `0:{"q":${JSON.stringify(search === "?" ? "" : search)}`);
    const reply = new Response(text, { headers: { "content-type": RSC } });
    Object.defineProperty(reply, "url", { value: url.href });
    return reply;
  }

  const json = (data, status = 200) => new Response(JSON.stringify(data), { status, headers: { "content-type": "application/json" } });
  async function api(pathname, params) {
    const [, , repo, name] = pathname.split("/");
    if (name === "edge") {
      const text = await load(`api/${repo}/edge-${params.get("graph")}.json.gz`);
      const edge = text && JSON.parse(text)[`${params.get("src")}->${params.get("dst")}`];
      return edge ? json(edge) : json({ error: "This connection is not part of the demo." }, 404);
    }
    const role = name === "checky" && params.get("persona") === "engineer" ? "-engineer" : "";
    const text = await load(`api/${repo}/${name}${role}.json.gz`);
    return text ? json(JSON.parse(text)) : json({ ok: false, error: "Not part of the demo." }, 404);
  }

  async function post(url, body) {
    if (typeof body === "string" && !url.pathname.includes("/api/")) {
      const text = await load(`actions/${await hash(body)}.gz`);
      if (text !== null) return new Response(text, { headers: { "content-type": RSC } });
    }
    // Checky's explain lines have a built-in text for this case, so nobody needs a notice.
    if (!url.pathname.endsWith("/explain")) toast("This is a read-only demo.");
    return new Response("Not part of the demo.", { status: 405, headers: { "content-type": "text/plain" } });
  }

  window.fetch = async (input, init = {}) => {
    const request = input instanceof Request ? input : null;
    const url = new URL(request ? request.url : input, HERE.href);
    if (url.origin !== HERE.origin) return realFetch(input, init);
    const headers = new Headers(init.headers ?? request?.headers ?? {});
    const method = (init.method ?? request?.method ?? "GET").toUpperCase();
    if (method === "POST") return post(url, init.body);
    if (headers.has("next-router-segment-prefetch") || headers.has("next-router-prefetch")) return new Response(null, { status: 404 });
    if (headers.has("rsc")) return page(url);
    const at = url.pathname.indexOf("/api/");
    if (at === 0 || at === BASE.length) return api(url.pathname.slice(at), url.searchParams);
    return realFetch(input, init);
  };

  // The run status never changes here.
  window.EventSource = class extends EventTarget {
    constructor(url) {
      super();
      this.url = url;
      this.readyState = 0;
      setTimeout(() => {
        this.readyState = 1;
        this.onopen?.(new Event("open"));
        this.onmessage?.(new MessageEvent("message", { data: '{"status":null,"command":null}' }));
      }, 0);
    }
    close() {
      this.readyState = 2;
    }
  };

  // The file under an address holds the page without its query, and 404.html holds the start page. React has to
  // hydrate that under the address it was rendered for. Then the router goes to the wanted one.
  const path = pagePath(HERE.pathname);
  const wanted = (path === "/" ? "/" : encodeURI(path)) + HERE.search + HERE.hash;
  const served = MODE === "404" ? "/" : path === "/" ? "/" : encodeURI(path);
  const own = BASE + (served === "/" ? "" : served) || "/";
  history.replaceState(null, "", own + (MODE === "404" ? "" : HERE.hash));
  const known = async () => {
    const { redirects, variants } = await manifest();
    return Boolean(redirects[path] || variants[path]) || (await realFetch(`${BASE}/_snap/${folder(path)}/index.rsc.gz`, { method: "HEAD" })).ok;
  };
  addEventListener("load", async () => {
    const notice = sessionStorage.getItem(NOTICE);
    if (notice) {
      sessionStorage.removeItem(NOTICE);
      toast(notice);
    }
    if (MODE !== "404" && !new URL(wanted, HERE.origin).search) return;
    if (MODE === "404" && !(await known())) {
      HERE.replace(`${BASE}/_snap/missing.html`);
      return;
    }
    // Next marks the history entry with __NA once the router takes actions. Before that a navigation is lost.
    const go = () => {
      if (window.next?.router && history.state?.__NA) window.next.router.replace(wanted);
      else setTimeout(go, 25);
    };
    go();
  });
})();
