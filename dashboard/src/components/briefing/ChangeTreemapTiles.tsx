"use client";

import { TriangleAlert } from "lucide-react";
import { useRef, useState, type MouseEvent, type ReactNode } from "react";

import { AppLink } from "@/components/AppLink";
import { cn } from "@/lib/utils";

/** One module of the tile of the smaller modules, to choose from the list under the map. */
export interface LandedMember {
  name: string;
  /** Its merged changes, as text. */
  changes: string;
  /** A new rule break or a change of structure names it. */
  warn: boolean;
  /** The page is filtered to it: its link clears the filter. */
  selected: boolean;
  href: string;
}

/** One tile of the map, ready to draw. The numbers are already words: this file holds no data logic. */
export interface LandedTile {
  key: string;
  /** The tile of the smaller modules. It is drawn last, in the bottom right corner, and its name may wrap. */
  group: boolean;
  /** The text the tile has room for: name and count, the name alone, or none. */
  label: "full" | "name" | "none";
  /** The name as the tile shows it: one line, or two lines broken after the first hyphen. */
  lines: string[];
  /** The module, or "12 smaller modules". */
  name: string;
  /** The second line of the tile: "3 changes". */
  count: string;
  /** Place and size in percent of the map. */
  left: number;
  top: number;
  width: number;
  height: number;
  /** Background and text colour: white for no change, a blue tint for changes, grey for the smaller modules. */
  tint: string;
  /** A new rule break or a change of structure names the module: the tile gets a red frame. */
  warn: boolean;
  /** The tile is wide enough for the warning mark next to its text as well. */
  mark: boolean;
  /** Measured phrases for the line under the map: lines of code, merged changes. */
  numbers: string[];
  /** The news of the module as measured sentences. `warn` is false for news that is good, such as a removed dependency. */
  news: { text: string; warn: boolean }[];
  /** The page is filtered to this module, or to one of the smaller modules of this tile. */
  selected: boolean;
  /** The modules of the tile of the smaller modules. Empty for a tile of one module. */
  members: LandedMember[];
  /** Where a tile of one module leads: the page filtered to it, or the whole repository when it is the chosen one. */
  href: string;
  /** The text of the link in the line under the map. */
  open: string;
}

export interface LandedLayout {
  id: string;
  /** Height of the map and the widths of the box that show this layout. */
  box: string;
  tiles: LandedTile[];
}

const touchOnly = () => window.matchMedia("(hover: none)").matches;

/** The warning mark of a module that a new rule break or a change of structure names. */
function WarnMark() {
  return (
    <span className="shrink-0 rounded-full bg-card p-0.5 text-destructive">
      <TriangleAlert className="size-3" aria-hidden="true" />
    </span>
  );
}

/** The text inside a tile: the name, and the count when the tile has room for it. */
function TileText({ tile }: { tile: LandedTile }) {
  return (
    <>
      {tile.label === "none" ? null : (
        <span className="flex min-w-0 items-start gap-1">
          <span className={cn("flex min-w-0 flex-col font-semibold", tile.label === "full" ? "text-[13px] leading-4" : "text-[11px] leading-[14px]")}>
            {tile.group ? (
              // "34 smaller modules" may wrap between its words.
              <span className="line-clamp-2">{tile.name}</span>
            ) : (
              tile.lines.map((line) => (
                <span key={line} className="truncate">
                  {line}
                </span>
              ))
            )}
          </span>
          {/* A tile with a count line carries the mark there, so the name keeps the full width. */}
          {tile.mark && tile.label !== "full" ? <WarnMark /> : null}
        </span>
      )}
      {tile.label === "full" ? (
        <span className="flex min-w-0 items-center gap-1">
          <span className="truncate text-xs leading-4 tabular-nums">{tile.count}</span>
          {tile.mark ? <WarnMark /> : null}
        </span>
      ) : null}
    </>
  );
}

/**
 * The tiles of the map and the line under it. Hover or keyboard focus shows the numbers of a module in the line,
 * and a click filters the page to the module. A screen without hover has no such step, so the first tap on a
 * tile shows its numbers and the second tap (or the link in the line) filters. The tile of the smaller modules
 * opens their list under the map, where each one can be chosen. A tile too small for text keeps its name for
 * screen readers, and the line shows it like any other.
 */
export function ChangeTreemapTiles({ layouts }: { layouts: readonly LandedLayout[] }) {
  // The page draws the tiles again after a click on one. A tile is kept by its layout and key, and read from
  // the tiles of the day, so the line and the list never show the links of the page before.
  const [shownId, setShown] = useState<string | null>(null);
  /** The tile of the smaller modules whose list is open. */
  const [listedId, setListed] = useState<string | null>(null);
  const tapped = useRef<string | null>(null);
  const tiles = new Map<string, LandedTile>(layouts.flatMap((layout) => layout.tiles.map((tile) => [`${layout.id}/${tile.key}`, tile] as const)));
  const shown = shownId ? (tiles.get(shownId) ?? null) : null;
  const listed = listedId ? (tiles.get(listedId) ?? null) : null;

  const onClick = (event: MouseEvent, id: string) => {
    if (!touchOnly() || tapped.current === id) return;
    event.preventDefault();
    tapped.current = id;
    setShown(id);
  };

  const frame = (tile: LandedTile, id: string) =>
    cn(
      "absolute inset-px flex flex-col gap-0.5 overflow-hidden rounded-sm text-left no-underline ring-inset -outline-offset-4 outline-current hover:outline-2 focus-visible:outline-2",
      tile.label === "full" ? "px-2 py-1.5" : "px-1.5 py-1",
      tile.tint,
      tile.warn ? "ring-2 ring-destructive" : "ring-1 ring-foreground/10",
      shownId === id && "outline-2",
      // The chosen module keeps a thick frame, also while the pointer is on another tile.
      tile.selected && "outline-[3px]",
    );
  const label = (tile: LandedTile) => [`${tile.name}: ${tile.numbers.join(", ")}`, ...tile.news.map((item) => item.text.replace(/\.$/, ""))].join(". ");
  const place = (tile: LandedTile, children: ReactNode) => (
    <div key={tile.key} className="absolute" style={{ left: `${tile.left}%`, top: `${tile.top}%`, width: `${tile.width}%`, height: `${tile.height}%` }}>
      {children}
    </div>
  );

  return (
    <>
      <div className="@container">
        {layouts.map((layout) => (
          <div key={layout.id} className={cn("relative w-full", layout.box)}>
            {layout.tiles.map((tile) => {
              const id = `${layout.id}/${tile.key}`;
              return tile.group
                ? place(
                    tile,
                    <button
                      type="button"
                      aria-label={label(tile)}
                      aria-expanded={listedId === id}
                      onClick={() => {
                        setShown(id);
                        setListed(listedId === id ? null : id);
                      }}
                      onMouseEnter={() => setShown(id)}
                      onFocus={() => setShown(id)}
                      className={cn(frame(tile, id), "cursor-pointer")}
                    >
                      <TileText tile={tile} />
                    </button>,
                  )
                : place(
                    tile,
                    <AppLink
                      href={tile.href}
                      scroll={false}
                      aria-label={label(tile)}
                      aria-current={tile.selected ? "true" : undefined}
                      onClick={(event) => onClick(event, id)}
                      onMouseEnter={() => setShown(id)}
                      onFocus={() => setShown(id)}
                      className={frame(tile, id)}
                    >
                      <TileText tile={tile} />
                    </AppLink>,
                  );
            })}
          </div>
        ))}
      </div>

      <p className="min-h-10 text-[13px] text-muted-foreground [overflow-wrap:anywhere]">
        {shown ? (
          <>
            <span className="font-semibold text-foreground">{shown.name}</span>
            {shown.numbers.map((text) => ` · ${text}`).join("")}
            {shown.news.map((item) => (
              <span key={item.text} className={item.warn ? "text-destructive" : "text-foreground"}>
                {" · "}
                {item.text}
              </span>
            ))}
            {shown.group ? null : (
              <>
                {" · "}
                <AppLink href={shown.href} scroll={false}>
                  {shown.open}
                </AppLink>
              </>
            )}
          </>
        ) : (
          "Hover or tap a module for its numbers. A click filters the page to it."
        )}
      </p>

      {listed ? (
        <div className="flex flex-col gap-2 text-[13px]">
          <p className="font-semibold text-foreground">{listed.name}, with their merged changes</p>
          <ul className="m-0 flex list-none flex-wrap gap-x-2 gap-y-1.5 p-0">
            {listed.members.map((member) => (
              <li key={member.name}>
                <AppLink
                  href={member.href}
                  scroll={false}
                  aria-current={member.selected ? "true" : undefined}
                  title={member.selected ? "Clear the filter" : `Filter the page to ${member.name}`}
                  className={cn(
                    "inline-flex min-h-7 items-center gap-1.5 rounded-sm px-2.5 py-0.5 font-mono text-xs text-foreground no-underline ring-1 ring-inset transition-colors hover:bg-surface-hover",
                    member.warn ? "ring-destructive" : "ring-border-strong",
                    member.selected && "bg-secondary text-primary hover:bg-secondary",
                  )}
                >
                  {member.name}
                  <span className={cn("font-sans tabular-nums", member.selected ? "text-primary" : "text-muted-foreground")}>{member.changes}</span>
                </AppLink>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </>
  );
}
