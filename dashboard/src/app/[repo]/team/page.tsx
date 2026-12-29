import { ArrowDown, ArrowDownRight, ArrowRight, ArrowUpRight, CircleDashed, Frown, Layers, Meh, MessageCircleQuestionMark, MessagesSquare, Minus, Smile, Timer, Users, type LucideIcon } from "lucide-react";
import type { Metadata } from "next";

import { EmptyState } from "@/components/EmptyState";
import { FeatureEmpty } from "@/components/FeatureEmpty";
import { Fold } from "@/components/Fold";
import { NoteLink } from "@/components/NoteLink";
import { PageGrid } from "@/components/PageGrid";
import { PageHeader } from "@/components/PageHeader";
import { Panel } from "@/components/Panel";
import type { QuarterPoint } from "@/components/QuarterChart";
import { QuarterSpark } from "@/components/team/QuarterSpark";
import { ReleaseLead } from "@/components/team/ReleaseLead";
import { surface, surfaceInset, surfacePad } from "@/components/surface";
import { ReviewScatter } from "@/components/team/ReviewScatter";
import { statValue } from "@/components/Tiles";
import { cardTitle } from "@/components/type";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { getManifest, getNotes } from "@/lib/board";
import { joinClauses } from "@/lib/chartSummary";
import { formatDate, formatInt } from "@/lib/format";
import {
  baseLine,
  coverageSentence,
  FLAG_WORD,
  formatSignal,
  GROUP_TITLE,
  headQuarter,
  JUDGEMENT_LINE,
  movementShort,
  pickHarmony,
  rowTitle,
  themeReadable,
  themeSignals,
  themeSummary,
  toHarmony,
  toneLine,
  unthemedSignals,
  type Harmony,
  type HarmonySignal,
  type HarmonyTheme,
  type SignalMovement,
  type ThemeFlag,
  type ThemeId,
} from "@/lib/harmony";
import { formatQuarter } from "@/lib/reviewDepth";
import { cn } from "@/lib/utils";

export const metadata: Metadata = { title: "Team" };

const TITLE = "Teamwork";

const points = (harmony: Harmony, id: string): QuarterPoint[] =>
  harmony.quarters.map((quarter) => ({ quarter: quarter.quarter, from: quarter.from, to: quarter.to, partial: quarter.partial, value: quarter.values[id] ?? null }));

const toneSource = (harmony: Harmony) => (harmony.toneModel ? `tone of sampled comments read by ${harmony.toneModel}; reactions and emoji counted` : "reactions and emoji counted");

// Only a flagged theme takes a colour, so the two that ask for attention stand out of the row of four.
const TILE: Record<ThemeFlag, string> = {
  look: "bg-warning-bg",
  good: "bg-success-bg",
  none: "",
};

const THEME_ICON: Record<ThemeId, LucideIcon> = { spread: Users, depth: Layers, flow: Timer, tone: MessagesSquare };

type Mood = "good" | "look" | "plain" | "open";

// A face per theme, in the colours of the flag pills. A theme without a direction gets a circle, not a face.
const MOOD: Record<Mood, { icon: LucideIcon; word: string; className: string; tone?: "better" | "worse" }> = {
  good: { icon: Smile, word: FLAG_WORD.good, className: "text-success", tone: "better" },
  look: { icon: Frown, word: FLAG_WORD.look, className: "text-warning", tone: "worse" },
  plain: { icon: Meh, word: "no flag", className: "text-muted-foreground" },
  open: { icon: CircleDashed, word: "not readable yet", className: "text-faint" },
};

const moodOf = (theme: Pick<HarmonyTheme, "flag" | "reading">): Mood => (theme.flag !== "none" ? theme.flag : themeReadable(theme) ? "plain" : "open");

function Face({ mood, className }: { mood: Mood; className?: string }) {
  const { icon: Icon, word, className: colour, tone } = MOOD[mood];
  return (
    <span title={word} data-checky-tone={tone} className={cn("inline-flex shrink-0", colour)}>
      <Icon className={className} aria-hidden="true" />
      <span className="sr-only">{word}</span>
    </span>
  );
}

function ThemeTile({ harmony, theme }: { harmony: Harmony; theme: HarmonyTheme }) {
  const count = themeSignals(harmony, theme).length;
  const ThemeIcon = THEME_ICON[theme.id];
  return (
    <li data-checky-box="" data-checky-title={theme.label} data-checky-sources={harmony.note.id} data-harmony-theme={theme.id} data-harmony-flag={theme.flag} className={cn("relative flex min-w-0 flex-col gap-2", surfaceInset, TILE[theme.flag])}>
      <div className="flex items-start justify-between gap-2">
        <div className="flex min-w-0 flex-col gap-1.5">
          {/* The link covers the tile, so the whole of it leads to the signals of the theme. */}
          <a href={`#theme-${theme.id}`} className="inline-flex items-center gap-1.5 text-[13px] font-medium text-muted-foreground no-underline after:absolute after:inset-0 after:rounded-lg hover:text-foreground">
            <ThemeIcon className="size-3.5 shrink-0" aria-hidden="true" />
            {theme.label}
          </a>
          <p className={statValue}>{theme.reading}</p>
        </div>
        <Face mood={moodOf(theme)} className="size-9 [stroke-width:1.75]" />
      </div>
      {theme.sentence ? <p className="text-[13px] leading-snug text-foreground">{theme.sentence}</p> : null}
      {theme.question ? (
        <p className="flex gap-1.5 border-t border-border pt-2 text-[13px] leading-snug font-medium text-foreground">
          <MessageCircleQuestionMark className="mt-0.5 size-3.5 shrink-0 text-warning" aria-hidden="true" />
          <span>
            <span className="sr-only">To ask the team: </span>
            {theme.question}
          </span>
        </p>
      ) : null}
      <p className="mt-auto flex items-center gap-1 pt-1 text-xs text-muted-foreground">
        <ArrowDown className="size-3 shrink-0" aria-hidden="true" />
        {formatInt(count)} {count === 1 ? "signal" : "signals"}
      </p>
    </li>
  );
}

/** The headline and the four themes side by side, above every number. */
function Summary({ harmony, head }: { harmony: Harmony; head: string }) {
  return (
    <section
      id="themes"
      data-checky-box=""
      data-checky-title="Themes"
      data-checky-sources={harmony.note.id}
      data-checky-data={joinClauses(themeSummary(harmony))}
      aria-labelledby="themes-title"
      className={cn("flex min-w-0 flex-col gap-4", surface, surfacePad)}
    >
      <header className="flex flex-col gap-1">
        <p className="text-[13px] text-muted-foreground">{head ? `${formatQuarter(head)} against the median of up to four earlier quarters` : "Four themes, each read from several signals"}</p>
        <h2 id="themes-title" className={cardTitle}>
          {harmony.headline || "Themes"}
        </h2>
      </header>
      <ul aria-label="Themes" className="m-0 grid list-none gap-3 p-0 sm:grid-cols-2 xl:grid-cols-4">
        {harmony.themes.map((theme) => (
          <ThemeTile key={theme.id} harmony={harmony} theme={theme} />
        ))}
      </ul>
      <div className="flex flex-col gap-1.5 text-xs text-muted-foreground">
        <p className="flex flex-wrap items-center gap-x-4 gap-y-1">
          {/* Only the faces this export shows, so the key names nothing the page lacks. */}
          {(["look", "good", "plain", "open"] as const)
            .filter((mood) => harmony.themes.some((theme) => moodOf(theme) === mood))
            .map((mood) => (
              <span key={mood} className="inline-flex items-center gap-1.5" aria-hidden="true">
                <Face mood={mood} className="size-3.5" />
                {MOOD[mood].word}
              </span>
            ))}
        </p>
        <p className="text-faint">{JUDGEMENT_LINE}</p>
      </div>
    </section>
  );
}

const MOVEMENT_ICON: Record<SignalMovement, typeof ArrowRight> = { up: ArrowUpRight, down: ArrowDownRight, level: ArrowRight, not_enough_data: Minus };

function Movement({ signal }: { signal: HarmonySignal }) {
  const moved = signal.movement === "up" || signal.movement === "down";
  const Icon = MOVEMENT_ICON[signal.movement];
  return (
    <>
      {/* One colour for every direction: a signal alone has no agreed good way to move, only a theme judges. */}
      <span className={cn("inline-flex items-center gap-1.5 text-sm whitespace-nowrap tabular-nums", moved ? "font-medium text-foreground" : "text-muted-foreground")}>
        <Icon className={cn("size-4 shrink-0", moved ? "" : "text-faint")} aria-hidden="true" />
        {moved ? (
          <>
            <span className="sr-only">{signal.movement}</span>
            {movementShort(signal).replace(/^(up|down) /, "")}
          </>
        ) : (
          movementShort(signal)
        )}
      </span>
      {signal.movement === "not_enough_data" && signal.reason ? <span className="block max-w-[34ch] text-xs leading-snug text-muted-foreground">{signal.reason}</span> : null}
    </>
  );
}

function SignalRow({ harmony, signal, head }: { harmony: Harmony; signal: HarmonySignal; head: string }) {
  const latest = signal.latest;
  const stated = latest !== null && latest.value !== null;
  const base = stated ? baseLine(signal) : "";
  return (
    <tr data-harmony-signal={signal.id} data-harmony-movement={signal.movement} title={rowTitle(signal)} className="hover:bg-surface-hover">
      <th scope="row" className="py-2.5 pr-4 text-left align-middle font-normal">
        <span className="block text-sm leading-snug text-foreground">{signal.label}</span>
        {base ? <span className="block text-xs text-muted-foreground">{base}</span> : null}
        {/* A phone has no room for the column, so the movement moves under the label. */}
        <span className="mt-1 block sm:hidden">
          <Movement signal={signal} />
        </span>
      </th>
      <td className="py-2.5 text-right align-middle whitespace-nowrap tabular-nums sm:pr-6">
        {stated ? (
          <>
            <span className="text-base font-semibold text-foreground">{formatSignal(signal, latest.value)}</span>
            {/* Named only when it is not the quarter of the column head. */}
            {latest.quarter !== head ? <span className="block text-xs text-muted-foreground">{formatQuarter(latest.quarter)}</span> : null}
          </>
        ) : (
          <span className="text-sm text-faint">none</span>
        )}
      </td>
      <td className="py-2.5 pr-4 align-middle max-sm:hidden">
        <Movement signal={signal} />
      </td>
      <td className="py-1.5 align-middle max-sm:hidden">
        <QuarterSpark title={signal.label} points={points(harmony, signal.id)} format={(value) => formatSignal(signal, value)} baseline={signal.baseline} latest={latest?.quarter} />
      </td>
    </tr>
  );
}

interface SignalGroupProps {
  harmony: Harmony;
  head: string;
  id: string;
  label: string;
  theme?: HarmonyTheme;
  /** A quiet line beside the label: where the numbers come from, or why there are none. */
  note?: string;
  signals: readonly HarmonySignal[];
}

function SignalGroup({ harmony, head, id, label, theme, note, signals }: SignalGroupProps) {
  if (signals.length === 0) return null;
  return (
    <tbody id={id} data-checky-box="" data-checky-title={label} data-checky-sources={harmony.note.id} className="scroll-mt-24 [&>tr:not(:first-child)]:border-t [&>tr:not(:first-child)]:border-border">
      <tr>
        <th scope="rowgroup" colSpan={4} className="pt-6 pb-2 text-left font-normal">
          <span className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
            {theme ? <Face mood={moodOf(theme)} className="size-5" /> : null}
            <span className="text-sm font-semibold text-foreground">{label}</span>
            {theme ? <span className="text-sm text-foreground">{theme.reading}</span> : null}
            {note ? <span className="text-xs text-muted-foreground">{note}</span> : null}
          </span>
        </th>
      </tr>
      {signals.map((signal) => (
        <SignalRow key={signal.id} harmony={harmony} signal={signal} head={head} />
      ))}
    </tbody>
  );
}

function Legend() {
  return (
    <p className="flex flex-wrap items-center gap-x-5 gap-y-1.5 text-xs text-muted-foreground max-sm:hidden">
      <span className="inline-flex items-center gap-1.5">
        <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true">
          <circle className="fill-chart-1" cx="5" cy="5" r="3.5" />
        </svg>
        the quarter stated
      </span>
      <span className="inline-flex items-center gap-1.5">
        <svg width="18" height="10" viewBox="0 0 18 10" aria-hidden="true">
          <line className="stroke-border-strong [stroke-dasharray:3_3]" x1="0" x2="18" y1="5" y2="5" />
        </svg>
        its baseline
      </span>
      <span className="inline-flex items-center gap-1.5">
        <svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true">
          <circle className="fill-card stroke-chart-1 [stroke-width:1.25]" cx="5" cy="5" r="2.75" />
        </svg>
        a quarter that is not over
      </span>
      <span>Every line starts at zero. Point at a quarter for its value.</span>
    </p>
  );
}

const cell = (signal: HarmonySignal, value: number | null | undefined) => (value === null || value === undefined ? <span className="text-faint">none</span> : formatSignal(signal, value));

function DataFold({ harmony }: { harmony: Harmony }) {
  return (
    <Fold summary="Every quarter as numbers" count={harmony.quarters.length} className="text-[13px]" contentClassName="mt-2">
      <Table className="text-[13px]">
        <TableHeader>
          <TableRow>
            <TableHead scope="col" className="pl-0">
              Quarter
            </TableHead>
            <TableHead scope="col" className="text-right">
              Pull requests merged
            </TableHead>
            {harmony.signals.map((signal) => (
              <TableHead key={signal.id} scope="col" className="text-right last:pr-0">
                {signal.label}
              </TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          {harmony.quarters.map((quarter) => (
            <TableRow key={quarter.quarter}>
              <TableCell className="pl-0 tabular-nums">
                {formatQuarter(quarter.quarter)}
                {quarter.partial ? <span className="text-faint"> · partial</span> : null}
                {quarter.enoughPeople ? null : <span className="text-faint"> · too few people</span>}
              </TableCell>
              <TableCell className="text-right tabular-nums">{quarter.merged === null ? <span className="text-faint">none</span> : formatInt(quarter.merged)}</TableCell>
              {harmony.signals.map((signal) => (
                <TableCell key={signal.id} className="text-right tabular-nums last:pr-0">
                  {cell(signal, quarter.values[signal.id])}
                </TableCell>
              ))}
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </Fold>
  );
}

export default async function TeamPage(props: PageProps<"/[repo]/team">) {
  const { repo } = await props.params;
  const [manifest, notes] = await Promise.all([getManifest(repo), getNotes(repo, "team.harmony")]);
  const name = manifest?.display_name ?? repo;
  const harmony = toHarmony(pickHarmony(notes));

  if (!harmony) {
    return (
      <PageGrid>
        <PageHeader title={TITLE} description={name} />
        <FeatureEmpty manifest={manifest} feature="team">
          <EmptyState title="No team signals in this export" command="checky run">
            <p>This page shows how the team reviews and talks, per quarter, from the team.harmony note. The export holds none.</p>
          </EmptyState>
        </FeatureEmpty>
        <ReviewScatter repo={repo} />
        <ReleaseLead repo={repo} />
      </PageGrid>
    );
  }

  const quiet = harmony.quarters.filter((quarter) => !quarter.enoughPeople);
  const partial = harmony.quarters.filter((quarter) => quarter.partial);
  const coverage = coverageSentence(harmony.coverage);
  const themed = harmony.themes.length > 0;
  const head = headQuarter(harmony.signals);
  const noTone = toneLine(harmony);
  const group = { harmony, head };

  return (
    <PageGrid>
      <PageHeader
        title={TITLE}
        description="How the team reviews and talks in pull requests, for the team as a whole and never per person."
        meta={
          <>
            <span>
              history {formatDate(harmony.windowFrom) || "?"} to {formatDate(harmony.windowTo) || "?"}
            </span>
            <NoteLink repo={repo} id={harmony.note.id} title="Open the team.harmony note with its trace">
              <span className="font-mono">team.harmony {harmony.note.id}</span>
            </NoteLink>
          </>
        }
      />

      {themed ? <Summary harmony={harmony} head={head} /> : null}

      <Panel
        title={themed ? "The signals behind the themes" : "Signals"}
        description={head ? `${formatQuarter(head)} against its baseline, the median of up to four earlier quarters` : "per calendar quarter"}
        info="A signal moves up, down or level against its baseline. That alone says nothing about good or bad: a fast merge can be a rubber stamp. Only a theme judges, from several signals together."
        id="signals"
        data-checky-sources={harmony.note.id}
      >
        <div className="overflow-x-auto">
          <table className="w-full border-collapse">
            <thead>
              <tr className="border-b border-border-strong text-xs text-muted-foreground [&>th]:pb-1.5 [&>th]:font-medium">
                <th scope="col" className="pr-4 text-left">
                  Signal
                </th>
                <th scope="col" className="w-24 text-right whitespace-nowrap sm:pr-6">
                  {head ? formatQuarter(head) : "Latest"}
                </th>
                <th scope="col" className="w-72 pr-4 text-left whitespace-nowrap max-sm:hidden">
                  Against baseline
                </th>
                <th scope="col" className="w-[264px] text-left whitespace-nowrap max-sm:hidden">
                  Per quarter
                </th>
              </tr>
            </thead>
            {themed ? (
              <>
                {harmony.themes.map((theme) => (
                  <SignalGroup
                    key={theme.id}
                    {...group}
                    id={`theme-${theme.id}`}
                    label={theme.label}
                    theme={theme}
                    note={theme.id === "tone" ? (noTone && noTone !== theme.sentence ? noTone : toneSource(harmony)) : undefined}
                    signals={themeSignals(harmony, theme)}
                  />
                ))}
                <SignalGroup {...group} id="other-signals" label="Other signals" note="named by no theme" signals={unthemedSignals(harmony)} />
              </>
            ) : (
              // A note without themes (an older export): the signals under their two groups.
              (["collaboration", "tone"] as const).map((name) => (
                <SignalGroup
                  key={name}
                  {...group}
                  id={name}
                  label={GROUP_TITLE[name]}
                  note={name === "tone" ? noTone || toneSource(harmony) : "counted from the review records of merged pull requests"}
                  signals={harmony.signals.filter((signal) => signal.group === name)}
                />
              ))
            )}
          </table>
        </div>
        <div className="flex flex-col gap-3 border-t border-border pt-3">
          <Legend />
          {harmony.quarters.length > 0 ? <DataFold harmony={harmony} /> : null}
        </div>
      </Panel>

      <ReviewScatter repo={repo} />

      <ReleaseLead repo={repo} />

      <Panel title="Limits of these signals" description={coverage || "team-level aggregates only"} id="caveats">
        <div className="flex flex-col gap-2 text-sm">
          {harmony.caveats.length > 0 ? (
            <ul className="m-0 flex list-disc flex-col gap-1 pl-5">
              {harmony.caveats.map((caveat) => (
                <li key={caveat}>{caveat}</li>
              ))}
            </ul>
          ) : (
            <p>These signals describe recorded review and comment activity, not how the team feels.</p>
          )}
          {harmony.rule ? <p className="text-[13px] text-muted-foreground">{harmony.rule}</p> : null}
          {quiet.length > 0 ? (
            <p className="text-[13px] text-muted-foreground">
              {quiet.map((quarter) => formatQuarter(quarter.quarter)).join(", ")} had too few active people to state anything, so {quiet.length === 1 ? "it shows" : "they show"} no value.
            </p>
          ) : null}
          {partial.length > 0 ? (
            <p className="text-[13px] text-muted-foreground">
              Partial: {partial.map((quarter) => `${formatQuarter(quarter.quarter)} from ${formatDate(quarter.from)} to ${formatDate(quarter.to)}`).join(", ")}. A partial quarter is drawn hollow.
            </p>
          ) : null}
        </div>
      </Panel>
    </PageGrid>
  );
}
