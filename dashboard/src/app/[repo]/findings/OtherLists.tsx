import { TriangleAlert } from "lucide-react";
import type { ReactNode } from "react";

import { AppLink } from "@/components/AppLink";
import { InfoTip } from "@/components/InfoTip";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { detectorName } from "@/lib/detectors";
import type { Finding } from "@/lib/findings";
import { findingHref } from "@/lib/links";
import type { Persona } from "@/lib/persona";

import { ResultList, type Triage } from "./ResultList";

// The lists next to the ranked one. None of them is an all-clear: a gone finding may be fixed or only moved,
// an entry without rank was not placed, a not analysed one had no source to read.

/** Findings that are gone, shown as full cards. The rest is one line each. */
const GONE_OPEN = 10;

interface ListProps {
  repo: string;
  findings: readonly Finding[];
  persona: Persona;
  snapshotOf: (finding: Finding) => string | undefined;
  triage?: Triage;
}

function Caption({ children }: { children: ReactNode }) {
  return <p className="flex items-center gap-1 text-sm text-muted-foreground">{children}</p>;
}

export function GoneList({ repo, findings, persona, snapshotOf, triage, earlier, current }: ListProps & { earlier: string; current: string }) {
  return (
    <div className="flex flex-col gap-4">
      <Caption>
        Findings of {earlier} that {current} no longer has, with their rank at {earlier}
        <InfoTip label="When a finding counts as gone">
          A finding counts as gone only when its detector checked this snapshot in full. A detector at its limit of findings per snapshot may still have it, so its findings are
          not listed here.
        </InfoTip>
      </Caption>
      <ResultList repo={repo} title={`Findings of ${earlier} that are gone`} findings={findings.slice(0, GONE_OPEN)} persona={persona} snapshotOf={snapshotOf} triage={triage} />
      {findings.length > GONE_OPEN ? (
        <Card className="gap-0 py-0">
          <Collapsible>
            <CollapsibleTrigger asChild>
              <Button variant="link" size="sm" className="mx-4 my-2">
                Show {findings.length - GONE_OPEN} more
              </Button>
            </CollapsibleTrigger>
            <CollapsibleContent>
              <ol className="m-0 flex list-none flex-col gap-1 px-4 pt-1 pb-4 text-sm">
                {findings.slice(GONE_OPEN).map((finding) => (
                  <li key={finding.id} className="grid grid-cols-[2.25rem_minmax(0,1fr)_max-content] items-baseline gap-4">
                    <span className="text-right font-mono text-muted-foreground tabular-nums">{finding.rank ?? "n/a"}</span>
                    <AppLink href={findingHref(repo, finding.id)} className="text-foreground [overflow-wrap:anywhere] hover:text-primary">
                      {finding.title}
                    </AppLink>
                    <span className="text-xs text-faint">{finding.detector ? detectorName(finding.detector, finding.names) : null}</span>
                  </li>
                ))}
              </ol>
            </CollapsibleContent>
          </Collapsible>
        </Card>
      ) : null}
    </div>
  );
}

export function UnrankedList(props: ListProps) {
  return (
    <div className="flex flex-col gap-4">
      <Caption>Candidates that the ranking did not place</Caption>
      <ResultList title="Findings without rank" {...props} />
    </div>
  );
}

export function NotAnalysedList(props: ListProps) {
  return (
    <div className="flex flex-col gap-4">
      <Alert variant="warning" role="note">
        <TriangleAlert aria-hidden="true" />
        <AlertDescription className="text-foreground">
          A source was missing for these entries. They are not findings about the code, and they do not mean that there is no problem.
        </AlertDescription>
      </Alert>
      <ResultList title="Entries that were not analysed" {...props} />
    </div>
  );
}
