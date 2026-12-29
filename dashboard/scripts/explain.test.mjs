// Tests of the box line in the browser (src/lib/checkyExplainClient.ts) and of the explain mode of the
// stand-in command (scripts/fake-ask.mjs). Run: pnpm test:explain
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { registerHooks } from "node:module";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import { promisify } from "node:util";

// The app uses extensionless imports, which Node's TypeScript loader needs resolved.
registerHooks({
  resolve(specifier, context, next) {
    if (context.parentURL?.includes("/src/lib/") && /^\.\/\w+$/.test(specifier)) return next(new URL(`${specifier}.ts`, context.parentURL).href, context);
    return next(specifier, context);
  },
});

const { THINKING_LINE, WAIT_MS, explainLine, explainWithin, knownLine, prefetch } = await import("../src/lib/checkyExplainClient.ts");
const here = path.dirname(fileURLToPath(import.meta.url));

/** A fetch that answers every request with `reply` after a tick, and counts the boxes it was asked about. */
function server(reply) {
  const asked = [];
  const fetcher = async (url, init) => {
    const request = { url, body: JSON.parse(init.body) };
    asked.push(request);
    await new Promise((resolve) => setTimeout(resolve, 5));
    return reply(request);
  };
  return { asked, fetcher };
}
const ok = (line) => () => new Response(JSON.stringify({ ok: true, line }));

test("a box is asked once per tab, also while its line is on the way", async () => {
  const { asked, fetcher } = server(ok("A normal day for merging."));
  const box = { title: "Merged changes", text: "Merged changes\n6\nusual 5 a day", page: "briefing" };
  const [a, b] = await Promise.all([explainLine("sample", box, "cto", fetcher), explainLine("sample", box, "cto", fetcher)]);
  assert.equal(a, "A normal day for merging.");
  assert.equal(b, a);
  assert.equal(await explainLine("sample", box, "cto", fetcher), a);
  assert.equal(asked.length, 1);
  assert.equal(asked[0].url, "/api/sample/explain");
  assert.deepEqual(asked[0].body, { title: "Merged changes", text: "Merged changes\n6\nusual 5 a day", page: "briefing", persona: "cto" });
  // another role is another line
  await explainLine("sample", box, "engineer", fetcher);
  assert.equal(asked.length, 2);
});

test("no line is not kept: the next visit asks again", async () => {
  let calls = 0;
  const fetcher = async () => {
    calls += 1;
    return calls === 1 ? new Response(JSON.stringify({ ok: false })) : new Response(JSON.stringify({ ok: true, line: "Now it works." }));
  };
  const box = { title: "Bug reports", text: "4 issues" };
  assert.equal(await explainLine("sample", box, "cto", fetcher), null);
  await new Promise((resolve) => setTimeout(resolve, 0));
  assert.equal(await explainLine("sample", box, "cto", fetcher), "Now it works.");
  assert.equal(calls, 2);
});

test("an error, a refused login or no JSON give null, never a throw", async () => {
  const box = (title) => ({ title, text: "x" });
  assert.equal(await explainLine("sample", box("a"), "cto", async () => new Response("Login required.", { status: 401 })), null);
  assert.equal(await explainLine("sample", box("b"), "cto", async () => new Response("not json")), null);
  assert.equal(await explainLine("sample", box("c"), "cto", async () => { throw new TypeError("offline"); }), null);
  assert.equal(await explainLine("sample", box("  "), "cto", async () => { throw new Error("not asked"); }), null);
});

test("prefetch warms the next three stops, and a stop it warmed costs no second request", async () => {
  const { asked, fetcher } = server(({ body }) => new Response(JSON.stringify({ ok: true, line: `About ${body.title}.` })));
  const stops = ["one", "two", "three", "four"].map((title) => ({ title, text: title, page: "map" }));
  prefetch("sample-b", stops, "cto", fetcher);
  assert.deepEqual(asked.map((entry) => entry.body.title), ["one", "two", "three"]);
  assert.equal(await explainLine("sample-b", stops[1], "cto", fetcher), "About two.");
  assert.equal(asked.length, 3);
});

test("a line that came is known at once, one on its way is not", async () => {
  const { fetcher } = server(ok("Known now."));
  const box = { title: "Known", text: "1 thing", page: "drift" };
  assert.equal(knownLine("sample-k", box, "cto"), null);
  const pending = explainLine("sample-k", box, "cto", fetcher);
  assert.equal(knownLine("sample-k", box, "cto"), null);
  await pending;
  await new Promise((resolve) => setTimeout(resolve, 0));
  assert.equal(knownLine("sample-k", box, "cto"), "Known now.");
  assert.equal(knownLine("sample-k", box, "engineer"), null);
});

test("he waits at most WAIT_MS for a line; it is known on the next visit", async () => {
  assert.equal(WAIT_MS, 6000);
  let answer;
  const fetcher = () => new Promise((resolve) => (answer = resolve));
  const box = { title: "Slow", text: "slow box" };
  const started = Date.now();
  assert.equal(await explainWithin("sample-w", box, "cto", 30, fetcher), null);
  assert.ok(Date.now() - started < 1000);
  answer(new Response(JSON.stringify({ ok: true, line: "Late but kept." })));
  await new Promise((resolve) => setTimeout(resolve, 5));
  assert.equal(knownLine("sample-w", box, "cto"), "Late but kept.");
  // A line that comes in time wins over the limit, and the limit's timer does not hold the process.
  const { fetcher: quick } = server(ok("In time."));
  assert.equal(await explainWithin("sample-w", { title: "Quick", text: "q" }, "cto", 60_000, quick), "In time.");
});

test("the box text is cut to what the server takes", async () => {
  const { asked, fetcher } = server(ok("Long box."));
  await explainLine("sample", { title: "Long", text: "y".repeat(5000) }, "cto", fetcher);
  assert.equal(asked[0].body.text.length, 2000);
});

test("he says something while he looks, in the house style", () => {
  assert.equal(THINKING_LINE, "Let me look…");
  assert.ok(!THINKING_LINE.includes("\u2014"));
});

test("the stand-in command answers in explain mode with one line after a short wait", async () => {
  const run = promisify(execFile);
  const started = Date.now();
  const { stdout } = await run(process.execPath, [path.join(here, "fake-ask.mjs"), "explain", "sample", "--title=Merged changes", "--text=-12%", "--page=briefing", "--persona=engineer", "--json"]);
  const out = JSON.parse(stdout);
  assert.ok(Date.now() - started >= 300);
  assert.deepEqual(Object.keys(out).sort(), ["cost_usd", "line", "model", "seconds"]);
  assert.match(out.line, /merged changes means for your module/);
  await assert.rejects(run(process.execPath, [path.join(here, "fake-ask.mjs"), "explain", "sample", "--title=fail here", "--json"]), (error) => error.code === 1);
});

test("the stand-in command answers in chat mode from the page after a short wait, and fails like production", async () => {
  const run = promisify(execFile);
  const script = path.join(here, "fake-ask.mjs");
  const started = Date.now();
  const { stdout } = await run(process.execPath, [script, "chat", "sample", "What first?", "--context=Briefing\nModule cycle", "--history=User: hi\nChecky: hello", "--persona=cto", "--json"]);
  const out = JSON.parse(stdout);
  assert.ok(Date.now() - started >= 400);
  assert.deepEqual(Object.keys(out).sort(), ["cost_usd", "model", "reply", "seconds"]);
  assert.match(out.reply, /2 lines, starting with "Briefing"/);
  assert.match(out.reply, /2 earlier turns/);
  await assert.rejects(run(process.execPath, [script, "chat", "sample", "an outage", "--json"]), (error) => error.code === 1);
  // the full answer while the board is rebuilt, as measured on production (docs/adr/0310)
  await assert.rejects(run(process.execPath, [script, "artemis", "after the rebuild?", "--persona", "cto", "--json"]), (error) => {
    assert.equal(error.code, 3);
    assert.match(error.stderr, /^No completed analysis for artemis at \/data\/boards\/artemis\.sqlite\. Run checky run/);
    return true;
  });
});
