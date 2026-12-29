// Copies the results of some repositories and removes what a public demo should not show: e-mail addresses, home folders,
// IP addresses in text, unsaved questions, and the names in "knowledge island" findings. Commit authors stay, GitHub
// shows them too. It fails if one of these is left.
// usage: node demo/clean.mjs <results> <output folder> <repo...>
import fs from "node:fs";
import path from "node:path";
import { gunzipSync, gzipSync } from "node:zlib";

const [from, to, ...repos] = process.argv.slice(2);
if (!from || !to || repos.length === 0) throw new Error("usage: clean.mjs <results> <output> <repo...>");

const EMAIL = /[\w.+-]+@[\w-]+(?:\.[\w-]+)*\.[A-Za-z]{2,}/g;
const HOME = /(\/(?:Users|home)\/)(?!user\b)[\w.-]+/g;
const IP = /(?<![\d.])(?:\d{1,3}\.){3}\d{1,3}(?![\d.])/g;
const isIp = (text) => text.split(".").every((part) => Number(part) <= 255) && !/^(127\.|0\.0\.0\.0)/.test(text);
/** Four-part version numbers look like addresses, so only these text fields of pull requests, issues and commits are masked. */
const FREE_TEXT = new Set(["body", "message", "text"]);

const read = (file) => (file.endsWith(".gz") ? gunzipSync(fs.readFileSync(file)).toString("utf8") : fs.readFileSync(file, "utf8"));
const write = (file, text) => {
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, file.endsWith(".gz") ? gzipSync(text, { level: 9 }) : text);
};
const files = (dir) => fs.readdirSync(dir, { withFileTypes: true }).flatMap((entry) => (entry.isDirectory() ? files(path.join(dir, entry.name)) : [path.join(dir, entry.name)]));
const map = (value, change, key = "") => {
  if (typeof value === "string") return change(value, key);
  if (Array.isArray(value)) return value.map((entry) => map(entry, change, key));
  if (value && typeof value === "object") return Object.fromEntries(Object.entries(value).map(([name, entry]) => [name, map(entry, change, name)]));
  return value;
};
const isIsland = (note) => note.payload?.detector === "knowledge_island" || String(note.finding_key ?? "").startsWith("knowledge_island:");

for (const repo of repos) {
  const source = path.join(from, repo);
  const notes = (kind) => {
    const file = path.join(source, "notes", `${kind}.json`);
    return fs.existsSync(file) ? JSON.parse(read(file)).notes : [];
  };
  const people = new Set([...notes("finding.ranked"), ...notes("finding.candidate")].filter(isIsland).flatMap((note) => note.subject.filter((entry) => entry.type === "person").map((entry) => entry.ref)));
  const unsaved = new Set(notes("question").filter((note) => note.payload.saved !== true).map((note) => note.id));
  const dropped = new Set([...unsaved, ...notes("answer").filter((note) => unsaved.has(note.payload.question)).map((note) => note.id)]);

  // "<name> made 12 of its 15 commits" is the judgment; the same name on a commit is not.
  const quoted = [...people].map((name) => name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).join("|");
  const share = quoted ? new RegExp(`(?:${quoted})(?= made \\d+ of )`, "g") : null;
  const scrub = (text, key) => {
    let out = text.replace(EMAIL, "[email]").replace(HOME, "$1user");
    if (FREE_TEXT.has(key)) out = out.replace(IP, (found) => (isIp(found) ? "[address]" : found));
    return share ? out.replace(share, "one developer") : out;
  };
  const cleanNote = (note) => {
    const clean = map(note, scrub);
    return isIsland(note) ? map(clean, (text) => (people.has(text) ? "one developer" : text)) : clean;
  };

  for (const file of files(source)) {
    const target = path.join(to, repo, path.relative(source, file));
    const data = JSON.parse(read(file));
    let out;
    if (Array.isArray(data.notes) && typeof data.kind === "string") {
      const kept = data.notes.filter((note) => !dropped.has(note.id)).map(cleanNote);
      out = `{"kind":${JSON.stringify(data.kind)},"notes":[\n${kept.map((note) => JSON.stringify(note)).join(",\n")}\n]}\n`;
    } else out = JSON.stringify(map(data, scrub));
    write(target, out);

    const left = [
      ...(out.match(EMAIL) ?? []).map(() => "an e-mail address"),
      ...(share && out.match(share) ? ["a named knowledge island"] : []),
      ...[...dropped].filter((id) => /notes\/(question|answer)\.json$/.test(file) && out.includes(id)).map(() => "an unsaved question"),
    ];
    if (left.length > 0) throw new Error(`${target}: ${left[0]} is left`);
  }
  console.log(`${repo}: ${people.size} people of knowledge islands hidden, ${dropped.size} notes of unsaved questions dropped`);
}
const index = JSON.parse(read(path.join(from, "index.json")));
write(path.join(to, "index.json"), `${JSON.stringify({ ...index, repos: index.repos.filter((entry) => repos.includes(entry.name)) }, null, 1)}\n`);
