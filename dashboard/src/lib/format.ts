import type { Locator, Manifest, Snapshot, ThinkerType } from "./types";

const INT = new Intl.NumberFormat("en-US");

export function formatInt(value: number): string {
  return INT.format(Math.round(value));
}

/** Cost in USD. Small amounts keep four decimals so a cheap run does not show as $0.00. */
export function formatCost(value: number): string {
  if (value === 0) return "$0";
  return value < 1 ? `$${value.toFixed(4)}` : `$${value.toFixed(2)}`;
}

export function formatPercent(share: number): string {
  if (!Number.isFinite(share)) return "0%";
  const percent = share * 100;
  return percent > 0 && percent < 1 ? "<1%" : `${Math.round(percent)}%`;
}

export function formatConfidence(value: number | null): string {
  return value === null ? "not set" : value.toFixed(2);
}

/** Shown for the fixed start date 1970-01-01T00:00:00Z, which marks a note that holds always (Always in internal/note/note.go). */
const ALWAYS_LABEL = "always";

/** "2026-11-27" in UTC, or "always" for the fixed start date. Returns the input when it is not a date. */
export function formatDate(value: string | null | undefined): string {
  if (!value) return "";
  const time = Date.parse(value);
  if (time === 0) return ALWAYS_LABEL;
  return Number.isNaN(time) ? value : new Date(time).toISOString().slice(0, 10);
}

/** "2026-11-27 22:31 UTC", or "always" for the fixed start date. Returns the input when it is not a date. */
export function formatDateTime(value: string | null | undefined): string {
  if (!value) return "";
  const time = Date.parse(value);
  if (time === 0) return ALWAYS_LABEL;
  if (Number.isNaN(time)) return value;
  const iso = new Date(time).toISOString();
  return `${iso.slice(0, 10)} ${iso.slice(11, 16)} UTC`;
}

export function shortCommit(commit: string | null | undefined): string {
  return commit ? commit.slice(0, 8) : "";
}

/** The commits of a frame key, cut to 8 characters: "snap:8869e164f7ae" gives "8869e164". Empty for a key without a commit, such as "repo". */
export function shortFrameKey(key: string | null | undefined): string {
  const [type, rest] = (key ?? "").split(":", 2);
  if (!rest || (type !== "snap" && type !== "pair")) return "";
  return rest.split("..").map(shortCommit).join("..");
}

export function lineRange(start: number | null | undefined, end: number | null | undefined): string {
  if (start == null) return "";
  return end == null || end === start ? `L${start}` : `L${start}-${end}`;
}

/** Link to the code on GitHub. Uses the URL of the locator, or builds one from repo, commit and path. */
export function githubUrl(github: string | undefined, locator: Locator | null | undefined): string | null {
  if (!locator) return null;
  if (locator.url) return locator.url;
  if (!github || !locator.commit) return null;
  if (!locator.path) return `https://github.com/${github}/commit/${locator.commit}`;
  const path = locator.path.split("/").map(encodeURIComponent).join("/");
  let anchor = "";
  if (locator.start != null) {
    anchor = `#L${locator.start}`;
    if (locator.end != null && locator.end !== locator.start) anchor += `-L${locator.end}`;
  }
  return `https://github.com/${github}/blob/${locator.commit}/${path}${anchor}`;
}

/** The snapshot labelled "head", or the last one. */
export function headSnapshot(manifest: Manifest | null): Snapshot | null {
  if (!manifest || manifest.snapshots.length === 0) return null;
  return manifest.snapshots.find((snapshot) => snapshot.label === "head") ?? manifest.snapshots.at(-1) ?? null;
}

/** Thinker name to thinker type, from the runs of the manifest. */
export function thinkerTypes(manifest: Manifest | null): Record<string, ThinkerType> {
  const types: Record<string, ThinkerType> = {};
  for (const run of manifest?.runs ?? []) types[run.thinker] = run.type;
  return types;
}

export function totalNotes(manifest: Manifest | null): number {
  return Object.values(manifest?.kinds ?? {}).reduce((sum, count) => sum + count, 0);
}

/** A share with one decimal below ten percent, where whole percent would round 1.3% and 0.8% to the same "1%". */
export function formatFineShare(share: number): string {
  if (!Number.isFinite(share) || share <= 0) return "0%";
  const percent = share * 100;
  if (percent < 0.1) return "<0.1%";
  return percent < 9.95 ? `${percent.toFixed(1)}%` : `${Math.round(percent)}%`;
}

const COMPACT = new Intl.NumberFormat("en-US", { notation: "compact", compactDisplay: "long", maximumSignificantDigits: 3 });

/** A large count in words, for an estimate: 23006593 gives "23 million", 18740042 gives "18.7 million". */
export function formatCompact(value: number): string {
  return COMPACT.format(value);
}

/** "0.4 s", "12 s", "3 min 20 s", "1 h 05 min". Empty when the time is not known. */
export function formatSeconds(seconds: number | null): string {
  if (seconds === null) return "";
  if (seconds < 10) return `${seconds.toFixed(1)} s`;
  if (seconds < 60) return `${Math.round(seconds)} s`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes} min ${String(Math.round(seconds % 60)).padStart(2, "0")} s`;
  return `${Math.floor(minutes / 60)} h ${String(minutes % 60).padStart(2, "0")} min`;
}
