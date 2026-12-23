import "server-only";

import { spawn } from "node:child_process";

import { askEnvironment, checkyProgram, checkyRoot, parseOutput } from "./ask";
import { REVIEW_TIMEOUT_SECONDS, reviewCommand } from "./review";

// Runs "checky apply-reviews": the analysis behind the decisions follows the verdicts that wait. A verdict
// itself only records and shows the decision. This step reruns rules, drift verdicts, judgments and topics,
// which takes minutes and calls models, so someone starts it, or the next regular run does it.

const RUNNING_KEY = Symbol.for("checky.applyReviews.running");

function runningNow(): Set<string> {
  const holder = globalThis as unknown as Record<symbol, Set<string> | undefined>;
  return (holder[RUNNING_KEY] ??= new Set());
}

/** A run of this step that this server started for the repository has not ended yet. */
export function applyingReviews(repo: string): boolean {
  return runningNow().has(repo);
}

/**
 * Starts the command and returns at once. Returns why it did not start, or null. What goes wrong later is
 * written to the server log: the page then still says that verdicts wait.
 */
export function startApplyReviews(repo: string): string | null {
  if (applyingReviews(repo)) return "The analysis is already following the verdicts of this repository.";
  const [program = checkyProgram(), ...first] = reviewCommand();
  // the same program as for a verdict, with the other command name
  const args = [...first.slice(0, -1), "apply-reviews", repo, "--json"];
  runningNow().add(repo);
  let output = "";
  let errors = "";
  const child = spawn(/* turbopackIgnore: true */ program, args, {
    cwd: checkyRoot(),
    env: askEnvironment(),
    shell: false,
    windowsHide: true,
    stdio: ["ignore", "pipe", "pipe"],
  });
  const timer = setTimeout(() => child.kill(), REVIEW_TIMEOUT_SECONDS * 1000);
  child.stdout.on("data", (chunk: Buffer) => {
    output = (output + chunk.toString("utf8")).slice(-20000);
  });
  child.stderr.on("data", (chunk: Buffer) => {
    errors = (errors + chunk.toString("utf8")).slice(-2000);
  });
  const ended = (problem: string | null) => {
    clearTimeout(timer);
    runningNow().delete(repo);
    if (problem) console.error(`[apply-reviews ${repo}] ${problem}`);
  };
  child.on("error", (error) => ended(`the command could not start: ${error.message}`));
  child.on("close", (code) => {
    const data = parseOutput(output.trim().split("\n").at(-1) ?? "");
    const stated = data && typeof data.error === "string" && data.error.length > 0 ? data.error : null;
    ended(stated ?? (code === 0 ? null : `the command ended with code ${code}. ${errors.trim().slice(0, 400)}`));
  });
  return null;
}
