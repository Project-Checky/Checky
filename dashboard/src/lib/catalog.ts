import "server-only";

import { execFile } from "node:child_process";

import { askEnvironment, checkyProgram, checkyRoot } from "./ask";
import { parseCatalogue } from "./board";
import { reviewCommand } from "./review";
import type { Manifest } from "./types";

// The pipeline of the thinkers is code, not data: which thinkers there are, their levels and what they read and
// write. The dashboard asks `checky catalog --pipeline` for it once and keeps the answer until the server
// restarts, which a deploy does. So a new thinker shows after a deploy, without waiting for an export
// (docs/adr/0294). Only the state of each thinker comes from the export.

export type Catalogue = ReturnType<typeof parseCatalogue>;

const KEY = Symbol.for("checky.catalogue");
const TIMEOUT_MS = 30_000;
const RETRY_AFTER_MS = 60_000; // a failed call is asked again after this, not on every page

interface Held {
  value: Promise<Catalogue | null>;
  failedAt: number | null;
}

function ask(): Promise<Catalogue | null> {
  const [program = checkyProgram(), ...first] = reviewCommand();
  // the same program as for a verdict, with the other command name
  const args = [...first.slice(0, -1), "catalog", "--pipeline"];
  return new Promise((resolve) => {
    execFile(/* turbopackIgnore: true */ program, args, { cwd: checkyRoot(), env: askEnvironment(), timeout: TIMEOUT_MS, maxBuffer: 8 * 1024 * 1024, windowsHide: true }, (error, stdout) => {
      if (error) {
        console.error(`[checky catalog] ${error.message.split("\n")[0]}`);
        resolve(null);
        return;
      }
      try {
        const data: unknown = JSON.parse(stdout);
        const catalogue = typeof data === "object" && data !== null ? parseCatalogue(data as Record<string, unknown>) : null;
        resolve(catalogue && catalogue.thinkers.length > 0 ? catalogue : null);
      } catch {
        console.error("[checky catalog] the output is not JSON");
        resolve(null);
      }
    });
  });
}

/** The catalogue of the running code, or null when the command cannot be run. */
export function getCatalogue(): Promise<Catalogue | null> {
  const holder = globalThis as unknown as Record<symbol, Held | undefined>;
  const held = holder[KEY];
  if (held && (held.failedAt === null || Date.now() - held.failedAt < RETRY_AFTER_MS)) return held.value;
  const next: Held = { value: ask(), failedAt: null };
  void next.value.then((catalogue) => {
    if (catalogue === null) next.failedAt = Date.now();
  });
  holder[KEY] = next;
  return next.value;
}

/**
 * The manifest with the catalogue of the running code in place of the one the export holds. An export written
 * by older code lacks it or holds an older one. When the command cannot be run, the export's catalogue stays.
 */
export async function withCatalogue(manifest: Manifest): Promise<Manifest> {
  const catalogue = await getCatalogue();
  return catalogue ? { ...manifest, ...catalogue } : manifest;
}
