import assert from "node:assert/strict";
import { test } from "node:test";

const { formatMetric, metricLabel, pluginRows, repoMetrics } = await import("../src/lib/plugins.ts");
const { detectorName, detectorNames, detectorNoun } = await import("../src/lib/detectors.ts");

const metric = (id, name, extra = {}) => ({
  id, frame: "snap:a", current: true, payload_omitted: false,
  payload: { metric: name, value: 5, unit: "lines", scope: "repo", details: { label: "Open work" }, ...extra.payload }, ...extra.note,
});

test("More metrics holds only what has no other place", () => {
  const notes = [
    metric("a", "acme.todo"),
    metric("b", "acme.todo", { note: { frame: "pair:a..b" } }),
    metric("of a module", "acme.todo", { payload: { scope: "module" } }),
    metric("of checky", "repo.loc", { payload: { details: {} } }),
    metric("old", "acme.todo", { note: { current: false } }),
    metric("other frame", "acme.todo", { note: { frame: "snap:b" } }),
    metric("no value", "acme.todo", { payload: { value: null } }),
  ];
  assert.deepEqual(repoMetrics(notes, new Map([["snap:a", ""], ["pair:a..b", "t0..head"]])), [
    { id: "a", label: "Open work", value: 5, unit: "lines", pair: "" },
    { id: "b", label: "Open work", value: 5, unit: "lines", pair: "t0..head" },
  ]);
  assert.equal(metricLabel(notes[3]), null);
});

test("a plugin is one row, however much it reports", () => {
  const state = (plugin, dots, runs = [{}]) => ({ thinker: { plugin }, dots: dots.map((status) => ({ status })), runs });
  const rows = pluginRows(
    [state("", ["failed"]), state("todo", [], []), state("acme", ["done", "failed"]), state("acme", ["partial"])],
    [{ detector: "acme.long" }, { detector: "acme.big" }, { detector: "acme.big" }, { detector: "acmes.x" }, { detector: "hotspot" }],
    [metric("a", "acme.todo"), metric("b", "acme.todo"), metric("c", "acme.more"), metric("d", "repo.loc")],
    new Set(["failed", "partial"]),
    [{ name: "gone", reason: "no such file" }],
  );
  assert.deepEqual(rows, [
    { name: "gone", open: 0, ran: false, detectors: [], metrics: 0, problem: "no such file" },
    { name: "acme", open: 2, ran: true, detectors: [{ id: "acme.big", count: 2 }, { id: "acme.long", count: 1 }], metrics: 2, problem: "" },
    { name: "todo", open: 0, ran: false, detectors: [], metrics: 0, problem: "" },
  ]);
});

test("a small number is not shown as zero", () => {
  assert.equal(formatMetric(1234.56789), "1,234.568");
  assert.equal(formatMetric(0.0004), "0.0004");
  assert.equal(formatMetric(0), "0");
});

test("a plugin names its findings", () => {
  const names = detectorNames({ singular: "large file", plural: "large files" });
  assert.equal(detectorName("acme.large_file", names), "Large file");
  assert.equal(detectorNoun("acme.large_file", 2, names), "large files");
  assert.equal(detectorNoun("hotspot", 2, names), "hotspots");
  assert.equal(detectorName("acme.large_file"), "Acme large file");
  assert.equal(detectorNames({ singular: "x" }), null);
});
