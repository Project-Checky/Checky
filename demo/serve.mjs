// Serves a folder the way GitHub Pages does: queries are ignored, a folder gets a slash, the rest is 404.html.
// usage: node demo/serve.mjs <folder> <base path> <port>
import fs from "node:fs";
import http from "node:http";
import path from "node:path";

const [folder, base, port] = process.argv.slice(2);
const root = path.resolve(folder);
const TYPES = { ".html": "text/html; charset=utf-8", ".js": "application/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".woff2": "font/woff2", ".gz": "application/gzip" };
const isFile = (file) => fs.statSync(file, { throwIfNoEntry: false })?.isFile() ?? false;
http
  .createServer((request, response) => {
    const url = new URL(request.url, "http://localhost");
    const name = decodeURIComponent(url.pathname);
    if (request.method !== "GET" && request.method !== "HEAD") return response.writeHead(405).end();
    if (name === base) return response.writeHead(301, { location: `${base}/${url.search}` }).end();
    const wanted = name.startsWith(`${base}/`) ? path.join(root, name.slice(base.length)) : null;
    if (wanted && !name.endsWith("/") && !isFile(wanted) && isFile(path.join(wanted, "index.html"))) return response.writeHead(301, { location: `${url.pathname}/${url.search}` }).end();
    const file = wanted && [wanted, path.join(wanted, "index.html")].find(isFile);
    const sent = file || path.join(root, "404.html");
    response.writeHead(file ? 200 : 404, { "content-type": TYPES[path.extname(sent)] ?? "application/octet-stream" });
    if (request.method === "HEAD") return response.end();
    fs.createReadStream(sent).pipe(response);
  })
  .listen(Number(port), "127.0.0.1", () => console.log(`http://127.0.0.1:${port}${base}/`));
