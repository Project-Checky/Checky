import { TriangleAlert } from "lucide-react";

import { surface, surfacePad } from "@/components/surface";
import { cardTitle } from "@/components/type";
import { joinClauses, topList } from "@/lib/chartSummary";
import { formatInt } from "@/lib/format";
import { num, recList, str, strList } from "@/lib/payload";
import { comparisonPhrase, type Facts } from "@/lib/today";
import { cn } from "@/lib/utils";

import { ChangeTreemapTiles, type LandedLayout, type LandedTile } from "./ChangeTreemapTiles";
import { typeName } from "./words";

/** One module of the field `landed` of the facts (internal/kind/news.go). */
export interface Landed {
  module: string;
  /** Lines of code at the newest snapshot. */
  loc: number;
  /** Merged changes of the comparison that touched the module. */
  changes: number;
  /** Candidate types of the facts that name the module: rule-break, structure. */
  news: string[];
}

/** One tile before it has a place: one module, or the smaller modules together. */
type Cell = Landed[];

interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

// A tile holds a module name and "12 changes" in two lines from this size on. Sizes in px of the layout it is computed for.
const MIN_WIDTH = 84;
const MIN_HEIGHT = 46;
// A smaller tile holds the name alone, in small type and over two lines when it is high enough. A tile
// smaller than that has no text: its numbers show in the line under the map on hover or tap.
const NAME_WIDTH = 48;
const NAME_HEIGHT = 24;
const TWO_LINES_HEIGHT = 38;
// One more line of the name in a tile with name and count.
const LINE_HEIGHT = 16;
// A narrower tile with news shows its red frame without the warning mark, which would cut its text.
const MARK_WIDTH = 124;
// The tile of the smaller modules holds "12 smaller modules" in one line.
const REST_MIN_WIDTH = 140;
// The tile of the smaller modules holds at most this share of the lines of code, so it is never one of the
// largest tiles. As many modules as that needs get their own tile, even when some of them are small.
const REST_SHARE = 0.15;
// More tiles than this are hard to scan. Only the share of the smaller modules can call for more.
const MOST_TILES = 24;
// Modules with changes that the line under the map names for the tile of the smaller modules.
const NAMED_IN_REST = 5;

// The map is computed once per width of its box, because a treemap for a wide box is unreadable in a narrow
// one. The box shows the one that fits (container queries). The height is fixed and the width follows the
// page, so a tile is never much narrower than computed. A phone gets a higher map, so the small modules
// still have room for their names.
const LAYOUTS = [
  { id: "narrow", box: "h-[560px] @min-[30rem]:hidden", width: 300, height: 560 },
  { id: "medium", box: "h-[380px] @max-[30rem]:hidden @min-[45rem]:hidden", width: 520, height: 380 },
  { id: "wide", box: "h-[400px] @max-[45rem]:hidden", width: 800, height: 400 },
] as const;

// Grey for no change, then four blue tints. In the card colour a module without changes would read as a gap
// in the map. The strongest tint takes the card colour as text colour.
const TINT = ["bg-muted text-foreground", "bg-chart-1/10 text-foreground", "bg-chart-1/25 text-foreground", "bg-chart-1/45 text-foreground", "bg-chart-1 text-card"] as const;
// The tile of the smaller modules has no tint: it stands for several counts.
const REST_TINT = "bg-muted text-foreground";

const sum = (values: readonly number[]) => values.reduce((total, value) => total + value, 0);
const plural = (count: number, word: string) => `${formatInt(count)} ${word}${count === 1 ? "" : "s"}`;
const locOf = (cell: readonly Landed[]) => sum(cell.map((entry) => entry.loc));

/**
 * Squarified treemap (Bruls, Huizing, van Wijk): a row along the shorter side takes one more value as long as
 * the worst aspect ratio in the row does not get worse. `values` are sorted, largest first, and one box per
 * value comes back in the same order.
 */
function squarify(values: readonly number[], width: number, height: number): Box[] {
  const scale = (width * height) / sum(values);
  const boxes: Box[] = [];
  let x = 0;
  let y = 0;
  let w = width;
  let h = height;
  let row: number[] = [];

  const worst = (areas: readonly number[], side: number) => {
    const total = sum(areas);
    return Math.max((side * side * Math.max(...areas)) / (total * total), (total * total) / (side * side * Math.min(...areas)));
  };
  const place = () => {
    const total = sum(row);
    if (w >= h) {
      const column = total / h;
      let top = y;
      for (const area of row) {
        boxes.push({ x, y: top, w: column, h: area / column });
        top += area / column;
      }
      x += column;
      w -= column;
    } else {
      const band = total / w;
      let left = x;
      for (const area of row) {
        boxes.push({ x: left, y, w: area / band, h: band });
        left += area / band;
      }
      y += band;
      h -= band;
    }
    row = [];
  };

  for (const value of values) {
    const area = value * scale;
    if (row.length > 0 && worst([...row, area], Math.min(w, h)) > worst(row, Math.min(w, h))) place();
    row.push(area);
  }
  if (row.length > 0) place();
  return boxes;
}

/**
 * The single modules (sorted, largest first) and the tile of the smaller modules, in the order they are drawn.
 * The smaller modules sit in the bottom right corner, in about the shape of the whole map. The largest
 * modules fill the rows above them, the others the place left of them. Every area stays exact.
 */
function withRestLast(singles: readonly Landed[], rest: Cell, width: number, height: number): { cell: Cell; box: Box }[] {
  const cells: Cell[] = singles.map((entry) => [entry]);
  if (rest.length === 0) {
    const boxes = squarify(cells.map(locOf), width, height);
    return cells.map((cell, index) => ({ cell, box: boxes[index]! }));
  }
  const scale = (width * height) / (locOf(singles) + locOf(rest));
  const below = height * Math.sqrt((locOf(rest) * scale) / (width * height));
  let upper = 0;
  while (upper < cells.length && (locOf(singles.slice(0, upper + 1)) * scale) / width <= height - below) upper += 1;
  const top = (locOf(singles.slice(0, upper)) * scale) / width;
  const strip = height - top;
  const restWidth = (locOf(rest) * scale) / strip;
  const boxes = [
    ...squarify(cells.slice(0, upper).map(locOf), width, top),
    ...squarify(cells.slice(upper).map(locOf), width - restWidth, strip).map((box) => ({ ...box, y: box.y + top })),
    { x: width - restWidth, y: top, w: restWidth, h: strip },
  ];
  return [...cells, rest].map((cell, index) => ({ cell, box: boxes[index]! }));
}

/**
 * The tiles of one layout: the largest modules each with its own tile, and the smaller modules together in
 * one tile, drawn last. At least so many modules get their own tile that the smaller ones hold at most
 * REST_SHARE of the lines of code. More get one while every tile stays readable, up to MOST_TILES.
 */
function placed(modules: readonly Landed[], width: number, height: number): { cell: Cell; box: Box }[] {
  const total = locOf(modules);
  let fewest = 0;
  while (fewest < modules.length && locOf(modules.slice(fewest)) > REST_SHARE * total) fewest += 1;
  // One module left over is its own tile.
  if (modules.length - fewest === 1) fewest += 1;
  let tiles: { cell: Cell; box: Box }[] = [];
  for (let single = Math.max(fewest, Math.min(modules.length, MOST_TILES)); single >= fewest; single -= 1) {
    const rest = modules.slice(single);
    if (rest.length === 1) continue;
    tiles = withRestLast(modules.slice(0, single), rest, width, height);
    if (tiles.every(({ cell, box }) => box.w >= (cell.length > 1 ? REST_MIN_WIDTH : MIN_WIDTH) && box.h >= MIN_HEIGHT)) break;
  }
  return tiles;
}

/** How much text a tile of this size holds: the name and the count, the name alone, or none. */
function labelOf(box: Box): LandedTile["label"] {
  if (box.w >= MIN_WIDTH && box.h >= MIN_HEIGHT) return "full";
  return box.w < NAME_WIDTH || box.h < NAME_HEIGHT ? "none" : "name";
}

/**
 * The name of a module in the lines of its tile. Many names share a start ("client-exercise", "client-exam"),
 * so a tile with room for one more line breaks the name after its first hyphen, and the part that tells the
 * modules apart stays readable. Each line is cut with an ellipsis when it is still too long.
 */
function nameLines(name: string, box: Box, label: LandedTile["label"]): string[] {
  const cut = name.indexOf("-");
  const room = box.h >= (label === "full" ? MIN_HEIGHT + LINE_HEIGHT : TWO_LINES_HEIGHT);
  return cut > 0 && cut < name.length - 1 && room ? [name.slice(0, cut + 1), name.slice(cut + 1)] : [name];
}

/** "since Thursday", "in the last 30 days", "since Feb 2025": the comparison at the end of a sentence. */
export function sinceWords(facts: Facts): string {
  const phrase = comparisonPhrase(facts);
  return phrase.startsWith("since ") ? phrase : `in ${phrase}`;
}

/** The modules of the field `landed` of the facts, the largest first. */
export function landedModules(facts: Facts): Landed[] {
  return recList(facts.note.payload.landed)
    .map((entry) => ({ module: str(entry.module), loc: num(entry.loc) ?? 0, changes: num(entry.changes) ?? 0, news: strList(entry.news) }))
    .filter((entry) => entry.module.length > 0)
    .sort((a, b) => b.loc - a.loc || a.module.localeCompare(b.module));
}

/**
 * The news of a module in words: the measured titles of the candidates that name it. A rule break that
 * is gone, or a dependency that was removed, is news but no warning.
 */
export function moduleNews(facts: Facts, entry: Landed): LandedTile["news"] {
  const named = facts.candidates.filter((candidate) => entry.news.includes(candidate.type) && candidate.modules.includes(entry.module));
  if (named.length === 0) return entry.news.map((type) => ({ text: typeName(type), warn: true }));
  return named.map((candidate) => ({ text: candidate.title, warn: candidate.direction !== "better" }));
}

interface ChangeTreemapProps {
  /** The facts of the chosen comparison. The map reads their field `landed`. */
  facts: Facts;
  /** The module the page is filtered to, or empty. */
  selected?: string;
  /** The address of the page filtered to a module, and without a module the address of the whole repository. */
  hrefFor: (module?: string) => string;
  className?: string;
}

/**
 * "Changes by module": every module as a tile. The size is its lines of code, the tint is the number
 * of merged changes of the chosen comparison that touched it, and a red frame marks a module that a new
 * rule break or a change of structure names. A tile filters the page to its module (docs/adr/0334), and the
 * tile of the chosen module clears the filter. The tile of the smaller modules lists them, each to choose.
 */
export function ChangeTreemap({ facts, selected = "", hrefFor, className }: ChangeTreemapProps) {
  const modules = landedModules(facts);
  const since = sinceWords(facts);
  const frame = cn("flex min-w-0 flex-col gap-3", surface, surfacePad, className);
  const title = <h2 className={cardTitle}>Changes by module</h2>;

  // Facts written before the field existed. The tile keeps its place, so the page does not shift.
  if (sum(modules.map((entry) => entry.loc)) <= 0) {
    return (
      <section data-checky-target="landed" data-checky-sources={facts.note.id} className={frame}>
        {title}
        <p className="text-sm text-muted-foreground">These facts hold no module sizes.</p>
      </section>
    );
  }

  const most = Math.max(...modules.map((entry) => entry.changes));
  // Four steps on a square-root scale: most modules see few changes, and those must still differ.
  // Step s ends at most * (s / 4)^2, so the legend and the tiles use the same whole numbers.
  const upper = (step: number) => Math.floor((most * step * step) / 16);
  const stepOf = (changes: number) => (changes <= 0 ? 0 : ([1, 2, 3].find((step) => changes <= upper(step)) ?? 4));
  const legend = [1, 2, 3, 4].flatMap((step) => {
    const from = upper(step - 1) + 1;
    const to = upper(step);
    return from > to ? [] : [{ step, text: from === to ? formatInt(from) : `${formatInt(from)} to ${formatInt(to)}` }];
  });

  const newsOf = (entry: Landed) => moduleNews(facts, entry);

  const tile = (cell: Cell, box: Box, width: number, height: number): LandedTile => {
    const place = { left: (box.x / width) * 100, top: (box.y / height) * 100, width: (box.w / width) * 100, height: (box.h / height) * 100 };
    const first = cell[0]!;
    if (cell.length === 1) {
      return {
        ...place,
        key: first.module,
        group: false,
        label: labelOf(box),
        lines: nameLines(first.module, box, labelOf(box)),
        name: first.module,
        count: plural(first.changes, "change"),
        tint: TINT[stepOf(first.changes)]!,
        warn: newsOf(first).some((item) => item.warn),
        mark: box.w >= MARK_WIDTH && newsOf(first).some((item) => item.warn),
        numbers: [`${formatInt(first.loc)} lines of code`, `${plural(first.changes, "merged change")} ${since}`],
        news: newsOf(first),
        selected: first.module === selected,
        members: [],
        href: first.module === selected ? hrefFor() : hrefFor(first.module),
        open: first.module === selected ? "Clear the filter" : `Filter the page to ${first.module}`,
      };
    }
    // The smaller modules together. One change can touch several of them, so their counts are not added:
    // the tile says how many of the modules changed.
    const changed = cell.filter((entry) => entry.changes > 0).sort((a, b) => b.changes - a.changes || a.module.localeCompare(b.module));
    // One sentence per piece of news, with the modules of the tile it names in front.
    const news = new Map<string, { names: string[]; warn: boolean }>();
    for (const entry of cell) for (const item of newsOf(entry)) news.set(item.text, { names: [...(news.get(item.text)?.names ?? []), entry.module], warn: item.warn });
    const namedChanged = changed.slice(0, NAMED_IN_REST).map((entry) => `${entry.module} (${formatInt(entry.changes)})`);
    if (changed.length > NAMED_IN_REST) namedChanged.push(`${formatInt(changed.length - NAMED_IN_REST)} more`);
    return {
      ...place,
      key: `rest:${cell.length}`,
      group: true,
      label: labelOf(box),
      lines: [`${formatInt(cell.length)} smaller modules`],
      name: `${formatInt(cell.length)} smaller modules`,
      count: `${formatInt(changed.length)} with changes`,
      tint: REST_TINT,
      warn: [...news.values()].some((item) => item.warn),
      mark: box.w >= MARK_WIDTH && [...news.values()].some((item) => item.warn),
      numbers: [
        `${formatInt(locOf(cell))} lines of code together`,
        changed.length > 0 ? `${formatInt(changed.length)} of them with merged changes ${since}: ${namedChanged.join(", ")}` : `no merged changes ${since}`,
      ],
      news: [...news].map(([text, item]) => ({ text: `${item.names.join(", ")}: ${text}`, warn: item.warn })),
      selected: cell.some((entry) => entry.module === selected),
      // The modules with the most changes first, so the ones a reader looks for stand in front.
      members: [...cell]
        .sort((a, b) => b.changes - a.changes || a.module.localeCompare(b.module))
        .map((entry) => ({
          name: entry.module,
          changes: formatInt(entry.changes),
          warn: newsOf(entry).some((item) => item.warn),
          selected: entry.module === selected,
          href: entry.module === selected ? hrefFor() : hrefFor(entry.module),
        })),
      href: "",
      open: "",
    };
  };

  const layouts: LandedLayout[] = LAYOUTS.map((layout) => ({
    id: layout.id,
    box: layout.box,
    tiles: placed(modules, layout.width, layout.height).map(({ cell, box }) => tile(cell, box, layout.width, layout.height)),
  }));
  const swatch = "inline-block size-2.5 shrink-0 rounded-sm ring-inset";
  // What Checky reads of the map: where most changes landed, how many modules changed, the largest
  // modules, and the ones with news. From the modules, not from the tiles: a small module has no tile.
  const changedModules = modules.filter((entry) => entry.changes > 0);
  const warned = modules.filter((entry) => newsOf(entry).some((item) => item.warn)).map((entry) => entry.module);
  const data = joinClauses([
    changedModules.length > 0 ? `most merged changes ${since}: ${topList(changedModules.map((entry) => ({ name: entry.module, value: entry.changes })), 4)}` : `no merged changes ${since}`,
    `${changedModules.length} of ${plural(modules.length, "module")} changed`,
    `largest by lines of code: ${topList(modules.map((entry) => ({ name: entry.module, value: entry.loc })), 3)}`,
    warned.length > 0 ? `new rule break or change of structure in ${warned.slice(0, 4).join(", ")}${warned.length > 4 ? ` and ${warned.length - 4} more` : ""}` : "",
  ]);

  return (
    <section data-checky-target="landed" data-checky-data={data} data-checky-sources={facts.note.id} className={frame}>
      <header className="flex min-w-0 flex-col gap-0.5">
        {title}
        <p className="text-sm text-muted-foreground">
          {plural(modules.length, "module")}. Size is lines of code, colour is merged changes {since}.
        </p>
      </header>

      <ul className="m-0 flex list-none flex-wrap items-center gap-x-3 gap-y-1 p-0 text-xs text-muted-foreground" aria-label="Legend">
        <li>Merged changes:</li>
        <li className="flex items-center gap-1.5 tabular-nums">
          <span className={cn(swatch, "ring-1 ring-foreground/10", TINT[0])} aria-hidden="true" />0
        </li>
        {legend.map((entry) => (
          <li key={entry.step} className="flex items-center gap-1.5 tabular-nums">
            <span className={cn(swatch, "ring-1 ring-foreground/10", TINT[entry.step])} aria-hidden="true" />
            {entry.text}
          </li>
        ))}
        <li className="flex items-center gap-1.5">
          <span className={cn(swatch, "ring-2 ring-destructive")} aria-hidden="true" />
          <TriangleAlert className="size-3 text-destructive" aria-hidden="true" />
          New rule break or change of structure
        </li>
      </ul>

      <ChangeTreemapTiles layouts={layouts} />
    </section>
  );
}
