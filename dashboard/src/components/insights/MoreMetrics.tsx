import { DataTable, type Column } from "@/components/DataTable";
import { Fold } from "@/components/Fold";
import { NoteLink } from "@/components/NoteLink";
import { getManifest, getNotes } from "@/lib/board";
import { headSnapshot } from "@/lib/format";
import { formatMetric, repoMetrics, type PluginMetric } from "@/lib/plugins";

/** The metrics of plugins for the whole repository. They have no chart of their own, so they stay folded at the end of the page. */
export async function MoreMetrics({ repo }: { repo: string }) {
  const [manifest, notes] = await Promise.all([getManifest(repo), getNotes(repo, "metric.value")]);
  const head = headSnapshot(manifest);
  const frames = new Map([["repo", ""]]);
  if (head) {
    frames.set(head.frame, "");
    for (const pair of manifest?.pairs ?? []) if (pair.to === head.commit) frames.set(pair.frame, pair.label);
  }
  const metrics = repoMetrics(notes, frames);
  if (metrics.length === 0) return null;

  const columns: Column<PluginMetric>[] = [
    {
      id: "metric",
      header: "Metric",
      cell: (row) => (
        <span className="flex flex-wrap items-baseline gap-x-2">
          <NoteLink repo={repo} id={row.id} title="Open the metric note with its trace">
            {row.label}
          </NoteLink>
          {row.pair ? <span className="font-mono text-xs text-muted-foreground">{row.pair}</span> : null}
        </span>
      ),
    },
    { id: "value", header: "Value", numeric: true, cell: (row) => `${formatMetric(row.value)} ${row.unit}`.trim() },
  ];
  return (
    <Fold summary="More metrics" count={metrics.length} contentClassName="max-w-2xl">
      <div id="more-metrics" className="scroll-mt-24">
        <DataTable columns={columns} rows={metrics} rowKey={(row) => row.id} />
      </div>
    </Fold>
  );
}
