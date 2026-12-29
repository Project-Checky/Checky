// The line a model writes about a box of this page (docs/adr/0305): the box as the model gets it, and its
// line with a wait limit. The tour and the walk ask for the short line; a drop and the notice ask for the
// deeper answer with the sources of the box (docs/adr/0324).

import { describeBox } from "@/lib/checkyBoxes";
import { viewOf } from "@/lib/checkyGuide";
import { answerWithin, explainWithin, knownAnswer, knownLine, type BoxAnswer, type DeepAsk, type ExplainBox } from "@/lib/checkyExplainClient";
import { boxSources } from "@/lib/checkySources";
import { currentPath } from "@/lib/demo";
import { PERSONA_PARAM, parsePersona } from "@/lib/persona";

export interface BoxAsk {
  /** The line when this tab has it already: he says it at once. */
  ready: string | null;
  /** The line, or null when none came within WAIT_MS or it failed: then he says the line of the box. */
  line: Promise<string | null>;
}

/**
 * The box as the model gets it: the title, the box context of describeBox with every chart summary whole,
 * and the page. Read anew every time: a period switch or a tab in the box changes its text, and the line
 * of the old text would be wrong.
 */
function boxOf(element: HTMLElement, page: string): ExplainBox {
  const { title, context, charts } = describeBox(element);
  // The context shortens the second chart on; the model gets each summary whole.
  const missing = charts.filter((summary) => !context.includes(summary)).map((summary) => `Chart: ${summary}`);
  return { title, text: [context, ...missing].join("\n"), page };
}

/**
 * Asks for the line of a box of this page, with the repository, the page and the role of the address.
 * null for a box without a title or a page outside a repository: he says the line of the box.
 */
export function askLine(element: HTMLElement): BoxAsk | null {
  const { repo, view } = viewOf(currentPath());
  if (repo === null) return null;
  const persona = parsePersona(new URLSearchParams(window.location.search).get(PERSONA_PARAM));
  const box = boxOf(element, view);
  if (!box.title) return null;
  return { ready: knownLine(repo, box, persona), line: explainWithin(repo, box, persona) };
}

export interface DeepBoxAsk {
  /** The answer when this tab has it already. */
  ready: BoxAnswer | null;
  /** The answer, or null when none came within DEEP_WAIT_MS: then he says the line of the box. */
  answer: Promise<BoxAnswer | null>;
}

/**
 * Asks for the deeper answer about a box he was dropped on ("drop") or noticed by himself ("notice", with
 * the sentence he said already): what it is about and what stands behind it, from the sources the box and
 * the page name (docs/adr/0324). null for a box without a title or a page outside a repository.
 */
export function askDeep(element: HTMLElement, mode: DeepAsk["mode"], said?: string): DeepBoxAsk | null {
  const { repo, view } = viewOf(currentPath());
  if (repo === null) return null;
  const persona = parsePersona(new URLSearchParams(window.location.search).get(PERSONA_PARAM));
  const box = boxOf(element, view);
  if (!box.title) return null;
  const ask: DeepAsk = { mode, sources: boxSources(element, currentPath()), said: mode === "notice" ? said : undefined };
  return { ready: knownAnswer(repo, box, persona, ask), answer: answerWithin(repo, box, persona, ask) };
}
