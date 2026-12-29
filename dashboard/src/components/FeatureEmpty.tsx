import type { ReactNode } from "react";

import { EmptyState } from "@/components/EmptyState";
import { offSentence, switchedOff } from "@/lib/features";
import type { Manifest } from "@/lib/types";

interface FeatureEmptyProps {
  manifest: Pick<Manifest, "switched_off"> | null;
  /** Id of the feature behind the page, see `checky catalog --features`. */
  feature: string;
  /** Shown when the feature is on but there is no data yet. */
  children: ReactNode;
}

/** The empty state of a page. It says so if the feature behind the page is switched off. */
export function FeatureEmpty({ manifest, feature, children }: FeatureEmptyProps) {
  const off = switchedOff(manifest, feature);
  if (!off) return children;
  return (
    <EmptyState title={`Switched off: ${off.label}`}>
      <p>{offSentence(off)}</p>
    </EmptyState>
  );
}
