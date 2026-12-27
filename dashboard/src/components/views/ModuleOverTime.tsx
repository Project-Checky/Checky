import { OverTime } from "@/components/OverTime";
import { Panel } from "@/components/Panel";
import { getManifest, getNotes } from "@/lib/board";
import { moduleTrend } from "@/lib/moduleTrend";

/**
 * The panel "Over time" of a module page: lines of code, instability, used by and uses at every snapshot
 * of the export, light ones included. Draws nothing when the module has fewer than three points of any of them.
 */
export async function ModuleOverTime({ repo, module }: { repo: string; module: string }) {
  const [manifest, notes] = await Promise.all([getManifest(repo), getNotes(repo, "metric.value")]);
  const series = manifest ? moduleTrend(notes, manifest.all_snapshots, module) : [];
  if (series.length === 0) return null;
  return (
    <Panel
      data-checky-title={`${module} over time`}
      title="Over time"
      description="this module at every snapshot, quarterly ones included"
      info="One small chart per measure on a shared time axis. Instability is uses divided by uses plus used by: 0 means only other modules depend on this one, 1 means it only depends on others. Used by and uses count modules, not references. A module that did not exist at an early snapshot starts later."
    >
      <OverTime repo={repo} series={series} changepoints={[]} showFirst gridClassName="grid-cols-1 sm:grid-cols-2 xl:grid-cols-4" />
    </Panel>
  );
}
