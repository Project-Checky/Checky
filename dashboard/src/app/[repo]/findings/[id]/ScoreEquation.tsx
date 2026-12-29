import { Fragment } from "react";

import { ScoreCard } from "@/components/ScoreBadge";
import { surface, surfacePad } from "@/components/surface";
import { statValue } from "@/components/Tiles";
import { FACTOR_MEANING, Fill } from "@/components/views/ScoreFactors";
import { capitalize, detectorNoun } from "@/lib/detectors";
import { FACTORS, type Factor, type Finding } from "@/lib/findings";
import { formatScore } from "@/lib/scoreBand";
import { cn } from "@/lib/utils";

import { joinWords, text } from "./words";

// The ranked note names the metric each factor was read from ("basis"). These say it in words.
// An unknown basis falls back to the general meaning from config/ranking.yaml.
const BASIS: Record<string, string> = {
  "file.churn_12m": "percentile of the commits to its files in the twelve months before the snapshot",
  "module.churn_12m": "percentile of the commits to the module in the twelve months before the snapshot",
  "file.reach": "percentile of the files that depend on it, directly or not",
  "module.fan_in": "percentile of the modules that depend on it",
};

function reason(finding: Finding, factor: Factor): string {
  if (finding.missing.includes(factor)) return "not measured, a default value stands in";
  if (factor === "severity") return finding.detector ? `fixed for every ${detectorNoun(finding.detector, 1, finding.names)}` : FACTOR_MEANING.severity;
  const basis = finding.ranked?.payload.basis;
  const key = typeof basis === "object" && basis !== null ? text((basis as Record<string, unknown>)[factor]) : "";
  return BASIS[key] ?? FACTOR_MEANING[factor];
}

// On a wide column the signs stand between the tiles. On a narrow one the tiles form a 2 x 2 grid with the
// score below, and each sign moves into the head of its tile, so a line never starts with a lone sign.
const Operator = ({ children }: { children: string }) => (
  <span aria-hidden="true" className="hidden self-center text-lg text-muted-foreground @3xl:block">
    {children}
  </span>
);

const LeadSign = ({ children }: { children: string }) => (
  <span aria-hidden="true" className="mr-1.5 text-muted-foreground @3xl:hidden">
    {children}
  </span>
);

/**
 * score = severity x reach x activity x confidence: four factor tiles, the operators between them
 * and the score at the end. The only place the page shows the score.
 */
export function ScoreEquation({ finding, snapshotLabel }: { finding: Finding; snapshotLabel?: string }) {
  if (finding.notAnalysed) {
    return <p className="text-sm leading-relaxed">Nothing was analysed, so this entry has no score and no place in the order.</p>;
  }
  const present = FACTORS.filter((factor) => typeof finding.factors[factor] === "number");
  const score = finding.score;
  const absent = FACTORS.filter((factor) => !present.includes(factor));

  return (
    <>
      {present.length === 0 ? (
        <p className="text-sm leading-relaxed">The export holds no score for this finding.</p>
      ) : (
        <div
          role="group"
          aria-label={`Score ${score === null ? "not set" : formatScore(score)} = ${FACTORS.map((factor) => `${factor} ${finding.factors[factor]?.toFixed(2) ?? "not set"}`).join(" × ")}`}
          className="@container"
        >
          <div className="grid grid-cols-2 gap-2.5 @3xl:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)_auto_minmax(0,1fr)_auto_minmax(0,1fr)_auto_minmax(0,1fr)]">
            {FACTORS.map((factor, index) => {
              const value = finding.factors[factor];
              const isMissing = finding.missing.includes(factor);
              return (
                <Fragment key={factor}>
                  {index > 0 ? <Operator>×</Operator> : null}
                  <div className={cn(surface, surfacePad, "flex min-w-0 flex-col gap-1.5")}>
                    <span className="text-[13px] text-muted-foreground">
                      {index > 0 ? <LeadSign>×</LeadSign> : null}
                      {capitalize(factor)}
                    </span>
                    <span className={cn(statValue, typeof value !== "number" && "text-faint")}>
                      {typeof value === "number" ? value.toFixed(2) : "not set"}
                    </span>
                    {typeof value === "number" ? (
                      <span className="flex h-1 overflow-hidden rounded-full bg-muted">
                        <Fill value={value} isMissing={isMissing} />
                      </span>
                    ) : null}
                    <span className={cn("text-[13px] leading-snug", isMissing ? "text-faint" : "text-muted-foreground")}>
                      {typeof value === "number" ? reason(finding, factor) : "not in the export"}
                    </span>
                  </div>
                </Fragment>
              );
            })}
            <Operator>=</Operator>
            {score === null ? (
              <div className={cn(surface, surfacePad, "col-span-2 flex min-w-0 flex-col gap-1.5 @3xl:col-span-1")}>
                <span className="text-[13px] text-muted-foreground">
                  <LeadSign>=</LeadSign>
                  Score
                </span>
                <span className={cn(statValue, "text-faint")}>not set</span>
              </div>
            ) : (
              // The rating card is the result of the product, so it closes the row instead of sitting in the page head.
              <div className="col-span-2 flex min-w-0 items-center gap-3 @3xl:col-span-1 @3xl:justify-center">
                <LeadSign>=</LeadSign>
                <ScoreCard score={score} />
              </div>
            )}
          </div>
        </div>
      )}
      {finding.missing.length > 0 ? (
        <p className="text-[13px] text-muted-foreground">A default value stands in for a factor, so the rank of this finding is less certain.</p>
      ) : null}
      {present.length > 0 && absent.length > 0 ? (
        <p className="text-[13px] text-muted-foreground">The export holds no value for {joinWords(absent)}, so the score cannot be checked against the factors.</p>
      ) : null}
      <p className="text-[13px] text-muted-foreground">
        The score is the product of the four factors, times 100. The ranking{snapshotLabel ? ` of snapshot ${snapshotLabel}` : ""} is computed. No model takes part in it.
      </p>
    </>
  );
}
