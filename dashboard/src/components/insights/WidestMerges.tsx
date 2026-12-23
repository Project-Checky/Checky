import { Panel } from "@/components/Panel";
import { lookFirst } from "@/lib/briefingRows";
import { changeName, outlinedSentence, restSentence, rowSentence, SIGN_WORDS, type ModuleGroup, type Widest, type WidestRow } from "@/lib/insightsFacts";
import { comparisonPhrase, type Facts } from "@/lib/today";
import { cn } from "@/lib/utils";

// "The widest merges": one row per merged change of the comparison, one cell per module of the newest
// snapshot. The data is the field "widest" of the insights.facts note (internal/kind/news.go): the
// export holds a part of the changes only, so the page cannot count them itself (docs/adr/0326).

// The width of a cell and the gap between two cells in px. The line of the group names is computed from them.
const CELL = 11;
const GAP = 2;

const CELL_TINT = { changed: "bg-chart-1", uses: "bg-chart-1/35", none: "bg-muted" } as const;
const CELL_WORDS = { changed: "changed", uses: "imports a changed file", none: "not reached" } as const;

// A group this small has no room for its name above its cells. The cells still name their module on hover.
const NAMED_GROUP = 3;
// From this size on the label also counts the modules.
const COUNTED_GROUP = 9;

/** "server · 33 modules", the name alone for a small group, and nothing for a very small one. */
function groupLabel(group: ModuleGroup): string {
  const size = group.modules.length;
  const counted = `${size} ${size === 1 ? "module" : "modules"}`;
  if (!group.name) return size >= COUNTED_GROUP ? counted : "";
  if (size < NAMED_GROUP) return "";
  return size >= COUNTED_GROUP ? `${group.name} · ${counted}` : group.name;
}

function Swatch({ className, children }: { className: string; children: string }) {
  return (
    <span className="flex items-center gap-1.5 whitespace-nowrap">
      <span aria-hidden className={className} />
      {children}
    </span>
  );
}

interface WidestMergesProps {
  facts: Facts;
  widest: Widest;
  /** The module the page is filtered to: its column is outlined. */
  module?: string;
}

export function WidestMerges({ facts, widest, module = "" }: WidestMergesProps) {
  // A module that is not a cell of the chart has no column to outline.
  const outlined = module && widest.groups.some((group) => group.modules.includes(module)) ? module : "";
  const phrase = comparisonPhrase(facts);
  const look = lookFirst(facts);
  const marked = look ? widest.rows.some((row) => row.ref === look.ref) : false;
  const kinds = widest.signKinds;
  const groupWidth = (count: number) => count * CELL + (count - 1) * GAP;
  const caption = ["Sorted by modules reached.", marked ? "Look first is the merge with the most warning signs." : "", restSentence(widest.rest)].filter(Boolean).join(" ");

  const row = (entry: WidestRow) => {
    const changed = new Set(entry.changed);
    const uses = new Set(entry.uses);
    const first = look?.ref === entry.ref;
    const name = changeName(entry.ref);
    const signs = entry.signs.map((sign) => SIGN_WORDS[sign] ?? sign);
    return (
      <li key={entry.ref} className={cn("flex items-center gap-3 rounded-lg px-2 py-1.5", first && "bg-warning-bg")}>
        <div className={cn("sticky left-0 z-10 flex w-24 shrink-0 flex-col gap-1", first ? "bg-warning-bg" : "bg-card")}>
          {first ? <span className="text-xs leading-none font-semibold text-warning">Look first</span> : null}
          {entry.url ? (
            <a href={entry.url} target="_blank" rel="noreferrer" title={entry.title} className="w-fit text-sm leading-none font-medium text-primary no-underline hover:underline">
              {name}
            </a>
          ) : (
            <span title={entry.title} className="text-sm leading-none font-medium text-foreground">
              {name}
            </span>
          )}
          {kinds.length > 0 ? (
            <span aria-hidden title={signs.length > 0 ? signs.join(", ") : "No warning sign"} className="flex gap-[3px]">
              {kinds.map((kind) => (
                <span key={kind} className={cn("size-[7px] rounded-full", entry.signs.includes(kind) ? "bg-warning-strong" : "bg-border")} />
              ))}
            </span>
          ) : null}
          {/* On a phone the number at the right end is outside the box until the reader scrolls. */}
          <span aria-hidden className="text-[11px] leading-none text-muted-foreground sm:hidden">
            {entry.reach} {entry.reach === 1 ? "module" : "modules"}
          </span>
        </div>
        <span className="sr-only">{rowSentence(entry)}</span>
        <div aria-hidden className="flex gap-3">
          {widest.groups.map((group) => (
            <div key={group.name} className="flex gap-[2px]">
              {group.modules.map((name) => {
                const state = changed.has(name) ? "changed" : uses.has(name) ? "uses" : "none";
                return <span key={name} title={`${name}: ${CELL_WORDS[state]}`} className={cn("h-[22px] w-[11px] rounded-sm", CELL_TINT[state], name === outlined && "relative z-[1] outline-2 outline-foreground")} />;
              })}
            </div>
          ))}
        </div>
        <span aria-hidden className="ml-auto w-10 shrink-0 text-right text-base leading-none font-semibold text-chart-1 tabular-nums">
          {entry.reach}
        </span>
      </li>
    );
  };

  return (
    <Panel
      data-checky-target="widest"
      title={`${widest.rows.length === 1 ? "The widest merge" : `The ${widest.rows.length} widest merges`} ${phrase.startsWith("since ") ? phrase : `of ${phrase}`}`}
      info="One row is one merged change, one cell is one module of the newest snapshot. Dark: the merge changed a file of the module. Light: a file of the module imports a file the merge changed, by the imports of the newest snapshot. The number is how many modules both make."
    >
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-foreground">
        <Swatch className={cn("size-2.5 rounded-sm", CELL_TINT.changed)}>changed</Swatch>
        <Swatch className={cn("size-2.5 rounded-sm", CELL_TINT.uses)}>imports a changed file</Swatch>
        {kinds.length > 0 ? <Swatch className="size-2 rounded-full bg-warning-strong">{`warning sign, of ${kinds.length} ${kinds.length === 1 ? "kind" : "kinds"}`}</Swatch> : null}
      </div>
      {/* A wide matrix scrolls inside this box, never the page. */}
      <div className="overflow-x-auto">
        <div className="flex w-full min-w-max flex-col gap-1">
          <div aria-hidden className="flex gap-3 px-2 pl-[calc(0.5rem+6rem+0.75rem)] text-[11px] text-muted-foreground">
            {widest.groups.map((group) => (
              <span key={group.name} className="truncate" style={{ width: groupWidth(group.modules.length) }}>
                {groupLabel(group)}
              </span>
            ))}
          </div>
          <ol className="flex flex-col gap-1">{widest.rows.map(row)}</ol>
        </div>
      </div>
      {outlined ? <p className="text-[13px] text-foreground">{outlinedSentence(outlined, widest.rows)}</p> : null}
      <p className="text-xs text-muted-foreground">{caption}</p>
      {kinds.length > 0 ? <p className="text-xs text-muted-foreground">Warning signs: {kinds.map((kind) => SIGN_WORDS[kind] ?? kind).join(", ")}.</p> : null}
    </Panel>
  );
}
