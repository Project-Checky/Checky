import { AppLink } from "@/components/AppLink";
import { DataTable, type Column } from "@/components/DataTable";
import { Panel } from "@/components/Panel";
import { detectorNoun, type DetectorNames } from "@/lib/detectors";
import { findingsHref } from "@/lib/links";
import type { PluginRow } from "@/lib/plugins";

/** How many detectors a row names. The others share one link. */
const NAMED = 2;

interface PluginsPanelProps {
  repo: string;
  rows: readonly PluginRow[];
  names: ReadonlyMap<string, DetectorNames | null>;
}

/** One line per plugin: whether it works, with links to its findings. */
export function PluginsPanel({ repo, rows, names }: PluginsPanelProps) {
  if (rows.length === 0) return null;
  const columns: Column<PluginRow>[] = [
    { id: "name", header: "Plugin", nowrap: true, cell: (row) => <span className="font-medium">{row.name}</span> },
    {
      id: "state",
      header: "State",
      nowrap: true,
      cell: (row) =>
        row.problem ? (
          <span className="text-destructive">not running</span>
        ) : row.open > 0 ? (
          <a href="#open" className="text-destructive">
            {row.open} {row.open === 1 ? "run" : "runs"} with work left
          </a>
        ) : (
          <span className="text-muted-foreground">{row.ran ? "no errors" : "has not run yet"}</span>
        ),
    },
    {
      id: "findings",
      header: "Findings",
      cell: (row) => {
        if (row.problem) return <span className="text-muted-foreground [overflow-wrap:anywhere]">{row.problem}</span>;
        const rest = row.detectors.slice(NAMED).reduce((sum, detector) => sum + detector.count, 0);
        if (row.detectors.length === 0) return <span className="text-muted-foreground">none</span>;
        return (
          <span className="flex flex-wrap gap-x-3">
            {row.detectors.slice(0, NAMED).map(({ id, count }) => (
              <AppLink key={id} href={findingsHref(repo, { detector: id })}>
                {count} {detectorNoun(id, count, names.get(id))}
              </AppLink>
            ))}
            {rest > 0 ? <AppLink href={findingsHref(repo)}>{rest} more</AppLink> : null}
          </span>
        );
      },
    },
    {
      id: "metrics",
      header: "Metrics",
      nowrap: true,
      cell: (row) => <span className="text-muted-foreground">{row.metrics || "none"}</span>,
    },
  ];
  return (
    <Panel
      id="plugins"
      title="Plugins"
      description="findings at the newest snapshot"
      info="Module metrics are on the page of each module, which you can open from the map. All others are under More metrics on the page Insights."
      flush
    >
      <DataTable columns={columns} rows={rows} rowKey={(row, index) => `${row.name}:${index}`} />
    </Panel>
  );
}
