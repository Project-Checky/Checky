import type { Metadata } from "next";

import { BriefingToday } from "@/components/briefing/BriefingToday";
import { VerdictLedger } from "@/components/briefing/VerdictLedger";
import { NoteLink } from "@/components/NoteLink";
import { PageStack } from "@/components/PageGrid";
import { RepoOverview } from "@/components/RepoOverview";
import { Segmented } from "@/components/Segmented";
import { Briefing, getBriefing } from "@/components/views/Briefing";
import { getManifest } from "@/lib/board";
import { parsePersona } from "@/lib/persona";
import { firstParam, withParams } from "@/lib/snapshots";
import { comparisonLabel, comparisonTitle, getToday } from "@/lib/today";

export async function generateMetadata(props: PageProps<"/[repo]">): Promise<Metadata> {
  const { repo } = await props.params;
  return { title: (await getManifest(repo))?.display_name ?? repo };
}

export default async function RepoPage(props: PageProps<"/[repo]">) {
  const [{ repo }, searchParams] = await Promise.all([props.params, props.searchParams]);
  const persona = parsePersona(searchParams.persona);

  // The briefing of the day for the chosen comparison (search param "since"). When no model wrote one,
  // the page below is the briefing as it was before.
  const today = await getToday(repo, persona, firstParam(searchParams.since));
  if (today?.briefing) {
    return (
      <BriefingToday
        repo={repo}
        role={persona}
        today={{ ...today, briefing: today.briefing }}
        module={firstParam(searchParams.module)}
      />
    );
  }

  const briefing = await getBriefing(repo, persona);

  // Without a briefing for this persona the page shows the facts of the export.
  if (!briefing) return <RepoOverview repo={repo} />;

  return (
    <PageStack>
      {/* The reader chose a comparison no briefing of the day was written for. The switch leads to the ones that have one. */}
      {today && today.written.length > 0 ? (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
          <Segmented
            label="Compare with"
            showLabel={false}
            options={today.comparisons.map((entry) => ({
              label: comparisonLabel(entry),
              href: withParams(`/${repo}`, { since: entry.compare === today.byDefault ? undefined : entry.compare, module: firstParam(searchParams.module) }),
              active: entry.compare === today.facts.compare,
              title: comparisonTitle(entry),
            }))}
          />
          <p className="text-sm text-muted-foreground">No briefing of the day was written for this comparison. Below is the briefing of the newest snapshot.</p>
        </div>
      ) : null}
      <VerdictLedger repo={repo} />
      <Briefing repo={repo} persona={persona} note={briefing.note} module={firstParam(searchParams.module)} />
      <RepoOverview repo={repo} embedded />
      {/* The source of the briefing, kept out of the headline but one click away. */}
      <p className="text-xs text-faint">
        <NoteLink repo={repo} id={briefing.note.id} className="text-faint link-line hover:text-primary">
          Source note
        </NoteLink>
        {briefing.note.thinker ? <span className="font-mono"> · {briefing.note.thinker}</span> : null}
      </p>
    </PageStack>
  );
}
