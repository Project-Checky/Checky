import type { ReactNode } from "react";

import { EmptyState } from "@/components/EmptyState";
import { offSentence, switchedOff } from "@/lib/features";
import type { Manifest } from "@/lib/types";

interface FeatureEmptyProps {
  manifest: Pick<Manifest, "switched_off"> | null;
  /** Id of the feature that fills the page, as `checky catalog --features` lists it. */
  feature: string;
  /** What the page says when the feature is on and there is still nothing to show. */
  children: ReactNode;
}

/** The empty state of a page. If its feature is switched off, it says so instead of asking for another run. */
export function FeatureEmpty({ manifest, feature, children }: FeatureEmptyProps) {
  const off = switchedOff(manifest, feature);
  if (!off) return children;
  return (
    <EmptyState title={`Switched off: ${off.label}`}>
      <p>{offSentence(off)}</p>
    </EmptyState>
  );
}
