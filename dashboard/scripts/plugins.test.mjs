import assert from "node:assert/strict";
import { test } from "node:test";

const { formatMetric, navKinds, pluginMetrics, pluginsOf } = await import("../src/lib/plugins.ts");
const { detectorName, detectorNames, detectorNoun } = await import("../src/lib/detectors.ts");
const { navFor } = await import("../src/lib/nav.ts");

const manifest = { kinds: {}, thinkers: [{ id: "rank.score", plugin: "" }, { id: "acme.b", plugin: "acme" }, { id: "acme.a", plugin: "acme" }] };

test("the tab is there only with a plugin", () => {
  assert.deepEqual(pluginsOf(manifest), ["acme"]);
  const ids = (from) => navFor("shop", navKinds(from)).map((link) => link.id);
  assert.ok(ids(manifest).includes("plugins"));
  assert.ok(!ids({ kinds: {}, thinkers: [{ id: "rank.score", plugin: "" }] }).includes("plugins"));
  assert.ok(!ids(null).includes("plugins"));
});

test("a plugin gets its own metrics of the frame", () => {
  const note = (id, metric, value, extra = {}) => ({
    id, frame: "snap:a", current: true, payload_omitted: false, subject: [{ type: "module", ref: id }],
    payload: { metric, value, unit: "lines", scope: "module", details: { label: "Open work" } }, ...extra,
  });
  const notes = [
    note("a", "acme.todo", 1), note("b", "acme.todo", 5), note("c", "acmes.todo", 9), note("d", "acme.todo", 9, { frame: "snap:b" }),
    note("e", "acme.todo", 9, { current: false }), note("f", "acme.none", null),
    note("g", "acme.todo", 3, { frame: "pair:a..b" }),
  ];
  assert.deepEqual(pluginMetrics(notes, "acme", new Map([["snap:a", ""], ["pair:a..b", "t0..head"]])), [
    { id: "b", label: "Open work", module: "b", value: 5, unit: "lines", pair: "" },
    { id: "g", label: "Open work", module: "g", value: 3, unit: "lines", pair: "t0..head" },
    { id: "a", label: "Open work", module: "a", value: 1, unit: "lines", pair: "" },
  ]);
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
