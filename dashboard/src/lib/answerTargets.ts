import "server-only";

import { citedIds } from "./askRun";
import { getNoteIndex, getNotes } from "./board";
import { getFindingIndex } from "./findings";
import { getModuleGraph } from "./graph";
import { findingHref, moduleHref } from "./links";
import { recList, str, strList, type Dict } from "./payload";
import type { Note } from "./types";

// "Take me there" in Checky's chat: the places of the dashboard an answer's view names. Built from the
// ids and kinds the view cites, never from its text, and only for places whose page exists.

/** A page of the dashboard an answer names. Plain data, so it can sit in the chat's session storage. */
export interface AnswerTarget {
  /** What the chip names: the module, or the title of the finding or decision. */
  label: string;
  /** The page, without the persona: the browser adds it. */
  href: string;
  /** Title of the box Checky lights on arrival. Without it he lights the main box of the page. */
  box?: string;
}

/** Chips under one reply: more would bury the answer. */
export const MAX_TARGETS = 3;

/** The blocks of a view in reading order, with the blocks of a Stack or a tab in their place. */
function flat(blocks: unknown, depth = 0): Dict[] {
  if (depth > 5) return [];
  return recList(blocks).flatMap((block) => {
    if (block.component === "Stack") return flat(block.blocks, depth + 1);
    if (block.component === "Tabs") return recList(block.tabs).flatMap((tab) => flat(tab.blocks, depth + 1));
    return [block];
  });
}

/**
 * Up to MAX_TARGETS places the answer's view names, in its reading order: a module of a GraphFocus or a
 * ModuleMap, a cited finding, a cited decision, the modules of other cited notes. Only notes of the
 * export count: a page cannot open a note that only this server process knows.
 */
export async function answerTargets(repo: string, answer: Note): Promise<AnswerTarget[]> {
  try {
    const [index, findings, decisions, graph] = await Promise.all([getNoteIndex(repo), getFindingIndex(repo), getNotes(repo, "adr"), getModuleGraph(repo)]);
    // The decision page shows the decisions of getNotes(repo, "adr") (loadDecisions), so those are the ones it opens.
    const decided = new Set(decisions.map((note) => note.id));
    const targets: AnswerTarget[] = [];
    const add = (target: AnswerTarget | null) => {
      if (!target?.label || targets.length >= MAX_TARGETS || targets.some((known) => known.href === target.href)) return;
      targets.push(target);
    };
    const moduleTarget = (name: string): AnswerTarget | null => (graph?.byName.has(name) ? { label: name, href: moduleHref(repo, name) } : null);

    for (const block of flat(answer.payload.blocks)) {
      if (targets.length >= MAX_TARGETS) break;
      if (block.component === "GraphFocus") add(moduleTarget(str(block.module)));
      if (block.component === "ModuleMap") for (const name of strList(block.highlight)) add(moduleTarget(name));
      for (const id of citedIds([block])) {
        const finding = findings.byId.get(id);
        if (finding) {
          add({ label: finding.title.trim(), href: findingHref(repo, finding.id) });
          continue;
        }
        const note = index.get(id);
        if (!note) continue;
        if (decided.has(id)) {
          // The page of one decision (decisionHref in components/DecisionRow.tsx); its first panel is a box by the title of the decision.
          const title = str(note.payload.title, note.summary).trim();
          add({ label: title, href: `/${encodeURIComponent(repo)}/adrs/${encodeURIComponent(id)}`, box: title });
          continue;
        }
        for (const subject of note.subject) if (subject.type === "module") add(moduleTarget(subject.ref));
      }
    }
    return targets;
  } catch (error) {
    // The chips are extra: a failure here must not cost the answer itself.
    console.error(`[answer targets] ${String(error)}`);
    return [];
  }
}
