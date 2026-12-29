import { TriangleAlert } from "lucide-react";
import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { AppLink } from "@/components/AppLink";
import { PageStack } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { surfaceInset } from "@/components/surface";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Breadcrumb, BreadcrumbItem, BreadcrumbLink, BreadcrumbList, BreadcrumbPage, BreadcrumbSeparator } from "@/components/ui/breadcrumb";
import { ThinkerTypeChip } from "@/components/ThinkerChip";
import { getManifest, getNoteIndex, getNotes, getRelations, traceChain, traceDependents } from "@/lib/board";
import { capitalize, detectorNoun } from "@/lib/detectors";
import { getFinding, getFindings, type Finding } from "@/lib/findings";
import { thinkerTypes } from "@/lib/format";
import { getModuleGraph } from "@/lib/graph";
import { findingsHref } from "@/lib/links";
import { rec } from "@/lib/payload";
import { readReview } from "@/lib/reviewDepth";
import { pickSnapshot } from "@/lib/snapshots";
import type { Note } from "@/lib/types";
import { cn } from "@/lib/utils";

import { graphParts } from "./graphParts";
import type { HotspotPoint } from "./HotspotChart";
import { HowCheckyKnows, topicsOf } from "./HowCheckyKnows";
import { codeEvidence, hasPlaces, relatedNotes } from "./evidence";
import { InCode } from "./InCode";
import { hasModelContent, ModelSays, NoReview } from "./ModelSays";
import { PullRequests, reviewEvidence } from "./PullRequests";
import { Related } from "./Related";
import { Saw, splitMeasures, statementOf } from "./Saw";
import { ScoreEquation } from "./ScoreEquation";
import { Absent, Section } from "./Section";
import { Triage } from "./Triage";
import { fileLabel, ordinal, plural, text } from "./words";

type Props = PageProps<"/[repo]/findings/[id]">;

export async function generateMetadata(props: Props): Promise<Metadata> {
  const { repo, id } = await props.params;
  const finding = await getFinding(repo, id);
  return { title: finding ? `Finding: ${finding.title}` : "Finding" };
}

/** The line under the title: what kind of finding it is and where, in words. */
function where(finding: Finding) {
  const kind = capitalize(detectorNoun(finding.detector, 1, finding.names));
  const { files, modules } = finding;
  const mono = (value: string) => (
    <span key={value} className="font-mono text-[13px] text-foreground">
      {value}
    </span>
  );
  const inModules =
    modules.length === 0 ? null : modules.length <= 2 ? (
      <>
        {" "}
        in {modules.length === 1 ? "module" : "modules"} {mono(modules[0]!)}
        {modules[1] ? <> and {mono(modules[1])}</> : null}
      </>
    ) : (
      <> across {plural(modules.length, "module", "modules")}</>
    );
  if (files.length === 0) return <>{kind}{inModules}</>;
  const filePart =
    files.length <= 2 ? (
      <>
        {" "}
        in {mono(fileLabel(files[0]!, files))}
        {files[1] ? <> and {mono(fileLabel(files[1], files))}</> : null}
      </>
    ) : (
      <> across {plural(files.length, "file", "files")}</>
    );
  return (
    <>
      {kind}
      {filePart}
      {inModules ? <>,{inModules}</> : null}
    </>
  );
}

export default async function FindingPage(props: Props) {
  const { repo, id } = await props.params;
  const finding = await getFinding(repo, id);
  if (!finding) notFound();

  const anchor = (finding.ranked ?? finding.candidate)!;
  const [manifest, index, relations] = await Promise.all([getManifest(repo), getNoteIndex(repo), getRelations(repo)]);
  const snapshot = manifest?.snapshots.find((entry) => entry.frame === finding.frame) ?? null;
  const [graph, inSnapshot, sources, dependents, reports] = await Promise.all([
    snapshot ? getModuleGraph(repo, snapshot.label) : Promise.resolve(null),
    snapshot ? getFindings(repo, snapshot.label) : Promise.resolve(null),
    traceChain(repo, anchor.id),
    traceDependents(repo, anchor.id),
    getNotes(repo, "cohort.report"),
  ]);
  const types = thinkerTypes(manifest);
  const github = manifest?.github;
  const commit = snapshot?.commit ?? "";
  const rankedTotal = inSnapshot?.ranked.length ?? 0;
  const ranked = finding.rank !== null && !finding.notAnalysed;

  const parts = graphParts(finding, graph);
  const graphDrawn = graph !== null && parts.edges.length > 0;
  const evidence = codeEvidence(finding, index, relations);
  const showCode = hasPlaces(finding, evidence);
  // A topic of the finding is named on the trace ladder already, so Related does not repeat it.
  const ladderTopics = new Set(topicsOf(dependents).map((note) => note.id));
  const related = relatedNotes(finding, index, relations).filter((entry) => !ladderTopics.has(entry.note.id));
  const model = hasModelContent(finding);
  // Judgments of this snapshot that the write gate refused. They cannot be matched to one finding.
  const refused = (manifest?.runs ?? [])
    .filter((run) => run.current && run.type === "llm" && run.frame_key === finding.frame && run.rejected > 0)
    .reduce((sum, run) => sum + run.rejected, 0);
  const snapshotHotspots = [...(inSnapshot?.ranked ?? []), ...(inSnapshot?.unranked ?? [])].filter((entry) => entry.detector === "hotspot");
  const hotspots: HotspotPoint[] = snapshotHotspots
    .filter((entry) => typeof entry.measures.commits_12m === "number" && typeof entry.measures.complexity === "number")
    .map((entry) => ({
      id: entry.id,
      name: (entry.files[0] ?? entry.title).split("/").at(-1) ?? entry.title,
      commits: entry.measures.commits_12m as number,
      complexity: entry.measures.complexity as number,
    }));

  // The risk and the next step a detector states itself, without a model (detector.review writes them).
  const stated = [
    { label: "Impact", value: text(finding.candidate?.payload.impact) },
    { label: "Next step", value: text(finding.candidate?.payload.action) },
  ].filter((part) => part.value.length > 0);
  // The review notes the candidate cites, in the order the detector weighed them.
  const reviewNotes: Note[] = [];
  if (finding.candidate) {
    for (const relation of relations.outgoing(finding.candidate.id)) {
      const target = index.get(relation.to);
      if (relation.type === "evidence" && target?.kind === "change.review" && !reviewNotes.some((note) => note.id === target.id)) reviewNotes.push(target);
    }
  }
  const thinReview = finding.detector === "thin_review";
  const orderedReviews = reviewEvidence(reviewNotes, rec(finding.candidate?.payload.details).pull_requests, thinReview ? finding.modules[0] : undefined);
  const trendHref = reports.some((note) => readReview(note.payload) !== null) ? `/${repo}/bonus#review` : null;

  const listHref = findingsHref(repo, { snapshot: snapshot?.label === pickSnapshot(manifest)?.label ? undefined : snapshot?.label });
  const crumb = finding.notAnalysed ? "Not analysed" : ranked ? `Rank ${finding.rank}${rankedTotal > 0 ? ` of ${rankedTotal}` : ""}` : "Not ranked";
  const rankTitle = finding.notAnalysed
    ? "Not analysed"
    : ranked
      ? `Ranked ${ordinal(finding.rank!)}${rankedTotal > 0 ? ` of ${rankedTotal}` : ""}`
      : "Not ranked";

  let number = 0;
  const next = () => ++number;

  return (
    <PageStack>
      <PageHeader
        breadcrumb={
          <Breadcrumb>
            <BreadcrumbList>
              <BreadcrumbItem>
                <BreadcrumbLink asChild>
                  <AppLink href={listHref}>Findings</AppLink>
                </BreadcrumbLink>
              </BreadcrumbItem>
              <BreadcrumbSeparator />
              <BreadcrumbItem>
                <BreadcrumbPage>{crumb}</BreadcrumbPage>
              </BreadcrumbItem>
            </BreadcrumbList>
          </Breadcrumb>
        }
        className="md:flex-nowrap md:items-center"
        title={finding.title}
        description={where(finding)}
        actions={<Triage repo={repo} finding={finding} github={github} />}
      />

      {finding.notAnalysed ? (
        <Alert variant="warning">
          <TriangleAlert />
          <AlertTitle>Not analysed</AlertTitle>
          <AlertDescription>
            A source was missing, so nothing was analysed. This is not a statement about the code, and it does not mean that there is no problem.
          </AlertDescription>
        </Alert>
      ) : null}
      {finding.detailOmitted ? (
        // With nothing else to show for the code, this alert is where an old #code link lands.
        <Alert variant="info" id={showCode ? undefined : "code"} className="scroll-mt-24">
          <AlertDescription>
            The export holds no measures, places and code for this finding of an earlier snapshot. They are on the board. Rank, score and factors are complete.
          </AlertDescription>
        </Alert>
      ) : null}

      <div className={model || related.length > 0 ? "grid items-start gap-x-12 gap-y-10 lg:grid-cols-[minmax(0,1fr)_minmax(280px,360px)]" : "max-w-[960px]"}>
        <article className="flex min-w-0 flex-col gap-10">
          <Section id="overview" number={next()} title="Overview" checkyTitle={finding.title}>
            <Saw
              repo={repo}
              finding={finding}
              statement={statementOf(finding)}
              graph={graph}
              parts={parts}
              snapshotLabel={snapshot?.label}
              hotspots={hotspots}
              hotspotTotal={snapshotHotspots.length}
            >
              {!showCode && !finding.detailOmitted ? (
                <Absent id="code">{finding.notAnalysed ? "Nothing was analysed, so there is no line of code to show." : "This finding names no file and no line of code."}</Absent>
              ) : null}
              {!graphDrawn && finding.modules.length === 0 ? (
                <Absent id="graph">
                  {graph ? "This finding names no module, so there is no part of the dependency graph to show." : "The export holds no dependency graph for the snapshot of this finding."}
                </Absent>
              ) : null}
            </Saw>
            {stated.length > 0 ? (
              <div className={cn(surfaceInset, "flex max-w-[72ch] min-w-0 flex-col gap-2")}>
                <span className="inline-flex flex-wrap items-center gap-x-2 gap-y-1">
                  <ThinkerTypeChip type="deterministic" />
                  <span className="text-xs text-muted-foreground">stated by the detector from its measures, no model</span>
                </span>
                {stated.map((part) => (
                  <div key={part.label} className="flex flex-col gap-0.5">
                    <span className="text-sm font-semibold">{part.label}</span>
                    <p className="text-sm leading-relaxed [overflow-wrap:anywhere]">{part.value}</p>
                  </div>
                ))}
              </div>
            ) : null}
          </Section>

          {orderedReviews.length > 0 ? (
            <Section id="pull-requests" number={next()} title="Pull requests behind it">
              <PullRequests
                repo={repo}
                github={github}
                reviews={orderedReviews}
                total={thinReview && typeof finding.measures.thin_pull_requests === "number" ? finding.measures.thin_pull_requests : null}
                module={thinReview ? finding.modules[0] : undefined}
                trendHref={trendHref}
              />
            </Section>
          ) : null}

          <Section id="score" number={next()} title={rankTitle}>
            <ScoreEquation finding={finding} snapshotLabel={snapshot?.label} />
            {model ? null : (
              <Absent id="interpretation">
                <NoReview repo={repo} finding={finding} refused={refused} />
              </Absent>
            )}
          </Section>

          {showCode ? (
            <Section id="code" number={next()} title="Code">
              <InCode
                repo={repo}
                finding={finding}
                evidence={evidence}
                github={github}
                commit={commit}
                snapshotLabel={snapshot?.label}
                graphAnchor={!graphDrawn}
              />
            </Section>
          ) : null}

          <Section id="trace" number={next()} title="Evidence">
            <HowCheckyKnows
              repo={repo}
              finding={finding}
              anchor={anchor}
              sources={sources}
              dependents={dependents}
              types={types}
              github={github}
              snapshot={snapshot}
              graph={graph}
              otherSelectors={parts.other}
              quietMeasures={splitMeasures(finding).technical}
              index={index}
              relations={relations}
            >
              {related.length === 0 ? <Absent id="related">No decision, rule or drift note is tied to this finding.</Absent> : null}
            </HowCheckyKnows>
          </Section>
        </article>

        {model || related.length > 0 ? (
          <aside className="flex min-w-0 flex-col gap-6" aria-label="About this finding">
            {model ? <ModelSays repo={repo} finding={finding} notes={index} refused={refused} /> : null}
            {related.length > 0 ? <Related repo={repo} items={related} /> : null}
          </aside>
        ) : null}
      </div>
    </PageStack>
  );
}
