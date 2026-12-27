import { AppLink } from "@/components/AppLink";
import { EdgeSwatch, LegendItem, LegendRow } from "@/components/flow/Legend";
import { ARROW_FILL, EDGE_LABEL, EDGE_STROKE } from "@/components/flow/marks";
import { joinClauses } from "@/lib/chartSummary";
import type { ModuleGraph } from "@/lib/graph";
import { moduleHref } from "@/lib/links";
import { cn } from "@/lib/utils";

interface MiniGraphProps {
  repo: string;
  graph: ModuleGraph;
  /** Modules to draw. Modules the graph does not know are drawn dashed. */
  modules: readonly string[];
  /** Edges to emphasise, as "src->dst" keys. */
  highlight: readonly string[];
  snapshot?: string;
}

const MAX_NODES = 12;
const WIDTH = 760;
const CHAR = 7.4;
const NODE_HEIGHT = 32;

interface Box {
  name: string;
  x: number;
  y: number;
  w: number;
  known: boolean;
  cycle: boolean;
}

/** Point where the line from the centre of a box towards (tx, ty) leaves the box. */
function leave(box: Box, tx: number, ty: number): [number, number] {
  const dx = tx - box.x;
  const dy = ty - box.y;
  if (dx === 0 && dy === 0) return [box.x, box.y];
  const halfW = box.w / 2 + 3;
  const halfH = NODE_HEIGHT / 2 + 3;
  const scale = Math.min(dx === 0 ? Number.POSITIVE_INFINITY : halfW / Math.abs(dx), dy === 0 ? Number.POSITIVE_INFINITY : halfH / Math.abs(dy));
  return [box.x + dx * scale, box.y + dy * scale];
}

const fixed = (value: number): string => value.toFixed(1);

/** The red border and tint of NODE_CYCLE (flow/marks.ts), as SVG classes. */
const SVG_CYCLE = "fill-danger-bg stroke-destructive stroke-[1.5]";

// The same marks as the canvases (flow/marks.ts): blue for what the finding names, red for a cycle,
// grey for the rest. The picture stays a server-drawn SVG; only its vocabulary is shared.
const EDGE_TONE = {
  plain: { tone: "plain", width: 1.5 },
  hot: { tone: "named", width: 2.25 },
  hotCycle: { tone: "cycle", width: 2.25 },
} as const;

/**
 * A small picture of a few modules and the edges between them, drawn on the server as SVG.
 * The positions follow from the sorted module names, so the picture is the same in every run.
 */
export function MiniGraph({ repo, graph, modules, highlight, snapshot }: MiniGraphProps) {
  // When there are more modules than fit, the ends of the named edges come first, in the order the finding lists them.
  const wanted = new Set(modules);
  const ends = highlight.flatMap((key) => key.split("->")).filter((name) => wanted.has(name));
  const names = [...new Set([...ends, ...modules])].slice(0, MAX_NODES).sort((a, b) => a.localeCompare(b));
  if (names.length === 0) return null;

  const count = names.length;
  const height = count <= 2 ? 150 : count <= 4 ? 250 : 350;
  const cx = WIDTH / 2;
  const cy = height / 2;
  const rx = count === 1 ? 0 : count === 2 ? 190 : WIDTH / 2 - 120;
  const ry = count <= 2 ? 0 : height / 2 - 40;
  const boxes: Box[] = names.map((name, index) => {
    // Two modules sit left and right. More modules sit on an ellipse, the first one at the top.
    const angle = count === 2 ? Math.PI + index * Math.PI : -Math.PI / 2 + (index * 2 * Math.PI) / count;
    const info = graph.byName.get(name);
    return {
      name,
      x: cx + rx * Math.cos(angle),
      y: cy + ry * Math.sin(angle),
      w: Math.max(64, name.length * CHAR + 26),
      known: info !== undefined,
      cycle: info !== undefined && info.cycle !== -1,
    };
  });
  const boxOf = new Map(boxes.map((box) => [box.name, box]));
  const hot = new Set(highlight);
  const edges = graph.edges
    .filter((edge) => boxOf.has(edge.src) && boxOf.has(edge.dst))
    .map((edge) => ({ edge, hot: hot.has(`${edge.src}->${edge.dst}`) }))
    .sort((a, b) => Number(a.hot) - Number(b.hot));

  const summary = `${count} modules, ${edges.length} edges between them, ${edges.filter((item) => item.hot).length} of them named by the finding`;

  // What Checky reads of the picture: the heaviest named edge (else the heaviest edge), the counts, the cycles.
  const named = edges.filter((item) => item.hot).map((item) => item.edge);
  const heaviest = [...(named.length > 0 ? named : edges.map((item) => item.edge))].sort((a, b) => b.weight - a.weight)[0];
  const inCycle = boxes.filter((box) => box.cycle).map((box) => box.name);
  const data = joinClauses([
    heaviest ? `${named.length > 0 ? "named by the finding" : "heaviest"}: ${heaviest.src} uses ${heaviest.dst}, ${heaviest.weight} ${heaviest.weight === 1 ? "reference" : "references"}` : "no edge between these modules",
    summary,
    inCycle.length > 0 ? `in a cycle: ${inCycle.join(", ")}` : "",
  ]);
  return (
    <figure className="m-0 min-w-0" data-checky-data={data}>
      <svg viewBox={`0 0 ${WIDTH} ${height}`} className="mx-auto block h-auto w-full max-w-[760px]" role="img" aria-label={summary}>
        {edges.map(({ edge, hot: isHot }) => {
          const a = boxOf.get(edge.src)!;
          const b = boxOf.get(edge.dst)!;
          const dx = b.x - a.x;
          const dy = b.y - a.y;
          const length = Math.hypot(dx, dy) || 1;
          // The control point lies to the left of the direction of travel, so the two directions of a pair do not overlap.
          const bend = Math.min(46, length * 0.22);
          const mx = (a.x + b.x) / 2 + (dy / length) * bend;
          const my = (a.y + b.y) / 2 - (dx / length) * bend;
          const [sx, sy] = leave(a, mx, my);
          const [ex, ey] = leave(b, mx, my);
          const angle = Math.atan2(ey - my, ex - mx);
          const size = isHot ? 9 : 8;
          const wing = (offset: number) => `${fixed(ex - size * Math.cos(angle + offset))},${fixed(ey - size * Math.sin(angle + offset))}`;
          const { tone, width } = EDGE_TONE[isHot ? (edge.inCycle ? "hotCycle" : "hot") : "plain"];
          // The middle of the curve, for the weight pill.
          const lx = 0.25 * sx + 0.5 * mx + 0.25 * ex;
          const ly = 0.25 * sy + 0.5 * my + 0.25 * ey;
          const label = String(edge.weight);
          const pill = label.length * 7.2 + 12;
          return (
            <g key={`${edge.src}->${edge.dst}`}>
              <title>{`${edge.src} uses ${edge.dst}: ${edge.weight} references`}</title>
              <path d={`M${fixed(sx)},${fixed(sy)} Q${fixed(mx)},${fixed(my)} ${fixed(ex)},${fixed(ey)}`} className={cn("fill-none [stroke-linecap:round]", EDGE_STROKE[tone])} style={{ strokeWidth: width }} />
              <polygon points={`${fixed(ex)},${fixed(ey)} ${wing(0.4)} ${wing(-0.4)}`} className={ARROW_FILL[tone]} />
              {isHot ? (
                <g className={EDGE_LABEL[tone]}>
                  <rect x={fixed(lx - pill / 2)} y={fixed(ly - 9)} width={fixed(pill)} height={18} rx={5} className="fill-card stroke-border" />
                  <text x={fixed(lx)} y={fixed(ly + 4)} className="fill-current font-mono text-[11px] font-semibold" textAnchor="middle">
                    {label}
                  </text>
                </g>
              ) : null}
            </g>
          );
        })}
        {boxes.map((box) => {
          const shape = (
            <g>
              {/* A module card as on the canvas: white, 1px border; red border and tint in a cycle. */}
              <rect x={fixed(box.x - box.w / 2)} y={fixed(box.y - NODE_HEIGHT / 2)} width={fixed(box.w)} height={NODE_HEIGHT}
                rx={8}
                className={cn(
                  "fill-card stroke-border transition-colors group-hover:stroke-primary group-focus-visible:stroke-primary group-focus-visible:stroke-2",
                  box.cycle && SVG_CYCLE,
                  !box.known && "fill-muted stroke-faint [stroke-dasharray:4_3]",
                )}
              />
              <text x={fixed(box.x)} y={fixed(box.y + 4)} textAnchor="middle" className="fill-foreground font-mono text-xs font-semibold">
                {box.name}
              </text>
            </g>
          );
          return box.known ? (
            <AppLink key={box.name} href={moduleHref(repo, box.name, snapshot)} aria-label={`Open the module ${box.name}`} className="group outline-none">
              {shape}
            </AppLink>
          ) : (
            <g key={box.name}>
              <title>Not a module of this snapshot</title>
              {shape}
            </g>
          );
        })}
      </svg>
      <figcaption className="mt-1 flex flex-wrap items-center justify-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
        <LegendRow className="justify-center">
          <LegendItem mark={<EdgeSwatch tone="named" width={2.25} />}>named by the finding, with its references</LegendItem>
          <LegendItem mark={<EdgeSwatch tone="cycle" width={2.25} />}>inside a cycle</LegendItem>
          <LegendItem mark={<EdgeSwatch tone="plain" />}>other edges</LegendItem>
        </LegendRow>
        {modules.length > names.length ? <span>{modules.length - names.length} more modules are not drawn</span> : null}
      </figcaption>
    </figure>
  );
}
