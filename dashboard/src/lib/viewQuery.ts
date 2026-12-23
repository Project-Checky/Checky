import "server-only";

import { getManifest, getNotes } from "./board";
import { isRecord, num, str } from "./payload";
import type { Note } from "./types";

// The query of a view spec, on top of board.ts.
// A generic component (Table, Chart, Graph, Timeline) names a query and the fields to show.

export type Scalar = string | number | boolean | null;

export interface ViewQuery {
  kind: string;
  where?: Record<string, Scalar>;
  /** Lower bound for valid_from, inclusive. */
  from?: string;
  /** Upper bound for valid_from, inclusive. A date without time includes the whole day. */
  to?: string;
  /** Frame key ("snap:...", "pair:...", "repo") or the label of a snapshot or pair. */
  frame?: string;
  limit?: number;
}

export interface QueryResult {
  notes: Note[];
  /** Matches before the limit of the query was applied. */
  total: number;
}

const KIND = /^[A-Za-z0-9][A-Za-z0-9._-]*$/;
const DATE = /^\d{4}-\d{2}-\d{2}(T\d{2}:\d{2}:\d{2}Z)?$/;

function isScalar(value: unknown): value is Scalar {
  return value === null || typeof value === "string" || typeof value === "number" || typeof value === "boolean";
}

/** Checks the shape of a query from a spec. Returns an error text when it cannot be used. */
export function parseQuery(raw: unknown): { query: ViewQuery } | { error: string } {
  if (!isRecord(raw)) return { error: "the query is missing" };
  const kind = str(raw.kind);
  if (!KIND.test(kind)) return { error: "the query names no kind" };

  const query: ViewQuery = { kind };
  if (isRecord(raw.where)) {
    const where: Record<string, Scalar> = {};
    for (const [field, value] of Object.entries(raw.where)) {
      if (!isScalar(value)) return { error: `the value of ${field} must be text, a number, true, false or null` };
      where[field] = value;
    }
    query.where = where;
  }
  for (const bound of ["from", "to"] as const) {
    const value = raw[bound];
    if (value === undefined || value === null || value === "") continue;
    if (typeof value !== "string" || !DATE.test(value)) return { error: `"${bound}" must be YYYY-MM-DD or YYYY-MM-DDTHH:MM:SSZ` };
    query[bound] = value;
  }
  if (typeof raw.frame === "string" && raw.frame) query.frame = raw.frame;
  if (raw.limit !== undefined && raw.limit !== null) {
    const limit = num(raw.limit);
    if (limit === null || !Number.isInteger(limit) || limit < 1) return { error: '"limit" must be a whole number from 1' };
    query.limit = limit;
  }
  return { query };
}

/** A payload field. A dot goes into a nested object. A missing step gives null. A path does not go into lists. */
function payloadValue(payload: Record<string, unknown>, field: string): unknown {
  let value: unknown = payload;
  for (const part of (field.startsWith("payload.") ? field.slice("payload.".length) : field).split(".")) {
    if (!isRecord(value) || !Object.hasOwn(value, part)) return null;
    value = value[part];
  }
  return value;
}

/**
 * Value of a field of a note, as docs/views.md defines it (FieldValue in internal/view/payload.go). The base fields are
 * summary, valid_from, status, level, confidence, id, subject and subject.ref. Every other name is a field
 * of the payload. "subject" and "subject.ref" are lists. A field the note does not have is null.
 */
export function fieldValue(note: Note, field: string): unknown {
  switch (field) {
    case "summary":
      return note.summary;
    case "valid_from":
      return note.valid_from;
    case "status":
      return note.status;
    case "level":
      return note.level;
    case "confidence":
      return note.confidence;
    case "id":
      return note.id;
    case "subject":
      return note.subject.map((subject) => `${subject.type}:${subject.ref}`);
    case "subject.ref":
      return note.subject.map((subject) => subject.ref);
    default:
      return payloadValue(note.payload, field);
  }
}

/** One row of a generic block: a note, or one entry of a list inside a note (docs/adr/0345). */
export interface ViewRow {
  note: Note;
  /** Unique among the rows of a block. */
  key: string;
  /** The entry of the list. null: the row is the note itself. */
  entry: Record<string, unknown> | null;
  /** Fields that the steps of `prepare` made for this row. They win over a field of the same name. */
  extra?: Record<string, unknown>;
  /** How such a field reads: a share of 0 to 1 as a percentage, a change with its sign. */
  formats?: Record<string, FieldFormat>;
}

export type FieldFormat = "share" | "change";

/**
 * The entries of a list or an object inside a payload, as rows (entriesOf in internal/view/payload.go). An entry of a list is a
 * row, a plain value becomes {value}. An object gives one row per key: {key, ...fields} or {key, value}.
 */
export function entriesOf(note: Note, path: string): Record<string, unknown>[] {
  const value = payloadValue(note.payload, path);
  if (Array.isArray(value)) return value.map((entry) => (isRecord(entry) ? entry : { value: entry }));
  if (isRecord(value)) return Object.entries(value).map(([key, entry]) => (isRecord(entry) ? { key, ...entry } : { key, value: entry }));
  return [];
}

/** The rows of a block: the notes, or with `rows` the entries of that list in each note. */
export function expandRows(notes: readonly Note[], rows?: string): ViewRow[] {
  if (!rows) return notes.map((note) => ({ note, key: note.id, entry: null }));
  return notes.flatMap((note) => entriesOf(note, rows).map((entry, index) => ({ note, key: `${note.id}:${index}`, entry })));
}

/** The value of a field of a row: a field of the entry, or of the note when the row is a note. */
export function rowValue(row: ViewRow, field: string): unknown {
  if (row.extra && Object.hasOwn(row.extra, field)) return row.extra[field];
  return row.entry ? payloadValue(row.entry, field) : fieldValue(row.note, field);
}

// ---- prepare: the steps a view names to shape its rows (docs/views.md, docs/adr/0352) ----

export interface Prepare {
  filter?: Record<string, unknown>;
  derive?: { name: string; op: string; of: [string, string] }[];
  group?: { by: string; agg: { name: string; op: string; field?: string }[] };
  sort?: { by: string; desc: boolean };
  limit?: number;
}

/** The steps of a spec, as far as they can be read. A step that cannot be read is left out, never thrown. */
export function parsePrepare(raw: unknown): Prepare | undefined {
  if (!isRecord(raw)) return undefined;
  const prepare: Prepare = {};
  if (isRecord(raw.filter)) prepare.filter = raw.filter;
  if (Array.isArray(raw.derive)) {
    prepare.derive = raw.derive.flatMap((step) => {
      if (!isRecord(step) || typeof step.name !== "string" || typeof step.op !== "string" || !Array.isArray(step.of)) return [];
      const [a, b] = step.of;
      return typeof a === "string" && typeof b === "string" ? [{ name: step.name, op: step.op, of: [a, b] as [string, string] }] : [];
    });
  }
  if (isRecord(raw.group) && typeof raw.group.by === "string") {
    const agg = (Array.isArray(raw.group.agg) ? raw.group.agg : []).flatMap((entry) =>
      isRecord(entry) && typeof entry.name === "string" && typeof entry.op === "string"
        ? [{ name: entry.name, op: entry.op, field: typeof entry.field === "string" ? entry.field : undefined }]
        : [],
    );
    prepare.group = { by: raw.group.by, agg };
  }
  if (isRecord(raw.sort) && typeof raw.sort.by === "string") prepare.sort = { by: raw.sort.by, desc: raw.sort.dir === "desc" };
  const limit = num(raw.limit);
  if (limit !== null && Number.isInteger(limit) && limit >= 1) prepare.limit = limit;
  return prepare;
}

const asNumber = (value: unknown): number | null => (typeof value === "number" && Number.isFinite(value) ? value : null);

function passes(value: unknown, wanted: unknown): boolean {
  const values = Array.isArray(value) ? value : [value === undefined ? null : value];
  if (Array.isArray(wanted)) return values.some((entry) => wanted.includes(entry));
  if (isRecord(wanted)) {
    const number = asNumber(values[0]);
    return Object.entries(wanted).every(([op, limit]) => {
      if (op === "ne") return !values.includes(limit);
      const bound = asNumber(limit);
      if (number === null || bound === null) return false;
      return op === "gt" ? number > bound : op === "gte" ? number >= bound : op === "lt" ? number < bound : op === "lte" ? number <= bound : true;
    });
  }
  return values.includes(wanted);
}

function derived(op: string, a: number | null, b: number | null): number | null {
  if (a === null || b === null) return null;
  if (op === "diff") return a - b;
  if (op === "sum") return a + b;
  if (op === "ratio" || op === "pct_change") return b === 0 ? null : op === "ratio" ? a / b : (a - b) / Math.abs(b);
  return null;
}

function aggregate(op: string, values: number[], count: number): number | null {
  if (op === "count") return count;
  if (values.length === 0) return null;
  if (op === "sum") return values.reduce((sum, value) => sum + value, 0);
  if (op === "mean") return values.reduce((sum, value) => sum + value, 0) / values.length;
  if (op === "min") return Math.min(...values);
  if (op === "max") return Math.max(...values);
  if (op === "median") {
    const sorted = [...values].sort((x, y) => x - y);
    const middle = Math.floor(sorted.length / 2);
    return sorted.length % 2 === 1 ? sorted[middle]! : (sorted[middle - 1]! + sorted[middle]!) / 2;
  }
  return null;
}

/**
 * The rows of a block after the steps of its `prepare`: filter, derive, group, sort, limit, in this order.
 * The view names the steps and this function computes, so a number on the board is never one a model wrote.
 */
export function prepareRows(rows: readonly ViewRow[], prepare?: Prepare): ViewRow[] {
  if (!prepare) return [...rows];
  let out = [...rows];
  for (const [field, wanted] of Object.entries(prepare.filter ?? {})) out = out.filter((row) => passes(rowValue(row, field), wanted));
  for (const step of prepare.derive ?? []) {
    out = out.map((row) => {
      const value = derived(step.op, asNumber(firstValue(rowValue(row, step.of[0]))), asNumber(firstValue(rowValue(row, step.of[1]))));
      const format: FieldFormat | undefined = step.op === "pct_change" ? "change" : step.op === "ratio" && value !== null && value >= 0 && value <= 1 ? "share" : undefined;
      return { ...row, extra: { ...row.extra, [step.name]: value }, formats: format ? { ...row.formats, [step.name]: format } : row.formats };
    });
  }
  if (prepare.group) {
    const { by, agg } = prepare.group;
    const groups = new Map<string, { value: unknown; rows: ViewRow[] }>();
    for (const row of out) {
      const value = firstValue(rowValue(row, by));
      const key = JSON.stringify(value ?? null);
      const group = groups.get(key) ?? { value, rows: [] };
      group.rows.push(row);
      groups.set(key, group);
    }
    out = [...groups.values()].map((group, index) => {
      const entry: Record<string, unknown> = { [by]: group.value };
      for (const step of agg) {
        const values = step.field ? group.rows.flatMap((row) => asNumber(firstValue(rowValue(row, step.field!))) ?? []) : [];
        entry[step.name] = aggregate(step.op, values, group.rows.length);
      }
      // a path with a dot is one name here: the fields of a group are flat
      return { note: group.rows[0]!.note, key: `group:${index}`, entry: {}, extra: entry };
    });
  }
  if (prepare.sort) {
    const { by, desc } = prepare.sort;
    const rank = (row: ViewRow) => firstValue(rowValue(row, by));
    out = out
      .map((row, index) => ({ row, index, value: rank(row) }))
      .sort((a, b) => {
        const missing = Number(a.value === null || a.value === undefined) - Number(b.value === null || b.value === undefined);
        if (missing !== 0) return missing; // a row without the value goes last, in either direction
        const order = typeof a.value === "number" && typeof b.value === "number" ? a.value - b.value : String(a.value ?? "").localeCompare(String(b.value ?? ""));
        return (desc ? -order : order) || a.index - b.index;
      })
      .map((item) => item.row);
  }
  return prepare.limit ? out.slice(0, prepare.limit) : out;
}

/** The first element of a list, or the value itself. Chart and Timeline show one value per note. */
export function firstValue(value: unknown): unknown {
  return Array.isArray(value) ? (value[0] ?? null) : value;
}

// Strict equality: 1 equals 1.0, true does not equal 1, "1" does not equal 1.
const same = (value: unknown, expected: Scalar): boolean => (value === undefined ? null : value) === expected;

function matches(note: Note, field: string, expected: Scalar): boolean {
  const value = fieldValue(note, field);
  return Array.isArray(value) ? value.some((entry) => same(entry, expected)) : same(value, expected);
}

/** Turns the label of a snapshot or pair into its frame key. Other values are taken as a key. Light frames count too. */
export async function resolveFrame(repo: string, frame: string): Promise<string> {
  const manifest = await getManifest(repo);
  if (!manifest || frame === "repo") return frame;
  const frames = [...manifest.all_snapshots, ...manifest.all_pairs];
  return frames.find((entry) => entry.frame === frame || entry.label === frame)?.frame ?? frame;
}

/**
 * The current notes of one kind that match a query, sorted by valid_from and then by id.
 * Same steps and order as RunQuery in internal/view/query.go: frame, where, from and to as text, sort, limit.
 * Without a limit all matches are returned. A component that draws fewer says so itself.
 */
export async function runQuery(repo: string, query: ViewQuery): Promise<QueryResult> {
  const all = await getNotes(repo, query.kind);
  const frame = query.frame ? await resolveFrame(repo, query.frame) : null;
  const where = Object.entries(query.where ?? {});
  const { from, to } = query;

  const hits = all.filter((note) => {
    if (frame !== null && note.frame !== frame) return false;
    if (!where.every(([field, expected]) => matches(note, field, expected))) return false;
    // a bound may be a day or a second: compare on as many characters as the bound has
    if (from && note.valid_from.slice(0, from.length) < from) return false;
    if (to && note.valid_from.slice(0, to.length) > to) return false;
    return true;
  });
  hits.sort((a, b) => (a.valid_from < b.valid_from ? -1 : a.valid_from > b.valid_from ? 1 : a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
  return { notes: query.limit ? hits.slice(0, query.limit) : hits, total: hits.length };
}

/** A query as one readable line, for the caption of a block. */
export function describeQuery(query: ViewQuery): string {
  const parts = [query.kind];
  // the id of one note is no reading: the count beside the query says it is one note
  for (const [field, value] of Object.entries(query.where ?? {})) if (field !== "id") parts.push(`${field} = ${String(value)}`);
  if (query.frame) parts.push(`frame ${query.frame}`);
  if (query.from || query.to) parts.push(`${query.from ?? "start"} to ${query.to ?? "now"}`);
  if (query.limit) parts.push(`limit ${query.limit}`);
  return parts.join(", ");
}
