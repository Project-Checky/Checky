import { shellContainer } from "@/components/shell";
import { cardTitle, sectionTitle } from "@/components/type";
import { cn } from "@/lib/utils";
import { BookOpenCheckIcon, CalculatorIcon, CodeXmlIcon, GitCompareIcon, type LucideIcon } from "lucide-react";

interface Step {
  title: string;
  text: string;
}

interface Block extends Step {
  icon: LucideIcon;
}

// The way of one analysis, in the order of the levels of the pipeline (README, "How it works").
const STEPS: readonly Step[] = [
  {
    title: "Read",
    text: "Thinkers collect the commits and files from Git, and the pull requests, issues, reviews and CI runs from GitHub.",
  },
  {
    title: "Map",
    text: "They parse the code and work out which file imports which, how the modules depend on each other and how often each file changes.",
  },
  {
    title: "Detect",
    text: "Detectors look for trouble: dependency cycles, hotspot files, code without tests, broken architecture rules and duplicated code.",
  },
  {
    title: "Rank",
    text: "Every finding gets a score, and the finding with the highest score comes first.",
  },
  {
    title: "Explain",
    text: "Checky writes the briefing from the measured facts and answers your questions. Text that a model wrote is labelled.",
  },
];

// The counts are those of `checky catalog`: 52 thinkers, 10 of them of the types decision_model and llm.
const CLAIMS: readonly Block[] = [
  {
    icon: CodeXmlIcon,
    title: "Traceable",
    text: "Every note records which notes it was derived from. A click on any finding walks down to the lines of code behind it.",
  },
  {
    icon: BookOpenCheckIcon,
    title: "Deterministic",
    text: "42 of the 52 thinkers are plain code without a model. A model is used only where plain code cannot do the job, and it never decides the order of the findings.",
  },
  {
    icon: CalculatorIcon,
    title: "Ranked",
    text: "Findings are ranked by score: severity, reach, activity and confidence multiplied together.",
  },
  {
    icon: GitCompareIcon,
    title: "Compared",
    text: "Two snapshots of a repository are compared, so you see what drifted between them.",
  },
];

export function HowItWorks() {
  return (
    <section className={cn(shellContainer, "mt-16 flex flex-col gap-6")} aria-labelledby="how-heading">
      <div className="flex flex-col gap-3">
        <h2 id="how-heading" className={sectionTitle}>
          How Checky works
        </h2>
        <p className="max-w-3xl text-base leading-relaxed text-muted-foreground">
          Checky is made of 52 small programs called thinkers. Each one does a single job: one reads the Git history, another looks for
          dependency cycles, another ranks the findings. A thinker writes down what it found as a note, and the next thinker builds on
          that note.
        </p>
      </div>

      <ol className="grid border-t-2 border-foreground sm:grid-cols-2 sm:gap-x-6 lg:grid-cols-5">
        {STEPS.map(({ title, text }, index) => (
          <li key={title} className="flex min-w-0 flex-col gap-1.5 pt-4 pb-2">
            <span className="text-3xl leading-none font-semibold tabular-nums" aria-hidden="true">
              {index + 1}
            </span>
            <h3 className={cn(cardTitle, "mt-1.5")}>{title}</h3>
            <p className="text-sm leading-relaxed text-muted-foreground">{text}</p>
          </li>
        ))}
      </ol>

      <div className="mt-4 grid gap-x-8 gap-y-6 rounded-lg bg-muted px-5 py-6 sm:grid-cols-2 sm:px-7 lg:grid-cols-4">
        {CLAIMS.map(({ icon: Icon, title, text }) => (
          <div key={title} className="flex min-w-0 flex-col gap-1.5">
            <h3 className={cn(cardTitle, "flex items-center gap-2")}>
              <Icon className="size-[18px] shrink-0" strokeWidth={1.75} aria-hidden="true" />
              {title}
            </h3>
            <p className="text-sm leading-relaxed text-muted-foreground">{text}</p>
          </div>
        ))}
      </div>
    </section>
  );
}
