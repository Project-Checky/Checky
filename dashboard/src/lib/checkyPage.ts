// What Checky sees on the page, as text that goes with every question (docs/adr/0300): the name and the
// address of the page, then its boxes with their visible lines and the data of their charts, the boxes
// in view first. The DOM is read inside the functions only, so the server can import the limits.

import { describeBox, findBoxes } from "./checkyBoxes";
import { viewOf } from "./checkyGuide";
import { currentPath } from "./demo";

/** The most page context a question carries, in characters. `checky ask --context` cuts at the same length. */
export const MAX_PAGE_CONTEXT = 4000;
/** The most text of the box a question is about. It goes first, so the page around it still has room. */
export const MAX_BOX_CONTEXT = 1500;

/** What a chart root carries (lib/chartSummary.ts, docs/adr/0301). */
const CHARTS = "[data-checky-data]";

function clean(text: string): string {
  return text.replace(/\s+/g, " ").trim();
}

function cut(text: string, max: number): string {
  if (text.length <= max) return text;
  const head = text.slice(0, max - 3);
  const space = head.lastIndexOf(" ");
  return `${(space > max / 2 ? head.slice(0, space) : head).trimEnd()}...`;
}

/**
 * The title and the lines of a box, the data of its charts first and whole: the box context of
 * describeBox shortens the second chart on, and the page context has room for all of them.
 */
function readBox(box: HTMLElement): { title: string; lines: string[] } {
  const { title, context, charts } = describeBox(box);
  const [, ...lines] = title && context.startsWith(title) ? context.split("\n") : ["", ...context.split("\n")];
  const words = lines.map(clean).filter((line) => line && !line.startsWith("Chart: "));
  return { title, lines: [...new Set([...charts.map((summary) => `Chart: ${summary}`), ...words])] };
}

/**
 * The charts of the page that sit in no box: no drop reads them, so the page context does. Each once, only
 * those the reader sees.
 */
function looseCharts(boxes: readonly HTMLElement[]): HTMLElement[] {
  return Array.from(document.querySelectorAll<HTMLElement>(`main ${CHARTS}`)).filter(
    (chart) => chart.getClientRects().length > 0 && clean(chart.dataset.checkyData ?? "") !== "" && !boxes.some((box) => box.contains(chart)),
  );
}

/** The text of the box a question is about, one line per line of the box. Its title heads the section (askRun.ts). */
export function boxText(box: HTMLElement): string {
  return cut(readBox(box).lines.join("\n"), MAX_BOX_CONTEXT);
}

function inView(box: HTMLElement): boolean {
  const rect = box.getBoundingClientRect();
  return rect.bottom > 0 && rect.top < window.innerHeight && rect.right > 0 && rect.left < window.innerWidth;
}

/** One box as compact lines: "- Title: line | line", its charts on lines of their own. */
function entry(box: HTMLElement, loose: boolean): string {
  if (loose) return `- Chart: ${clean(box.dataset.checkyData ?? "")}`;
  const { title, lines } = readBox(box);
  const charts = lines.filter((line) => line.startsWith("Chart: "));
  const rest = lines.filter((line) => !line.startsWith("Chart: ")).join(" | ");
  const head = title ? `- ${title}${rest ? `: ${rest}` : ""}` : `- ${rest}`;
  return [head, ...charts.map((chart) => `  ${chart}`)].join("\n");
}

/**
 * The page as text for the agent, at most MAX_PAGE_CONTEXT characters: the page, its address, then each
 * visible box in reading order, those in view first. `skip` is the box a question is about: it goes
 * first in a section of its own (askRun.ts), so it is left out here.
 */
export function pageContext(skip: HTMLElement | null = null): string {
  const { view } = viewOf(currentPath());
  const address = cut(`${currentPath()}${window.location.search}`, 200);
  const all = findBoxes();
  const boxes = all.filter((box) => box !== skip);
  // A chart in no box reads like a box: its summary is its line.
  const charts = looseCharts(all);
  const shown = [...boxes.filter(inView), ...charts.filter(inView)];
  const elsewhere = [...boxes.filter((box) => !inView(box)), ...charts.filter((chart) => !inView(chart))];
  const parts = [`Page "${view}" at ${address}`];
  let used = parts[0]!.length;
  const add = (line: string): boolean => {
    const room = MAX_PAGE_CONTEXT - used - 1;
    if (room < 40) return false;
    const fitted = line.length <= room ? line : cut(line, room);
    parts.push(fitted);
    used += fitted.length + 1;
    return fitted === line;
  };
  for (const [heading, group] of [["In view:", shown], ["Elsewhere on the page:", elsewhere]] as const) {
    if (group.length === 0) continue;
    if (!add(heading)) break;
    let full = true;
    for (const box of group) {
      full = add(entry(box, charts.includes(box)));
      if (!full) break;
    }
    if (!full) break;
  }
  return parts.join("\n");
}
