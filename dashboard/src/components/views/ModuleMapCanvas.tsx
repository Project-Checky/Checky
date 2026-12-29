"use client";

import { Search } from "lucide-react";
import { usePathname, useSearchParams } from "next/navigation";
import { useCallback, useEffect, useId, useMemo, useState, type ReactNode } from "react";

import { AppLink } from "@/components/AppLink";
import { LegendDivider, LegendItem, LegendRow } from "@/components/flow/Legend";
import { FLOATING_NOTICE } from "@/components/flow/marks";
import { NoteLink } from "@/components/NoteLink";
import { Segmented, segmentItemClass, segmentTrackClass } from "@/components/Segmented";
import { rowButton } from "@/components/surface";
import { Chip } from "@/components/Chip";
import { subTitle } from "@/components/type";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Slider } from "@/components/ui/slider";
import { BASE_PATH } from "@/lib/demo";
import { mapHref, moduleHref } from "@/lib/links";
import { CHORDS_PARAM, COLOUR_PARAM, measureLabel, type MapOverlay } from "@/lib/moduleFacts";
import { cn } from "@/lib/utils";

import { MapMeasureLegend } from "./MapMeasureLegend";
import { ModuleRing, ringLabels, type RingPart } from "./ModuleRing";
import type { EdgeDetail, MapData, MapInitial, MapNode } from "./mapTypes";

interface ModuleMapCanvasProps {
  data: MapData;
  /** Modules to mark, for example the modules of a finding. */
  highlight: string[];
  initial?: MapInitial;
  /** Writes the state of the controls into the address, so the picture can be linked. */
  syncUrl?: boolean;
  /** Colours and co-change chords from a module.facts note (lib/moduleFacts.ts). Without it the map draws the structure. */
  overlay?: MapOverlay | null;
}

type EdgeRef = { src: string; dst: string };
/** One reference of the module in focus: the edge, the module at its other end, and its weight. */
type Neighbour = { index: number; name: string; weight: number };

const INT = new Intl.NumberFormat("en-US");

function parseEdge(value: string | undefined): EdgeRef | null {
  if (!value) return null;
  const at = value.indexOf("->");
  if (at <= 0 || at + 2 >= value.length) return null;
  return { src: value.slice(0, at), dst: value.slice(at + 2) };
}

const SIDE_TITLE = subTitle;
const DIM_TEXT = "text-[13px] text-muted-foreground";
const SIDE_LINK = "text-[13px] link-line";
const MEMBER_LINK = "font-mono text-xs text-foreground hover:text-primary hover:underline";

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-baseline justify-between gap-3 border-b border-border py-1.5 text-[13px] last:border-b-0">
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="m-0 text-right font-mono tabular-nums">{children}</dd>
    </div>
  );
}

function Facts({ node, measure }: { node: MapNode; measure?: { label: string; shown: string; counts: string } }) {
  return (
    <dl className="m-0 flex flex-col">
      {measure ? (
        <Fact label={measure.label}>
          <span title={measure.counts}>{measure.shown}</span>
        </Fact>
      ) : null}
      {node.group ? <Fact label="Group">{node.group}</Fact> : null}
      <Fact label="Files">{INT.format(node.files)}</Fact>
      <Fact label="Lines of code">{INT.format(node.loc)}</Fact>
      <Fact label="Cycle">{node.cycle === -1 ? "no" : "yes"}</Fact>
      <Fact label="Findings">{node.findings}</Fact>
    </dl>
  );
}

/** One part of the side panel. `box` makes it a drop target for Checky with that title. */
function SideBlock({ title, count, action, box, children }: { title: ReactNode; count?: number; action?: ReactNode; box?: string; children: ReactNode }) {
  return (
    <section data-checky-box={box ? "" : undefined} data-checky-title={box} className="flex min-w-0 flex-col gap-2 border-b border-border p-4 last:border-b-0">
      <div className="flex items-center justify-between gap-2">
        <h3 className={SIDE_TITLE}>
          {title}
          {count !== undefined ? <span className="ml-1.5 font-mono font-normal text-muted-foreground tabular-nums">{count}</span> : null}
        </h3>
        {action}
      </div>
      {children}
    </section>
  );
}

function CloseButton({ onClick }: { onClick: () => void }) {
  return (
    <Button type="button" variant="ghost" size="xs" onClick={onClick}>
      Close
    </Button>
  );
}

/** Rows of a neighbour list before "Show all". */
const NEIGHBOURS_SHOWN = 6;

interface NeighbourListProps {
  title: string;
  rows: Neighbour[];
  /** The colour of the bars: the one the chords of this direction have in the ring. */
  bar: string;
  /** The heaviest reference of the module, so the bars of both lists share one scale. */
  strongest: number;
  onPick: (index: number) => void;
  onPoint: (index: number) => void;
}

/** What the module in focus uses, or what uses it: one row per module, heaviest first. A row opens its edge. */
function NeighbourList({ title, rows, bar, strongest, onPick, onPoint }: NeighbourListProps) {
  const [all, setAll] = useState(false);
  const shown = all ? rows : rows.slice(0, NEIGHBOURS_SHOWN);
  return (
    <div className="flex min-w-0 flex-col gap-1">
      <h4 className={cn(subTitle, "flex items-baseline gap-1.5")}>
        {title}
        <span className="font-mono text-xs font-normal text-muted-foreground tabular-nums">{rows.length}</span>
      </h4>
      {rows.length === 0 ? (
        <p className="text-xs text-faint">none</p>
      ) : (
        <ul className="m-0 flex list-none flex-col p-0" onPointerLeave={() => onPoint(-1)}>
          {shown.map((row) => (
            <li key={row.index}>
              <button
                type="button"
                className={cn(rowButton, "group/row relative flex w-full cursor-pointer items-baseline justify-between gap-3 outline-none focus-visible:ring-2 focus-visible:ring-ring")}
                onClick={() => onPick(row.index)}
                onPointerEnter={() => onPoint(row.index)}
                onFocus={() => onPoint(row.index)}
                onBlur={() => onPoint(-1)}
              >
                <span className="truncate font-mono text-xs text-foreground group-hover/row:text-primary" title={row.name}>
                  {row.name}
                </span>
                <span className="font-mono text-xs text-muted-foreground tabular-nums">{INT.format(row.weight)}</span>
                <span
                  className={cn("absolute bottom-0 left-2 h-0.5 rounded-full", bar)}
                  style={{ width: `calc((100% - 1rem) * ${Math.max(0.02, row.weight / Math.max(1, strongest)).toFixed(3)})` }}
                  aria-hidden="true"
                />
              </button>
            </li>
          ))}
        </ul>
      )}
      {rows.length > NEIGHBOURS_SHOWN ? (
        <Button type="button" variant="link" size="sm" className="ml-2 self-start text-xs" onClick={() => setAll((value) => !value)}>
          {all ? "Show fewer" : `Show all ${rows.length}`}
        </Button>
      ) : null}
    </div>
  );
}

/** A chord as the legend draws it: the same needle as in the ring, from the wide end to the point. */
function ChordSwatch({ tone }: { tone: string }) {
  return (
    <svg width="26" height="10" viewBox="0 0 26 10" className="shrink-0" aria-hidden="true">
      <path d="M1 2.6 C9 3.4 17 4.6 25 5 C17 5.4 9 6.6 1 7.4 Z" className={tone} />
    </svg>
  );
}

const ALL_GROUPS = "__all__";
/** Up to this many groups are buttons next to each other; more are a menu. */
const MAX_GROUP_BUTTONS = 4;
const SEGMENT_BUTTON = cn(segmentItemClass, "cursor-pointer aria-pressed:bg-primary aria-pressed:text-primary-foreground aria-pressed:[&_*]:text-inherit");

/** The interactive part of the module map: the rings, their controls and the panel next to them. */
export function ModuleMapCanvas({ data: base, highlight, initial, syncUrl = false, overlay = null }: ModuleMapCanvasProps) {
  const minLabel = useId();
  const searchParams = useSearchParams();
  const pathname = usePathname();
  // With the co-change chords the edges of the map are the pairs that change together, so every filter, focus
  // and list below works on them. The canvas is keyed by the chords, so a switch starts it afresh from the address.
  const pairs = overlay?.pairs ?? null;
  const data = useMemo<MapData>(
    () => (pairs ? { ...base, edges: pairs.edges, weights: [...new Set(pairs.edges.map((item) => item[2]))].sort((a, b) => a - b) } : base),
    [base, pairs],
  );
  const measure = overlay?.measure ?? null;
  const shade = useMemo(() => measure?.cells.map((cell) => cell.level), [measure]);
  const shadeText = useMemo(() => measure?.cells.map((cell) => `${measure.label.toLowerCase()} ${cell.shown}`), [measure]);

  const byId = useMemo(() => new Map(data.nodes.map((node) => [node.id, node])), [data]);
  const startIndex = useMemo(() => {
    const index = data.weights.findIndex((weight) => weight >= (initial?.min ?? 1));
    return index === -1 ? Math.max(0, data.weights.length - 1) : index;
  }, [data, initial?.min]);

  const [query, setQuery] = useState(initial?.q ?? "");
  const [group, setGroup] = useState(initial?.group && data.groups.includes(initial.group) ? initial.group : "");
  const [minIndex, setMinIndex] = useState(startIndex);
  // The address follows the slider when it is let go (or a key sets it), not on every step of a drag.
  const [committedIndex, setCommittedIndex] = useState(startIndex);
  const [cyclesOnly, setCyclesOnly] = useState(initial?.cycles === true && data.cycles.length > 0);
  const [selected, setSelected] = useState<string | null>(initial?.select && byId.has(initial.select) ? initial.select : null);
  // A pair that changes together has no references to open.
  const [edge, setEdge] = useState<EdgeRef | null>(pairs ? null : parseEdge(initial?.edge));
  const [hover, setHover] = useState<string | null>(null);
  const [focused, setFocused] = useState<string | null>(null);
  // An edge named by a row of the panel, so its chord lights up in the ring.
  const [pointed, setPointed] = useState(-1);
  const [detail, setDetail] = useState<{ key: string; value: EdgeDetail | null; stale?: boolean } | null>(null);

  const minWeight = data.weights[minIndex] ?? 1;
  const committedWeight = data.weights[committedIndex] ?? 1;
  const needle = query.trim().toLowerCase();

  const visibility = useMemo(() => {
    // What the filters alone let through. Every edge but the selected one is judged against this set.
    const inFilter = data.nodes.map((node) => (group === "" || node.group === group) && (!cyclesOnly || node.cycle !== -1));
    const passes = ([src, dst, weight]: MapData["edges"][number]): boolean => {
      const a = data.nodes[src];
      const b = data.nodes[dst];
      return Boolean(a && b && inFilter[src] && inFilter[dst] && weight >= minWeight && (!cyclesOnly || (a.cycle !== -1 && a.cycle === b.cycle)));
    };
    // The selected edge and its two modules stay in the picture, whatever the filters say.
    // Only that edge gets the exception: its modules bring no other hidden edge back.
    const selectedIndex = edge ? data.edges.findIndex(([src, dst]) => data.nodes[src]?.id === edge.src && data.nodes[dst]?.id === edge.dst) : -1;
    const selectedEdge = data.edges[selectedIndex];
    const kept = selectedEdge !== undefined && !passes(selectedEdge);
    const nodeShown = [...inFilter];
    if (selectedEdge) {
      nodeShown[selectedEdge[0]] = true;
      nodeShown[selectedEdge[1]] = true;
    }
    let edges = 0;
    const edgeShown = data.edges.map((item, index) => {
      const shown = index === selectedIndex || passes(item);
      if (shown) edges++;
      return shown;
    });
    return { nodeShown, edgeShown, nodes: nodeShown.filter(Boolean).length, edges, kept, selectedIndex };
  }, [data, group, cyclesOnly, minWeight, edge]);

  // A hit of the search is a module in the picture. One hidden by the filters would fade everything else for nothing.
  const matches = useMemo(
    () => (needle ? data.nodes.filter((node, index) => visibility.nodeShown[index] && node.id.toLowerCase().includes(needle)).map((node) => node.id) : []),
    [data, needle, visibility],
  );
  // A selected module the filters hide is not in the picture and pins nothing. One hit of the search counts as a selection.
  const selectedShown = selected !== null && visibility.nodeShown[data.nodes.findIndex((node) => node.id === selected)] ? selected : null;
  const pinned = selectedShown ?? (matches.length === 1 ? (matches[0] ?? null) : null);

  const active = hover ?? focused ?? pinned;
  const activeIndex = useMemo(() => {
    const index = active ? data.nodes.findIndex((node) => node.id === active) : -1;
    return index !== -1 && visibility.nodeShown[index] ? index : -1;
  }, [data, active, visibility]);

  // Who stays at full strength: the module in focus and its neighbours, or the two ends of the
  // selected edge, or the search hits. Everything else fades.
  const focus = useMemo(() => {
    const keep = new Set<string>();
    const near = new Set<number>();
    if (activeIndex !== -1) {
      keep.add(data.nodes[activeIndex]!.id);
      data.edges.forEach(([src, dst], index) => {
        if (!visibility.edgeShown[index] || (src !== activeIndex && dst !== activeIndex)) return;
        near.add(index);
        keep.add(data.nodes[src]?.id ?? "");
        keep.add(data.nodes[dst]?.id ?? "");
      });
      return { dimming: true, keep, near };
    }
    if (edge && visibility.selectedIndex !== -1) {
      keep.add(edge.src);
      keep.add(edge.dst);
      return { dimming: true, keep, near };
    }
    if (matches.length > 0) {
      for (const id of matches) keep.add(id);
      return { dimming: true, keep, near };
    }
    return { dimming: false, keep, near };
  }, [data, activeIndex, edge, matches, visibility]);

  // The references of the module in focus, heaviest first, for the two lists of the panel.
  const neighbours = useMemo(() => {
    const uses: Neighbour[] = [];
    const usedBy: Neighbour[] = [];
    for (const index of focus.near) {
      const [src, dst, weight] = data.edges[index]!;
      if (src === activeIndex) uses.push({ index, name: data.nodes[dst]!.id, weight });
      else usedBy.push({ index, name: data.nodes[src]!.id, weight });
    }
    const order = (a: Neighbour, b: Neighbour) => b.weight - a.weight || a.name.localeCompare(b.name);
    return { uses: uses.sort(order), usedBy: usedBy.sort(order), strongest: Math.max(1, ...uses.map((row) => row.weight), ...usedBy.map((row) => row.weight)) };
  }, [data, focus, activeIndex]);

  const marked = useMemo(() => new Set(highlight), [highlight]);
  const maxWeight = useMemo(() => Math.max(2, ...data.edges.map((item) => item[2])), [data]);
  const maxLoc = useMemo(() => Math.max(1, ...data.nodes.map((node) => node.loc)), [data]);

  // Groups that share no edge are separate graphs and get a ring each. Otherwise all modules stand on one ring.
  const parts = useMemo<RingPart[]>(() => {
    const separate = data.groups.length > 1 && data.groups.length <= MAX_GROUP_BUTTONS && data.edges.every(([src, dst]) => data.nodes[src]?.group === data.nodes[dst]?.group);
    // Modules without a group are a part of their own, after the named ones.
    const all = data.nodes.some((node) => node.group === "") ? [...data.groups, ""] : data.groups;
    const names = separate ? all.filter((name) => group === "" || name === group) : [group];
    return names
      .map((name) => {
        const inPart = (index: number) => visibility.nodeShown[index] === true && (!separate || data.nodes[index]?.group === name);
        const members = data.nodes.map((_, index) => index).filter(inPart);
        // Most used first: the modules everything depends on stand at the top, and their chords fan out from there.
        members.sort((a, b) => data.nodes[b]!.fanIn - data.nodes[a]!.fanIn || data.nodes[b]!.loc - data.nodes[a]!.loc || a - b);
        const edges = data.edges.map((_, index) => index).filter((index) => visibility.edgeShown[index] === true && inPart(data.edges[index]![0]) && inPart(data.edges[index]![1]));
        return { title: name, members, edges };
      })
      .filter((part) => part.members.length > 0);
  }, [data, group, visibility]);

  const labels = useMemo(() => parts.map((part) => ringLabels(data, part.members)), [data, parts]);
  const reach = Math.max(0, ...labels.map((entry) => entry.reach));

  // The samples of an edge stay on the server until the edge is opened.
  const edgeKey = edge ? `${edge.src}->${edge.dst}` : null;
  useEffect(() => {
    if (!edge || !edgeKey) return;
    const abort = new AbortController();
    // The id of the graph note goes along: the answer must come from the graph this map was drawn from.
    const params = new URLSearchParams({ src: edge.src, dst: edge.dst, graph: data.graphNote });
    if (data.snapshot) params.set("snapshot", data.snapshot);
    fetch(`${BASE_PATH}/api/${encodeURIComponent(data.repo)}/edge?${params.toString()}`, { signal: abort.signal })
      .then(async (response) => {
        // 409: a new export gave the snapshot another graph note after this page was loaded.
        if (response.status === 409) return { key: edgeKey, value: null, stale: true };
        return { key: edgeKey, value: response.ok ? ((await response.json()) as EdgeDetail) : null };
      })
      .then(setDetail)
      .catch(() => {
        if (!abort.signal.aborted) setDetail({ key: edgeKey, value: null });
      });
    return () => abort.abort();
  }, [data.repo, data.snapshot, data.graphNote, edge, edgeKey]);

  // Keep the state in the address without a round trip to the server.
  const lightest = data.weights[0] ?? 1;
  useEffect(() => {
    if (!syncUrl) return;
    const url = new URL(window.location.href);
    const set = (key: string, value: string | null) => {
      if (value === null || value === "") url.searchParams.delete(key);
      else url.searchParams.set(key, value);
    };
    set("q", query.trim() || null);
    set("group", group || null);
    set("cycles", cyclesOnly ? "1" : null);
    set("min", committedWeight !== lightest ? String(committedWeight) : null);
    set("select", selected);
    set("edge", edgeKey);
    const next = `${url.pathname}${url.search}`;
    if (next !== `${window.location.pathname}${window.location.search}`) window.history.replaceState(null, "", next);
  }, [syncUrl, query, group, cyclesOnly, committedWeight, selected, edgeKey, lightest]);

  const pickEdge = useCallback(
    (index: number) => {
      if (pairs) return;
      const item = data.edges[index];
      const src = item ? data.nodes[item[0]] : undefined;
      const dst = item ? data.nodes[item[1]] : undefined;
      if (src && dst) setEdge({ src: src.id, dst: dst.id });
      // The row that named the edge goes away with its list and never reports that the pointer left.
      setPointed(-1);
    },
    [data, pairs],
  );
  // A group shows only its own modules, so a selection in another group goes with the switch.
  const chooseGroup = useCallback(
    (name: string) => {
      setGroup(name);
      if (name === "") return;
      setEdge((current) => (current && byId.get(current.src)?.group !== name ? null : current));
      setSelected((current) => (current && byId.get(current)?.group !== name ? null : current));
    },
    [byId],
  );
  // A click on the selected module lets it go.
  // A click also gives the module the keyboard focus, which must not keep it in focus after it is let go.
  const selectModule = useCallback((id: string) => {
    setEdge(null);
    setFocused(null);
    setSelected((current) => (current === id ? null : id));
  }, []);
  const clear = useCallback(() => {
    setEdge(null);
    setSelected(null);
    setFocused(null);
  }, []);

  // The two switches of the note live in the address and are drawn on the server (the table follows the colour).
  // A link keeps every param, the state of the controls as the sync above writes it, and changes its own.
  const switchHref = (changes: Record<string, string | null>) => {
    const params = new URLSearchParams(searchParams.toString());
    const put = (key: string, value: string | null) => (value === null || value === "" ? params.delete(key) : params.set(key, value));
    put("q", query.trim() || null);
    put("group", group || null);
    put("cycles", cyclesOnly ? "1" : null);
    put("min", committedWeight !== lightest ? String(committedWeight) : null);
    put("select", selected);
    put("edge", edgeKey);
    for (const [key, value] of Object.entries(changes)) put(key, value);
    const text = params.toString();
    return text ? `${pathname}?${text}` : pathname;
  };
  const panelMeasure = (index: number) => {
    const cell = measure?.cells[index];
    return measure && cell ? { label: measure.label, shown: cell.shown, counts: cell.counts } : undefined;
  };

  const shownDetail = detail && detail.key === edgeKey ? detail : null;
  const panelNode = !edge && activeIndex !== -1 ? data.nodes[activeIndex] : undefined;
  const hidden = data.edges.length - visibility.edges;

  return (
    <div
      className="flex min-w-0 flex-col overflow-hidden rounded-lg bg-card shadow-card"
      onKeyDown={(event) => {
        if (event.key === "Escape") clear();
      }}
    >
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 border-b border-border px-4 py-2.5" role="group" aria-label="Map controls">
        <label className="relative flex items-center max-sm:w-full">
          <span className="sr-only">Search modules</span>
          <Search className="pointer-events-none absolute left-3 size-3.5 text-muted-foreground" aria-hidden="true" />
          <Input
            type="search"
            value={query}
            placeholder="Search modules"
            onChange={(event) => {
              setQuery(event.target.value);
              setSelected(null);
            }}
            className="h-8 w-48 pl-8 text-[13px] max-sm:w-full"
          />
        </label>
        {data.groups.length > 1 && data.groups.length <= MAX_GROUP_BUTTONS ? (
          <div className={segmentTrackClass} role="group" aria-label="Group">
            {["", ...data.groups].map((name) => (
              <button key={name} type="button" className={SEGMENT_BUTTON} aria-pressed={group === name} onClick={() => chooseGroup(name)}>
                {name === "" ? "All" : name}
              </button>
            ))}
          </div>
        ) : data.groups.length > 1 ? (
          <Select value={group || ALL_GROUPS} onValueChange={(next) => chooseGroup(next === ALL_GROUPS ? "" : next)}>
            <SelectTrigger size="sm" className="max-w-56 text-[13px]" aria-label="Group">
              <span className="text-muted-foreground">Group:</span>
              <SelectValue />
            </SelectTrigger>
            <SelectContent position="popper" align="start" className="max-h-80">
              <SelectItem value={ALL_GROUPS}>all</SelectItem>
              {data.groups.map((name) => (
                <SelectItem key={name} value={name}>
                  {name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : null}
        <div className="inline-flex items-center gap-2.5 text-[13px]">
          <span className="whitespace-nowrap text-muted-foreground" id={minLabel}>
            {pairs ? "Min shared changes" : "Min references"}
          </span>
          <Slider
            className="w-28"
            min={0}
            max={Math.max(0, data.weights.length - 1)}
            step={1}
            value={[minIndex]}
            onValueChange={([next]) => setMinIndex(next ?? 0)}
            onValueCommit={([next]) => setCommittedIndex(next ?? 0)}
            disabled={data.weights.length < 2}
            aria-labelledby={minLabel}
            thumbProps={{
              "aria-labelledby": minLabel,
              "aria-valuetext": `${INT.format(minWeight)} ${pairs ? (minWeight === 1 ? "shared change" : "shared changes") : minWeight === 1 ? "reference" : "references"}`,
            }}
          />
          <output aria-live="polite">
            <Chip mono className="min-w-[3ch] justify-center tabular-nums">
              {INT.format(minWeight)}
            </Chip>
          </output>
        </div>
        <Button
          type="button"
          variant="secondary"
          size="sm"
          className="aria-pressed:border-secondary aria-pressed:bg-secondary aria-pressed:text-primary"
          aria-pressed={cyclesOnly}
          disabled={data.cycles.length === 0}
          onClick={() => setCyclesOnly((value) => !value)}
        >
          Cycles only
        </Button>
        <span className="ml-auto font-mono text-xs whitespace-nowrap text-muted-foreground tabular-nums max-lg:ml-0" aria-live="polite">
          {visibility.nodes} of {data.nodes.length} modules · {INT.format(visibility.edges)} of {INT.format(data.edges.length)} {pairs ? "pairs" : "edges"}
        </span>
      </div>
      {overlay && (overlay.offered.length > 0 || overlay.cochange) ? (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2 border-b border-border px-4 py-2.5">
          {overlay.offered.length > 0 ? (
            <Segmented
              label="Colour by"
              options={[
                { label: "Structure", href: switchHref({ [COLOUR_PARAM]: null }), active: overlay.colour === "structure" },
                ...overlay.offered.map((id) => ({ label: measureLabel(id), href: switchHref({ [COLOUR_PARAM]: id }), active: overlay.colour === id })),
              ]}
            />
          ) : null}
          {overlay.cochange ? (
            <Segmented
              label="Lines"
              options={[
                { label: "Uses", href: switchHref({ [CHORDS_PARAM]: null, min: null, edge: null }), active: overlay.chords === "uses" },
                { label: "Changes together", href: switchHref({ [CHORDS_PARAM]: "cochange", min: null, edge: null }), active: overlay.chords === "cochange" },
              ]}
            />
          ) : null}
        </div>
      ) : null}
      {measure ? (
        <p className="border-b border-border px-4 py-2 text-xs text-muted-foreground">{measure.sentence}</p>
      ) : pairs ? (
        <p className="border-b border-border px-4 py-2 text-xs text-muted-foreground">
          A line joins two modules that the same merged changes touched, {overlay?.window}, at least {INT.format(data.weights[0] ?? 0)} times. Wider: more shared changes.
        </p>
      ) : null}

      <div className="grid min-w-0 grid-cols-[minmax(0,1fr)_300px] max-lg:grid-cols-1">
        <div className="flex min-w-0 flex-col">
          <div className="relative grid min-w-0 flex-1 items-start gap-x-4 gap-y-8 px-4 pt-4 pb-6 [grid-template-columns:repeat(auto-fit,minmax(min(100%,420px),1fr))]">
            {parts.map((part, at) => (
              <ModuleRing
                key={part.title}
                data={data}
                part={part}
                labels={labels[at]!}
                reach={reach}
                maxWeight={maxWeight}
                maxLoc={maxLoc}
                cycles={data.cycles.length > 0}
                active={activeIndex !== -1 ? active : null}
                pinned={pinned}
                dimming={focus.dimming}
                keep={focus.keep}
                near={focus.near}
                marked={marked}
                selectedEdge={visibility.selectedIndex}
                hotEdge={pointed}
                onHover={setHover}
                onFocus={setFocused}
                onSelect={selectModule}
                onPickEdge={pickEdge}
                onClear={clear}
                shade={shade}
                shadeText={shadeText}
                pairs={pairs ?? undefined}
              />
            ))}
            {parts.length === 0 ? <p className={cn(DIM_TEXT, "py-16 text-center")}>No module passes the filters.</p> : null}
            {needle && matches.length === 0 ? (
              <p className={cn(FLOATING_NOTICE, "absolute top-4 left-1/2 z-10 -translate-x-1/2")}>
                No module in the picture contains &quot;{query.trim()}&quot;.
              </p>
            ) : null}
          </div>
          <LegendRow className="border-t border-border px-4 py-2.5">
            {measure ? (
              <MapMeasureLegend measure={measure} />
            ) : data.cycles.length > 0 ? (
              <>
                <LegendItem mark={<span className="inline-block size-2.5 rounded-full bg-chart-1" />}>in a cycle</LegendItem>
                <LegendItem mark={<span className="inline-block size-2.5 rounded-full border-[1.5px] border-border-strong" />}>in no cycle</LegendItem>
              </>
            ) : null}
            <LegendItem
              mark={
                <span className="inline-flex items-center gap-0.5">
                  <span className="inline-block size-1.5 rounded-full bg-chart-1" />
                  <span className="inline-block size-3 rounded-full bg-chart-1" />
                </span>
              }
            >
              more code
            </LegendItem>
            {marked.size > 0 ? <LegendItem mark={<span className="inline-block size-3 rounded-full bg-chart-1/25 ring-1 ring-chart-1/40" />}>marked</LegendItem> : null}
            <LegendDivider />
            {pairs ? (
              <>
                <LegendItem mark={<span className="inline-block h-1 w-6 rounded-full bg-chart-1" />}>change together, one uses the other</LegendItem>
                <LegendItem mark={<span className="inline-block h-1 w-6 rounded-full bg-chart-2" />}>change together, neither uses the other</LegendItem>
              </>
            ) : (
              <>
                <LegendItem mark={<ChordSwatch tone="fill-chart-1" />}>uses, from the wide end to the point · stronger: more references</LegendItem>
                <LegendItem mark={<ChordSwatch tone="fill-muted-foreground" />}>uses the module in focus</LegendItem>
              </>
            )}
          </LegendRow>
        </div>

        {/* On wide screens the panel scrolls inside the height of the rings, so a long edge detail never stretches the row. */}
        <div className="relative min-w-0 border-border max-lg:border-t lg:border-l">
          <aside className="flex min-w-0 flex-col lg:absolute lg:inset-0 lg:overflow-y-auto" aria-label="Details">
            {edge ? (
              <SideBlock title="Edge" box={`Edge from ${edge.src} to ${edge.dst}`} action={<CloseButton onClick={() => setEdge(null)} />}>
                <p className="font-mono text-[13px] font-semibold [overflow-wrap:anywhere]">
                  <AppLink href={moduleHref(data.repo, edge.src, data.snapshot || undefined)} className="link-line">
                    {edge.src}
                  </AppLink>
                  <span aria-label="depends on" className="text-muted-foreground"> → </span>
                  <AppLink href={moduleHref(data.repo, edge.dst, data.snapshot || undefined)} className="link-line">
                    {edge.dst}
                  </AppLink>
                </p>
                {visibility.kept ? <p className={DIM_TEXT}>The filters would hide this edge. It is shown because it is selected.</p> : null}
                {!shownDetail ? (
                  <p className={DIM_TEXT}>Loading the references</p>
                ) : shownDetail.stale ? (
                  <p className={DIM_TEXT}>The data of this snapshot changed after this page was loaded. Reload the page to see the references of this edge.</p>
                ) : !shownDetail.value ? (
                  <p className={DIM_TEXT}>The graph of this snapshot has no such edge.</p>
                ) : (
                  <>
                    <dl className="m-0 flex flex-col">
                      <Fact label="Weight">{INT.format(shownDetail.value.weight)} references</Fact>
                      <Fact label="Back edge">{shownDetail.value.reverseWeight > 0 ? `${INT.format(shownDetail.value.reverseWeight)} references` : "none"}</Fact>
                      <Fact label="Cycle">{shownDetail.value.inCycle ? "part of a cycle" : "no"}</Fact>
                    </dl>
                    <h4 className={cn(SIDE_TITLE, "mt-1")}>
                      Sample references
                      <span className="ml-1.5 font-mono font-normal text-muted-foreground tabular-nums">
                        {shownDetail.value.samples.length} of {INT.format(shownDetail.value.weight)}
                      </span>
                    </h4>
                    {shownDetail.value.samples.length === 0 ? (
                      <p className={DIM_TEXT}>The export holds no sample for this edge.</p>
                    ) : (
                      <ol className="m-0 flex list-none flex-col gap-2 p-0">
                        {shownDetail.value.samples.map((sample, index) => (
                          <li key={index} className="flex min-w-0 flex-col border-l-2 border-border pl-2">
                            <span className="font-mono text-xs [overflow-wrap:anywhere]" title={sample.srcFile}>
                              {sample.url ? (
                                <a href={sample.url} target="_blank" rel="noreferrer" className="link-line">
                                  {sample.srcFile.split("/").at(-1)}
                                  {sample.line ? `:${sample.line}` : ""}
                                </a>
                              ) : (
                                <>
                                  {sample.srcFile.split("/").at(-1)}
                                  {sample.line ? `:${sample.line}` : ""}
                                </>
                              )}
                            </span>
                            <span className="text-xs text-muted-foreground [overflow-wrap:anywhere]" title={sample.dstFile}>
                              uses {sample.dstFile.split("/").at(-1)}
                              {sample.heuristic ? <em className="text-faint not-italic"> by heuristic</em> : null}
                            </span>
                          </li>
                        ))}
                      </ol>
                    )}
                    <p className="flex flex-wrap gap-x-3.5 gap-y-1">
                      <NoteLink repo={data.repo} id={shownDetail.value.graphNote}>
                        Graph note
                      </NoteLink>
                      <AppLink href={moduleHref(data.repo, edge.src, data.snapshot || undefined)} className={SIDE_LINK}>
                        All file edges of {edge.src}
                      </AppLink>
                    </p>
                  </>
                )}
              </SideBlock>
            ) : panelNode ? (
              <SideBlock title="Module" box={selected ? panelNode.id : undefined} action={selected ? <CloseButton onClick={() => setSelected(null)} /> : undefined}>
                <p className="font-mono text-[13px] font-semibold [overflow-wrap:anywhere]">{panelNode.id}</p>
                <Facts node={panelNode} measure={panelMeasure(activeIndex)} />
                {pairs ? (
                  <NeighbourList
                    key={`pairs:${panelNode.id}`}
                    title="Changes together with"
                    rows={[...neighbours.uses, ...neighbours.usedBy].sort((a, b) => b.weight - a.weight || a.name.localeCompare(b.name))}
                    bar="bg-chart-1"
                    strongest={neighbours.strongest}
                    onPick={pickEdge}
                    onPoint={setPointed}
                  />
                ) : (
                  <>
                    <NeighbourList key={`uses:${panelNode.id}`} title="Uses" rows={neighbours.uses} bar="bg-chart-1" strongest={neighbours.strongest} onPick={pickEdge} onPoint={setPointed} />
                    <NeighbourList key={`used:${panelNode.id}`} title="Used by" rows={neighbours.usedBy} bar="bg-muted-foreground" strongest={neighbours.strongest} onPick={pickEdge} onPoint={setPointed} />
                  </>
                )}
                <p className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
                  <AppLink href={moduleHref(data.repo, panelNode.id, data.snapshot || undefined)} className={SIDE_LINK}>
                    Open the module
                  </AppLink>
                  {panelNode.id !== pinned ? <span className="text-xs text-faint">Click the module to keep it selected.</span> : null}
                </p>
              </SideBlock>
            ) : (
              <SideBlock title="Legend">
                <p className={DIM_TEXT}>
                  The modules stand on the ring from the most used, at the top, clockwise to the least used. A chord is a reference: wide at the module that uses, a point
                  at the module that is used, and stronger with more references.
                </p>
                <p className={DIM_TEXT}>Point at a module to see what it uses and what uses it. Click it to keep it selected, then click one of its chords to see the lines behind it.</p>
              </SideBlock>
            )}

            <SideBlock title="Cycles" box="Cycles in the map" count={data.cycles.length}>
              {data.cycles.length === 0 ? (
                <p className={DIM_TEXT}>No cycle between modules.</p>
              ) : (
                <ol className="m-0 flex list-none flex-col gap-3 p-0">
                  {data.cycles.slice(0, 8).map((members, index) => (
                    <li key={index} className="flex flex-col gap-0.5 border-l-2 border-border pl-2">
                      {/* A cycle breaks the layering, so its head carries the colour of a violation. */}
                      <span className="font-mono text-[11px] font-medium text-destructive">{members.length} modules</span>
                      <span className="flex flex-wrap gap-x-2.5 gap-y-0.5">
                        {members.slice(0, 12).map((name) => (
                          <AppLink key={name} href={moduleHref(data.repo, name, data.snapshot || undefined)} className={MEMBER_LINK}>
                            {name}
                          </AppLink>
                        ))}
                        {members.length > 12 ? <span className="text-xs text-muted-foreground">+{members.length - 12}</span> : null}
                      </span>
                      <AppLink href={mapHref(data.repo, { snapshot: data.snapshot || undefined, highlight: members.slice(0, 40) })} className="text-xs link-line">
                        Mark in the map
                      </AppLink>
                    </li>
                  ))}
                  {data.cycles.length > 8 ? <li className={DIM_TEXT}>{data.cycles.length - 8} more cycles</li> : null}
                </ol>
              )}
            </SideBlock>

            {highlight.length > 0 ? (
              <SideBlock title="Marked">
                <p className="flex flex-wrap gap-x-2.5 gap-y-0.5">
                  {highlight.map((name) =>
                    byId.has(name) ? (
                      <AppLink key={name} href={moduleHref(data.repo, name, data.snapshot || undefined)} className={MEMBER_LINK}>
                        {name}
                      </AppLink>
                    ) : (
                      <span key={name} className="font-mono text-xs text-muted-foreground" title="Not a module of this snapshot">
                        {name}
                      </span>
                    ),
                  )}
                </p>
              </SideBlock>
            ) : null}

            {hidden > 0 ? (
              <p className={cn(DIM_TEXT, "p-4")}>
                {INT.format(hidden)} {hidden === 1 ? "edge is" : "edges are"} hidden by the filters.
              </p>
            ) : null}
          </aside>
        </div>
      </div>
    </div>
  );
}
