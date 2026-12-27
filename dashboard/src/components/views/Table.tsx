import type { ReactNode } from "react";

import { DataTable, type Column } from "@/components/DataTable";
import { Fold } from "@/components/Fold";
import { NoteLink } from "@/components/NoteLink";
import { getManifest, getNoteIndex } from "@/lib/board";
import { formatDate } from "@/lib/format";
import type { ThinkerType } from "@/lib/types";
import { cn } from "@/lib/utils";
import { expandRows, firstValue, prepareRows, rowValue, runQuery, type Prepare, type ViewQuery, type ViewRow } from "@/lib/viewQuery";

import { BlockCaption } from "./BlockCaption";
import { fieldLabel, formatRowNumber, isIsoDate, isNested, isNoteId, nestedText, plainValue } from "./values";
import { blockFrame } from "./blocks";

interface TableProps {
  repo: string;
  query: ViewQuery;
  /** Fields of the notes, one per column. */
  columns: readonly string[];
  /** Thinker name to thinker type: sets the mark that says who wrote a row. */
  thinkerTypes?: Record<string, ThinkerType>;
  /** A list inside the payload: one row per entry of it, and the columns are fields of an entry. */
  rows?: string;
  /** The heading of the block. */
  title?: string;
  /** The steps that shape the rows: filter, derive, group, sort, limit. */
  prepare?: Prepare;
  /** How a column is drawn: a bar beside the number, a pill for a word, a change with its arrow. */
  show?: Record<string, string>;
}

const MAX_COLUMNS = 12;
const MAX_ROWS = 200;
/** Rows in view. The others open on request, so a query over every snapshot does not bury the blocks below it. */
const OPEN_ROWS = 15;
const MAX_IDS = 4;
const MAX_LIST = 8;

/**
 * A 3px left edge on the first cell says a model wrote the row; deterministic rows, the quiet default,
 * get none. A decision model is dashed, so it reads apart without colour. Every first cell reserves the
 * 3px (transparent, see EDGE), so rows with and without the edge keep one text line; the colour is
 * important because it has to win over that transparent default.
 */
const AUTHOR: Partial<Record<ThinkerType, string>> = {
  llm: "[&>td:first-child]:border-l-llm-strong!",
  decision_model: "[&>td:first-child]:border-dashed! [&>td:first-child]:border-l-dm-border!",
};
const EDGE =
  "[&_td:first-child]:border-l-[3px] [&_td:first-child]:border-l-transparent [&_th:first-child]:border-l-[3px] [&_th:first-child]:border-l-transparent";

// DataTable indents its outer cells to line up with a flush Panel edge. Inside a view the block already
// sits in the padding of its card, so the outer cells start at the text edge instead.
// The first cell keeps a little padding so its text clears the author edge.
const FLUSH = "[&_td:first-child]:pl-2.5 [&_th:first-child]:pl-2.5 [&_td:last-child]:pr-0 [&_th:last-child]:pr-0";

const ARROW: Record<string, string> = { up: "↑", down: "↓", level: "→", rising: "↑", falling: "↓", flat: "→" };

const clip = (text: string, length = 72) => (text.length > length ? `${text.slice(0, length - 3)}...` : text);

/** Notes of a query as rows. Every row links to its note. */
export async function Table({ repo, query, columns, thinkerTypes = {}, rows: list, title, prepare, show = {} }: TableProps) {
  const [result, index, manifest] = await Promise.all([runQuery(repo, query), getNoteIndex(repo), getManifest(repo)]);
  const named = columns.slice(0, MAX_COLUMNS);
  const all = prepareRows(expandRows(result.notes, list), prepare);
  const rows = all.slice(0, MAX_ROWS);
  // A query without a frame returns a kind that exists per snapshot once per snapshot.
  // The rows then say which snapshot they belong to, or equal rows could not be told apart.
  const frames = new Map<string, string>([["repo", "repo"]]);
  for (const frame of [...(manifest?.all_snapshots ?? []), ...(manifest?.all_pairs ?? [])]) frames.set(frame.frame, frame.label);
  // a column that is empty in every row says nothing: it is left out, unless it is the only one
  const filled = named.filter((field) => rows.some((row) => { const value = rowValue(row, field); return !(value === undefined || value === null || value === "" || (Array.isArray(value) && value.length === 0)); }));
  const fields = filled.length > 0 ? filled : named;
  const severalFrames = !query.frame && new Set(rows.map((row) => row.note.frame)).size > 1;

  const largest = new Map<string, number>(
    Object.keys(show).map((field) => [field, Math.max(0, ...rows.map((row) => { const value = firstValue(rowValue(row, field)); return typeof value === "number" ? Math.abs(value) : 0; }))]),
  );

  const cell = (row: ViewRow, field: string): ReactNode => {
    const note = row.note;
    const value = rowValue(row, field);
    if (value === undefined || value === null || value === "" || (Array.isArray(value) && value.length === 0)) return <span className="text-faint">none</span>;
    if (field === "id" && !row.entry) return <NoteLink repo={repo} id={note.id} />;
    // a list of entries or an object is never printed as JSON: the cell says how much is inside
    if (isNested(value) && Array.isArray(value)) return <span className="text-faint">{nestedText(value)}</span>;
    if (Array.isArray(value) && value.every(isNoteId)) {
      // a list of note ids, for example the members of a topic: each one is a link
      return (
        <span className="flex flex-col items-start gap-0.5">
          {value.slice(0, MAX_IDS).map((id) => {
            const other = index.get(id);
            return (
              <NoteLink key={id} repo={repo} id={id} title={other?.summary}>
                {other?.summary ? clip(other.summary) : undefined}
              </NoteLink>
            );
          })}
          {value.length > MAX_IDS ? <span className="text-faint">and {value.length - MAX_IDS} more</span> : null}
        </span>
      );
    }
    if (typeof value === "number") {
      const text = formatRowNumber(row, field, value);
      if (show[field] === "bar") {
        // the bar is sized against the largest number of the column, so the rows compare at a glance
        const share = Math.min(1, Math.abs(value) / (largest.get(field) || 1));
        return (
          <span className="inline-flex items-center justify-end gap-2">
            <span>{text}</span>
            <span aria-hidden="true" className="block h-2 w-16 flex-none overflow-hidden rounded-sm bg-muted">
              <i className="block h-full rounded-sm bg-chart-1" style={{ width: `${(share * 100).toFixed(1)}%` }} />
            </span>
          </span>
        );
      }
      if (show[field] === "delta" || row.formats?.[field] === "change") {
        return (
          <span className="whitespace-nowrap font-medium">
            <span aria-hidden="true" className="mr-1 text-faint">{value > 0 ? "↑" : value < 0 ? "↓" : "→"}</span>
            {row.formats?.[field] === "change" || value <= 0 ? text : `+${text}`}
          </span>
        );
      }
      return text;
    }
    if (typeof value === "string" && show[field] === "badge") {
      return (
        <span className="inline-flex items-center gap-1 rounded-sm border border-border bg-muted px-2 py-0.5 text-xs font-medium whitespace-nowrap text-foreground">
          {Object.hasOwn(ARROW, value) ? <span aria-hidden="true" className="text-faint">{ARROW[value]}</span> : null}
          {value}
        </span>
      );
    }
    // a direction reads faster with its arrow
    if (typeof value === "string" && Object.hasOwn(ARROW, value)) return <span className="whitespace-nowrap"><span aria-hidden="true" className="mr-1 text-faint">{ARROW[value]}</span>{value}</span>;
    if (isIsoDate(value)) return <span className="whitespace-nowrap tabular-nums">{formatDate(value)}</span>;
    if (isNoteId(value)) {
      const other = index.get(value);
      return <NoteLink repo={repo} id={value}>{other ? other.summary || value : undefined}</NoteLink>;
    }
    // a long list, for example the 30 modules of a cycle, is cut: the note holds all of it
    const text = Array.isArray(value) && value.length > MAX_LIST ? `${plainValue(value.slice(0, MAX_LIST))} and ${value.length - MAX_LIST} more` : plainValue(value);
    if (!row.entry && (field === "summary" || field === "title")) {
      return (
        <NoteLink repo={repo} id={note.id}>
          {text}
        </NoteLink>
      );
    }
    // a short code such as "2023-01" stays on one line
    return text.length <= 16 && !text.includes(" ") ? <span className="whitespace-nowrap">{text}</span> : text;
  };

  const numeric = (field: string) => rows.length > 0 && rows.every((row) => {
    const value = rowValue(row, field);
    return value === undefined || value === null || typeof value === "number";
  }) && rows.some((row) => typeof rowValue(row, field) === "number");

  const authorRow = (row: ViewRow): string | undefined => {
    const type = thinkerTypes[row.note.thinker];
    return type ? AUTHOR[type] : undefined;
  };

  const sources = [...new Map(rows.map((row) => [row.note.id, row.note])).values()];
  // "selected" is said only when rows were left out or merged; a new column or an order selects nothing
  const prepared = Boolean(prepare && ((prepare.filter && Object.keys(prepare.filter).length > 0) || prepare.group || prepare.limit));

  const tableColumns: Column<ViewRow>[] = [
    ...(severalFrames
      ? [
          {
            id: "__frame",
            header: <span title="The snapshot or pair the note belongs to">Snapshot</span>,
            nowrap: true,
            cell: (row: ViewRow) => <span className="font-mono text-xs">{frames.get(row.note.frame) ?? row.note.frame}</span>,
          } satisfies Column<ViewRow>,
        ]
      : []),
    ...fields.map((field, position): Column<ViewRow> => {
      const isNumber = numeric(field);
      return {
        id: `${position}:${field}`,
        header: <span title={field}>{fieldLabel(field)}</span>,
        numeric: isNumber,
        nowrap: field === "valid_from" || field === "id",
        cell: (row) => cell(row, field),
      };
    }),
    // entries of a list all come from the same few notes: those are named once, below the table
    ...(fields.includes("id") || list || prepare?.group
      ? []
      : [{ id: "__note", header: "Note", nowrap: true, cell: (row: ViewRow) => <NoteLink repo={repo} id={row.note.id} className="text-[11px] text-faint no-underline hover:text-primary" /> } satisfies Column<ViewRow>]),
  ];

  return (
    <figure className={blockFrame}>
      <BlockCaption name="Table" query={query} result={result} title={title} entries={list ? { count: all.length, of: fieldLabel(list) } : undefined} prepared={prepared} />
      <div className="min-w-0">
        <DataTable
          className={cn(FLUSH, EDGE)}
          columns={tableColumns}
          rows={rows.slice(0, OPEN_ROWS)}
          rowKey={(row) => row.key}
          rowClassName={authorRow}
          empty="No note matches this query."
        />
        {rows.length > OPEN_ROWS ? (
          <Fold
            className="border-t border-border pt-2"
            contentClassName="mt-2"
            summary={
              <>
                Show {rows.length - OPEN_ROWS} more {rows.length - OPEN_ROWS === 1 ? "row" : "rows"}
                {all.length > rows.length ? ` of ${all.length.toLocaleString("en-US")}` : ""}
              </>
            }
          >
            <DataTable className={cn(FLUSH, EDGE)} columns={tableColumns} rows={rows.slice(OPEN_ROWS)} rowKey={(row) => row.key} rowClassName={authorRow} />
          </Fold>
        ) : null}
        {list && sources.length > 0 && sources.length <= 3 ? (
          <p className="mt-2 flex flex-wrap gap-x-3 gap-y-0.5 text-xs text-faint">
            <span>From</span>
            {sources.map((note) => (
              <NoteLink key={note.id} repo={repo} id={note.id} className="text-xs" title={note.summary}>
                {clip(note.summary || note.id, 90)}
              </NoteLink>
            ))}
          </p>
        ) : null}
      </div>
    </figure>
  );
}
