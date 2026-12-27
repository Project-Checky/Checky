import { getNotes } from "@/lib/board";
import { getFindings } from "@/lib/findings";

/** What a view shows, for a view whose data has no short count. */
const ABOUT: Record<string, string> = {
  briefing: "What changed, what is wrong and what to look at first",
  insights: "Where the changes landed and which files need care",
  drift: "What differs between two snapshots",
  map: "Which module depends on which",
  bonus: "Changes and code structure before and after the cutoff date",
  runs: "What each thinker did and what it cost",
  team: "How the team reviews and talks in pull requests",
};

/** One line per view of the start page, by nav id. A line states a count of the export where a small file has it. */
export async function viewFacts(repo: string): Promise<Record<string, string>> {
  const [findings, decisions] = await Promise.all([getFindings(repo), getNotes(repo, "adr")]);
  const facts = { ...ABOUT };
  const ranked = findings.ranked.length;
  if (ranked > 0) {
    const top = findings.ranked.filter((finding) => finding.score !== null && Math.round(finding.score * 100) >= 50).length;
    facts.findings = `${ranked.toLocaleString("en-US")} ranked by score${top > 0 ? `, ${top} of them very high` : ""}`;
  }
  const standing = decisions.filter((note) => note.status !== "rejected" && note.status !== "superseded").length;
  if (standing > 0) facts.adrs = `${standing.toLocaleString("en-US")} recorded by the team or drafted from the history`;
  return facts;
}
