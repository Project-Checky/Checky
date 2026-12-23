import { AppLink } from "@/components/AppLink";
import { DataTable, type Column } from "@/components/DataTable";
import { NoteLink } from "@/components/NoteLink";
import { Panel } from "@/components/Panel";
import { formatInt } from "@/lib/format";
import { moduleHref } from "@/lib/links";
import { loosePairsSummary, shareText, type FactsPair, type MapOverlay } from "@/lib/moduleFacts";

const MODULE_LINK = "font-mono text-[13px] link-line";

/** The pairs of modules that change together most often although neither uses the other. Only with the co-change chords. */
export function MapLoosePairs({ repo, snapshot, overlay }: { repo: string; snapshot?: string; overlay: MapOverlay }) {
  if (overlay.chords !== "cochange") return null;
  const columns: Column<FactsPair>[] = [
    {
      id: "pair",
      header: "Modules",
      cell: (pair) => (
        <span className="flex flex-wrap items-baseline gap-x-1.5">
          <AppLink href={moduleHref(repo, pair.a, snapshot)} className={MODULE_LINK}>
            {pair.a}
          </AppLink>
          <span className="text-muted-foreground">and</span>
          <AppLink href={moduleHref(repo, pair.b, snapshot)} className={MODULE_LINK}>
            {pair.b}
          </AppLink>
        </span>
      ),
    },
    { id: "shared", header: "Shared changes", numeric: true, cell: (pair) => formatInt(pair.shared) },
    {
      id: "share",
      header: "Share",
      numeric: true,
      cell: (pair) => <span title={`${formatInt(pair.shared)} shared changes, ${shareText(pair.share)} of the changes of the less changed module`}>{shareText(pair.share)}</span>,
    },
  ];
  return (
    <Panel
      title="Change together, no dependency"
      description={`Merged changes ${overlay.window} that touched both modules, although neither uses the other`}
      info={
        <>
          Share: the shared changes as a part of the changes of the less changed module. Source: <NoteLink repo={repo} id={overlay.note} />
        </>
      }
      flush
    >
      <div className="overflow-x-auto" data-checky-data={loosePairsSummary(overlay.loose)}>
        <DataTable columns={columns} rows={overlay.loose} rowKey={(pair) => `${pair.a}+${pair.b}`} empty="Every pair that changes together has a dependency." />
      </div>
    </Panel>
  );
}
