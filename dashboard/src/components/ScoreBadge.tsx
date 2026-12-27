import { formatScore, scoreBand } from "@/lib/scoreBand";
import { cn } from "@/lib/utils";

interface ScoreBadgeProps {
  score: number;
  /** "end" for the top right corner of a card, "start" when it sits in a line of text. Default: end. */
  align?: "start" | "end";
  className?: string;
}

/**
 * The score of a finding as the key figure of a result card: a grey prefix, the number, and the band word
 * from src/lib/scoreBand under it.
 */
export function ScoreBadge({ score, align = "end", className }: ScoreBadgeProps) {
  const band = scoreBand(score);
  return (
    <span className={cn("inline-flex shrink-0 flex-col", align === "end" ? "items-end text-right" : "items-start", className)}>
      <span className="inline-flex items-baseline gap-1.5 whitespace-nowrap">
        <span className="text-sm text-muted-foreground">Score</span>
        <span className="text-[28px] leading-none font-semibold text-foreground tabular-nums">{formatScore(score)}</span>
      </span>
      {band ? <span className="mt-1 text-[13px] leading-tight whitespace-nowrap text-muted-foreground">{band.label}</span> : null}
    </span>
  );
}

/** The score without its prefix, for the head of a finding page and the finding rows: the number large, the band word under it. */
export function ScoreCard({ score, size = "md", className }: { score: number; size?: "sm" | "md"; className?: string }) {
  const band = scoreBand(score);
  return (
    <span
      className={cn("flex shrink-0 flex-col items-end text-right text-foreground", className)}
      role="img"
      aria-label={`Checky Score ${formatScore(score)}${band ? `, ${band.label}` : ""}`}
    >
      <span className={cn("leading-none font-semibold tabular-nums", size === "sm" ? "text-[28px]" : "text-[40px]")}>{formatScore(score)}</span>
      {band ? <span className="mt-1 text-[13px] leading-tight whitespace-nowrap text-muted-foreground">{band.label}</span> : null}
    </span>
  );
}

interface RankNumeralProps {
  rank: number | string;
  size?: "sm" | "md" | "lg";
  className?: string;
}

const RANK = { sm: "min-w-7 text-xl", md: "min-w-9 text-[28px] sm:text-[34px]", lg: "-mt-1 min-w-9 text-[40px] sm:-mt-2.5 sm:text-[60px]" } as const;

/** The position of a finding in the ranking. Large, because the list is sorted by it. */
export function RankNumeral({ rank, size = "md", className }: RankNumeralProps) {
  return (
    <span
      aria-label={`Rank ${rank}`}
      className={cn("shrink-0 leading-none font-semibold text-foreground tabular-nums", RANK[size], className)}
    >
      {rank}
    </span>
  );
}
