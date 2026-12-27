import type { ReactNode } from "react";

import type { Note } from "@/lib/types";
import { cn } from "@/lib/utils";

import { LevelChip } from "./LevelChip";
import { NoteLink } from "./NoteLink";

interface PayloadViewProps {
  repo: string;
  value: Record<string, unknown>;
  /** Top-level fields that are drawn elsewhere on the page. */
  skip?: readonly string[];
  /** Notes by id. A note id in the payload is then shown with the summary of its note. */
  notes?: ReadonlyMap<string, Note>;
}

/** What the render functions need on every level. */
interface Scope {
  repo: string;
  notes?: ReadonlyMap<string, Note>;
}

const NOTE_ID = /^n_[0-9a-f]{6,}$/;
const URL = /^https?:\/\/\S+$/;
const MAX_ITEMS = 30;
const MAX_COLUMNS = 8;

type Primitive = string | number | boolean | null | undefined;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isPrimitive(value: unknown): value is Primitive {
  return value === null || value === undefined || typeof value !== "object";
}

function label(key: string): string {
  return key.replace(/_/g, " ");
}

function primitive(scope: Scope, value: Primitive): ReactNode {
  if (value === null || value === undefined) return <span className="text-faint">none</span>;
  if (typeof value === "boolean") return value ? "yes" : "no";
  if (typeof value === "number") {
    return <span className="font-mono tabular-nums">{Number.isInteger(value) ? value : Number(value.toFixed(4))}</span>;
  }
  if (NOTE_ID.test(value)) {
    const note = scope.notes?.get(value);
    if (!note) return <NoteLink repo={scope.repo} id={value} />;
    return (
      <span className="inline-flex max-w-full items-baseline gap-2">
        <LevelChip level={note.level} />
        <NoteLink repo={scope.repo} id={value} className="min-w-0">
          {note.summary || value}
        </NoteLink>
      </span>
    );
  }
  if (URL.test(value)) {
    return (
      <a href={value} target="_blank" rel="noreferrer" className="link-line [overflow-wrap:anywhere]">
        {value}
      </a>
    );
  }
  if (value.includes("\n") || value.length > 200) return <pre className="m-0 max-h-64 overflow-auto rounded-md bg-muted px-3 py-2 text-xs leading-normal whitespace-pre-wrap">{value}</pre>;
  return <span className="whitespace-pre-wrap">{value}</span>;
}

function compact(value: unknown): ReactNode {
  return <code className="text-xs text-muted-foreground [overflow-wrap:anywhere]">{JSON.stringify(value)}</code>;
}

function more(total: number): ReactNode {
  return total > MAX_ITEMS ? <p className="mt-1 text-xs text-faint">{total - MAX_ITEMS} more are in the raw JSON.</p> : null;
}

function list(scope: Scope, items: unknown[], depth: number): ReactNode {
  if (items.length === 0) return <span className="text-faint">none</span>;
  const shown = items.slice(0, MAX_ITEMS);

  if (shown.every(isPrimitive)) {
    return (
      <>
        <ul className="m-0 flex list-none flex-wrap gap-1.5 p-0">
          {shown.map((item, index) => (
            <li key={index} className="rounded-sm bg-muted px-2 py-px text-[13px]">
              {primitive(scope, item)}
            </li>
          ))}
        </ul>
        {more(items.length)}
      </>
    );
  }

  if (shown.every(isRecord)) {
    const columns: string[] = [];
    for (const row of shown) {
      for (const key of Object.keys(row)) {
        if (!columns.includes(key) && columns.length < MAX_COLUMNS) columns.push(key);
      }
    }
    return (
      <>
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-[13px] [overflow-wrap:normal]">
            <thead>
              <tr>
                {columns.map((column) => (
                  <th key={column} className="border-b py-1.5 pr-4 text-left text-xs font-medium whitespace-nowrap text-muted-foreground">
                    {label(column)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {shown.map((row, index) => (
                <tr key={index} className="border-b last:border-0">
                  {columns.map((column) => (
                    <td key={column} className="py-1.5 pr-4 align-top">{isPrimitive(row[column]) ? primitive(scope, row[column]) : compact(row[column])}</td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {more(items.length)}
      </>
    );
  }

  return (
    <>
      <ul className="m-0 flex list-none flex-col gap-1.5 p-0">
        {shown.map((item, index) => (
          <li key={index}>{render(scope, item, depth + 1)}</li>
        ))}
      </ul>
      {more(items.length)}
    </>
  );
}

function fields(scope: Scope, value: Record<string, unknown>, depth: number, skip: readonly string[] = []): ReactNode {
  const entries = Object.entries(value).filter(([key]) => !skip.includes(key));
  if (entries.length === 0) return <span className="text-faint">empty</span>;
  return (
    <dl className={cn("m-0 grid grid-cols-[minmax(110px,max-content)_minmax(0,1fr)] gap-x-4", depth > 0 && "border-l-2 pl-3")}>
      {entries.map(([key, item]) => (
        <div key={key} className="col-span-full grid grid-cols-subgrid border-b py-2 last:border-0">
          <dt className="pt-px text-[13px] text-muted-foreground">{label(key)}</dt>
          <dd className="m-0 min-w-0 [overflow-wrap:anywhere]">{render(scope, item, depth + 1)}</dd>
        </div>
      ))}
    </dl>
  );
}

function render(scope: Scope, value: unknown, depth: number): ReactNode {
  if (isPrimitive(value)) return primitive(scope, value);
  if (Array.isArray(value)) return list(scope, value, depth);
  if (isRecord(value)) return depth < 3 ? fields(scope, value, depth) : compact(value);
  return compact(value);
}

/** The payload of a note as labelled fields. Note ids inside the payload become links. */
export function PayloadView({ repo, value, skip, notes }: PayloadViewProps) {
  return <div className="min-w-0">{fields({ repo, notes }, value, 0, skip)}</div>;
}
