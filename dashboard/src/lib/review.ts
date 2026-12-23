import "server-only";

import { spawn } from "node:child_process";

import { askEnvironment, checkyProgram, checkyRoot, configured, parseOutput } from "./ask";

// Runs "checky review" for one verdict on a derived decision. The command records the verdict in the review
// log at once, then makes the board and the export show it, then runs the thinkers that depend on decisions.
// It says so after each step, so the page need not wait for the slow part.
// It is started without a shell: every value is one argument and is never interpreted.

export const VERDICTS = ["confirmed", "corrected", "rejected", "withdrawn"] as const;
export type Verdict = (typeof VERDICTS)[number];

/**
 * How long a command may work on the board before it is stopped. The time counts from the moment it has
 * the board ("applied"), not from its start: before that it waits for the commands ahead of it. It is
 * longer than the longest single model request (15 minutes at the highest effort), so a paid request is
 * not cut off.
 */
export const REVIEW_TIMEOUT_SECONDS = 1800;

/**
 * Program and first arguments of "checky review". Default: bin/checky review, in the repository root.
 * Where CHECKY_ASK_CMD names the command line itself ("/usr/local/bin/checky ask", as in the deployed image),
 * the same program is used with "review" in place of "ask". Another CHECKY_ASK_CMD, such as a test script,
 * knows nothing about reviews and is ignored.
 */
export function reviewCommand(): string[] {
  const custom = configured();
  if (custom && custom.at(-1) === "ask") return [...custom.slice(0, -1), "review"];
  return [checkyProgram(), "review"];
}

export interface ReviewInput {
  adrId: string;
  verdict: Verdict;
  reviewer: string;
  comment: string;
  reason: string;
  alternatives: string;
  /** With rejected: "not_architecture", or empty. */
  ground: string;
}

/** What the command has said so far about one verdict. */
export interface ReviewProgress {
  /** recorded: the verdict is in the review log. applied: the board and the export show it. done: everything behind it ran. */
  phase: "recorded" | "applied" | "done";
  /** Why this step did not work, or null. */
  error: string | null;
}

/**
 * Starts the command for one verdict and reports each step it prints. `onStep` is called for "recorded"
 * within a moment, then for "applied" and "done" as they happen, or once with an error when the command
 * could not say anything. The promise resolves when the command has ended. Never throws.
 */
export function runReview(repo: string, input: ReviewInput, onStep: (step: ReviewProgress) => void): Promise<void> {
  const [program = checkyProgram(), ...first] = reviewCommand();
  // "--name=value" keeps a value that starts with "--" from being read as an option
  const args = [...first, repo, input.adrId, `--verdict=${input.verdict}`, `--reviewer=${input.reviewer}`, "--json"];
  if (input.comment) args.push(`--comment=${input.comment}`);
  if (input.verdict === "rejected" && input.ground === "not_architecture") args.push("--ground=not_architecture");
  if (input.verdict === "corrected") {
    if (input.reason) args.push(`--reason=${input.reason}`);
    if (input.alternatives) args.push(`--alternatives=${input.alternatives}`);
  }
  return new Promise((resolve) => {
    let said = false;
    let pending = "";
    let errors = "";
    const report = (step: ReviewProgress) => {
      said = true;
      onStep(step);
    };
    const child = spawn(/* turbopackIgnore: true */ program, args, {
      cwd: checkyRoot(),
      env: askEnvironment(),
      shell: false,
      windowsHide: true,
      stdio: ["ignore", "pipe", "pipe"],
    });
    let timer: ReturnType<typeof setTimeout> | undefined;
    // one JSON object per line, as each step ends
    child.stdout.on("data", (chunk: Buffer) => {
      pending += chunk.toString("utf8");
      const lines = pending.split("\n");
      pending = lines.pop() ?? "";
      for (const line of lines) {
        const data = parseOutput(line);
        if (!data || typeof data.phase !== "string") continue;
        const phase = data.phase === "recorded" || data.phase === "applied" ? data.phase : "done";
        if (phase === "applied" && timer === undefined) timer = setTimeout(() => child.kill(), REVIEW_TIMEOUT_SECONDS * 1000);
        report({ phase, error: typeof data.error === "string" && data.error.length > 0 ? data.error : null });
      }
    });
    child.stderr.on("data", (chunk: Buffer) => {
      errors = (errors + chunk.toString("utf8")).slice(-2000);
    });
    child.on("error", (error: NodeJS.ErrnoException) => {
      clearTimeout(timer);
      report({
        phase: "recorded",
        error: error.code === "ENOENT" ? `The command "${program}" was not found. A verdict needs the Checky command line on this machine.` : `The command could not start. ${error.message}`,
      });
      resolve();
    });
    child.on("close", (code) => {
      clearTimeout(timer);
      // the command ended without a word: say why, so the caller does not wait for a step that never comes
      if (!said) report({ phase: "recorded", error: `The command failed${typeof code === "number" ? ` with exit code ${code}` : ""}. ${errors.trim().slice(0, 400)}`.trim() });
      else if (code !== 0 && errors.trim()) console.error(`[review ${repo} ${input.adrId}] ${errors.trim().slice(0, 400)}`);
      resolve();
    });
  });
}
