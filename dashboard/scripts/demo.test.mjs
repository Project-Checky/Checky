// Tests of the base path of the demo (src/lib/demo.ts). Run: pnpm test:demo
import assert from "node:assert/strict";
import { test } from "node:test";

const { withoutBase } = await import("../src/lib/demo.ts");

test("the base path is cut off once and only as a whole segment", () => {
  assert.equal(withoutBase("/Checky/artemis/map", "/Checky"), "/artemis/map");
  assert.equal(withoutBase("/Checky/Checky", "/Checky"), "/Checky");
  assert.equal(withoutBase("/Checky?persona=cto", "/Checky"), "/?persona=cto");
  assert.equal(withoutBase("/Checky", "/Checky"), "/");
  assert.equal(withoutBase("/Checkyard/map", "/Checky"), "/Checkyard/map");
  assert.equal(withoutBase("https://github.com/a/b", "/Checky"), "https://github.com/a/b");
});

test("without a base path nothing changes", () => {
  assert.equal(withoutBase("/artemis/map", ""), "/artemis/map");
});
