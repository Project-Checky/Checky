import "server-only";

import { detectorNames, type DetectorNames } from "./detectors";
import { detectorCap, getManifest, getNoteIndex } from "./board";
import { pickSnapshot } from "./snapshots";
import type { Manifest, Note, Snapshot } from "./types";

// A finding as the views show it: the ranked note joined with its candidate (the measurement),
// its triage (decision model) and its judgment (LLM). The join runs once per export.

export const FACTORS = ["severity", "reach", "activity", "confidence"] as const;
export type Factor = (typeof FACTORS)[number];

/** Findings up to this rank count as "fix first". */
export const FIX_FIRST = 10;

export interface FindingLocation {
  path: string;
  start: number;
  end: number;
  role: string;
}

export interface Finding {
  /** Id for links: the ranked note, or the candidate when the finding has no rank. */
  id: string;
  frame: string;
  ranked: Note | null;
  candidate: Note | null;
  /**
   * The candidate when the export holds it without payload (a finding of an earlier snapshot below the
   * exported ranks). Measures, places and code are then on the board only, and `candidate` is null.
   */
  detailOmitted: Note | null;
  /** finding.triage: the pre-sorting of the decision model. */
  triage: Note | null;
  /** The judgment of the LLM that passed the write gate. */
  judgment: Note | null;
  /** A judgment note with the status "rejected", when no accepted one exists. */
  rejectedJudgment: Note | null;
  title: string;
  detector: string;
  /** What a plugin calls findings like this one. null for a detector of Checky. */
  names: DetectorNames | null;
  category: string;
  rank: number | null;
  score: number | null;
  factors: Partial<Record<Factor, number>>;
  /** Factors that could not be computed and fell back to the default value. */
  missing: string[];
  modules: string[];
  files: string[];
  measures: Record<string, unknown>;
  /** Selectors into the dependency graph, for example "exam->lecture". */
  selectors: string[];
  locations: FindingLocation[];
  /** The candidate only says that a source is missing. It is no statement about the code. */
  notAnalysed: boolean;
  /** Names the same finding in every snapshot: the detector and the sorted subjects. Empty when the export has none. */
  key: string;
  /** Label of the earlier snapshot of the comparison, when the key did not exist there. Empty otherwise. */
  newSince: string;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

const text = (value: unknown): string => (typeof value === "string" ? value : "");
const strings = (value: unknown): string[] => (Array.isArray(value) ? value.filter((item): item is string => typeof item === "string") : []);
const live = (note: Note): boolean => note.status !== "rejected" && note.status !== "superseded";

function toFinding(ranked: Note | null, candidate: Note | null): Finding {
  const r = ranked?.payload ?? {};
  const c = candidate?.payload ?? {};
  const anchor = (ranked ?? candidate)!;
  const factors: Partial<Record<Factor, number>> = {};
  if (isRecord(r.factors)) {
    for (const factor of FACTORS) {
      const value = r.factors[factor];
      if (typeof value === "number" && Number.isFinite(value)) factors[factor] = value;
    }
  }
  const subjectModules = anchor.subject.filter((subject) => subject.type === "module").map((subject) => subject.ref);
  const subjectFiles = anchor.subject.filter((subject) => subject.type === "file").map((subject) => subject.ref);
  const modules = strings(c.modules);
  const files = strings(c.files);

  return {
    id: anchor.id,
    frame: anchor.frame,
    ranked,
    candidate,
    detailOmitted: null,
    triage: null,
    judgment: null,
    rejectedJudgment: null,
    title: text(r.title) || text(c.title) || anchor.summary,
    detector: text(r.detector) || text(c.detector),
    names: detectorNames(r.detector_names) ?? detectorNames(c.detector_names),
    category: text(r.category) || text(c.category),
    rank: typeof r.rank === "number" ? r.rank : null,
    score: typeof r.score === "number" ? r.score : null,
    factors,
    missing: strings(r.missing),
    modules: modules.length > 0 ? modules : subjectModules,
    files: files.length > 0 ? files : subjectFiles,
    measures: isRecord(c.measures) ? c.measures : {},
    selectors: strings(c.graph_selectors),
    locations: (Array.isArray(c.locations) ? c.locations : []).filter(isRecord).map((location) => ({
      path: text(location.path),
      start: typeof location.start === "number" ? location.start : 0,
      end: typeof location.end === "number" ? location.end : typeof location.start === "number" ? location.start : 0,
      role: text(location.role),
    })),
    notAnalysed: (r.analysis_status ?? c.analysis_status) === "not_analysed",
    key: text(r.finding_key) || candidate?.finding_key || ranked?.finding_key || "",
    newSince: text(r.new_since),
  };
}

export interface FindingIndex {
  /** Every finding, by the id of its ranked note and by the id of its candidate. */
  byId: Map<string, Finding>;
  all: Finding[];
}

const indexCache = new WeakMap<Map<string, Note>, FindingIndex>();

function byRank(a: Finding, b: Finding): number {
  return (a.rank ?? Number.POSITIVE_INFINITY) - (b.rank ?? Number.POSITIVE_INFINITY) || a.title.localeCompare(b.title) || a.id.localeCompare(b.id);
}

export async function getFindingIndex(repo: string): Promise<FindingIndex> {
  const notes = await getNoteIndex(repo);
  const hit = indexCache.get(notes);
  if (hit) return hit;

  const byId = new Map<string, Finding>();
  const all: Finding[] = [];
  const candidates: Note[] = [];
  const side: Note[] = [];
  // The index also holds replaced notes and envelopes without payload, for a trace. A finding is
  // joined from current notes only, or a finding that was ranked again would count once per rank.
  const usable = (note: Note): boolean => note.current && !note.payload_omitted;
  for (const note of notes.values()) {
    if (!usable(note)) continue;
    if (note.kind === "finding.ranked" && live(note)) {
      const candidateId = text(note.payload.finding);
      const candidate = notes.get(candidateId);
      const isCandidate = candidate !== undefined && candidate.kind === "finding.candidate";
      const finding = toFinding(note, isCandidate && usable(candidate) ? candidate : null);
      if (isCandidate && candidate.payload_omitted) finding.detailOmitted = candidate;
      all.push(finding);
      byId.set(note.id, finding);
      // a link, a triage or a judgment may name the candidate, also when the export holds it without detail
      const named = finding.candidate ?? finding.detailOmitted;
      if (named) byId.set(named.id, finding);
    } else if (note.kind === "finding.candidate" && live(note)) {
      candidates.push(note);
    } else if (note.kind === "judgment" || note.kind === "finding.triage") {
      side.push(note);
    }
  }
  // A candidate without a ranked note is still a finding. It has no place in the order.
  for (const candidate of candidates) {
    if (byId.has(candidate.id)) continue;
    const finding = toFinding(null, candidate);
    all.push(finding);
    byId.set(candidate.id, finding);
  }
  // payload.finding of a judgment or a triage is the id of the ranked note or of the candidate.
  for (const note of side.sort((a, b) => a.id.localeCompare(b.id))) {
    const finding = byId.get(text(note.payload.finding));
    if (!finding) continue;
    if (note.kind === "finding.triage") {
      if (live(note) && !finding.triage) finding.triage = note;
    } else if (note.status === "rejected") {
      if (!finding.rejectedJudgment) finding.rejectedJudgment = note;
    } else if (live(note) && !finding.judgment) {
      finding.judgment = note;
    }
  }
  all.sort((a, b) => a.frame.localeCompare(b.frame) || byRank(a, b));

  const index = { byId, all };
  indexCache.set(notes, index);
  return index;
}

export interface SnapshotFindings {
  snapshot: Snapshot | null;
  /** Analysed findings with a rank, rank 1 first. */
  ranked: Finding[];
  /** Findings that only say a source is missing. */
  notAnalysed: Finding[];
  /** Analysed candidates without a ranked note. */
  unranked: Finding[];
}

/** The findings of a snapshot or its label. Default: the newest snapshot. */
export async function getFindings(repo: string, snapshotRef?: Snapshot | string | null): Promise<SnapshotFindings> {
  const [snapshot, index] = await Promise.all([
    snapshotRef && typeof snapshotRef === "object" ? snapshotRef : getManifest(repo).then((manifest) => pickSnapshot(manifest, snapshotRef)),
    getFindingIndex(repo),
  ]);
  const inFrame = snapshot ? index.all.filter((finding) => finding.frame === snapshot.frame) : index.all;
  return {
    snapshot,
    ranked: inFrame.filter((finding) => !finding.notAnalysed && finding.rank !== null).sort(byRank),
    notAnalysed: inFrame.filter((finding) => finding.notAnalysed).sort(byRank),
    unranked: inFrame.filter((finding) => !finding.notAnalysed && finding.rank === null).sort(byRank),
  };
}

export function findingsAnalysed(manifest: Manifest | null, snapshot: Snapshot | null): boolean {
  if (!manifest || !snapshot) return false;
  return manifest.runs.some((run) => run.current && run.status === "done" && !run.error && !run.rejected
    && run.thinker.startsWith("detector.")
    && (run.frame_key ? run.frame_key === snapshot.frame : run.frame === snapshot.label));
}

/** True when the thinker has a finished run at the snapshot that refused none of its notes. */
function thinkerRan(manifest: Manifest, snapshot: Snapshot, thinker: string): boolean {
  return thinker !== "" && manifest.runs.some((run) => run.current && run.status === "done" && !run.error && !run.rejected
    && run.thinker === thinker && (run.frame_key ? run.frame_key === snapshot.frame : run.frame === snapshot.label));
}

/** The thinker that wrote the candidate of a finding. Empty when the export does not say. */
const writerOf = (finding: Finding): string => (finding.candidate ?? finding.detailOmitted)?.thinker ?? "";

/**
 * Every key a snapshot has, also of findings without a rank, and the detectors that cannot say that a finding
 * is absent: they only say "not analysed", or they wrote as many findings as the cap allows, so a weaker one
 * may have been dropped. Without a stated cap no detector counts as complete.
 */
/**
 * What one cap covers: a detector, and for detector.rules one rule, because it writes at most the cap per rule
 * (docs/adr/0246). A finding without its detail counts for the detector as a whole.
 */
function capGroup(finding: Finding): string {
  // the finding key of detector.rules is "rule_violation:<rule id>|<source>|<target>", also when the export left
  // the payload of the candidate out
  if (finding.detector === "rule_violation" && finding.key.startsWith("rule_violation:")) {
    return `rule_violation:${finding.key.slice("rule_violation:".length).split("|")[0] ?? ""}`;
  }
  return finding.detector;
}

function keysOf(findings: SnapshotFindings, manifest: Manifest): { keys: Set<string>; unchecked: Set<string> } {
  const all = [...findings.ranked, ...findings.unranked, ...findings.notAnalysed];
  const unchecked = new Set(findings.notAnalysed.map((finding) => finding.detector));
  const written = new Map<string, number>();
  for (const finding of all) written.set(capGroup(finding), (written.get(capGroup(finding)) ?? 0) + 1);
  for (const [group, count] of written) {
    const detector = group.split(":")[0] ?? group;
    const cap = findings.snapshot ? detectorCap(manifest, findings.snapshot.frame, detector) : manifest.detector_cap;
    if (cap === null || count >= cap) unchecked.add(group);
  }
  return { keys: new Set(all.map((finding) => finding.key).filter((key) => key.length > 0)), unchecked };
}

function hasAnalysis(manifest: Manifest, findings: SnapshotFindings): boolean {
  return findings.ranked.length > 0 || findings.unranked.length > 0 || findingsAnalysed(manifest, findings.snapshot);
}

export interface SnapshotComparison {
  /** The earlier snapshot of the key pair that ends at this snapshot. */
  earlier: Snapshot;
  /** Ranked findings marked new since the earlier snapshot. */
  fresh: Finding[];
  /** Ranked findings of the earlier snapshot whose key this snapshot no longer has, in their order there. */
  gone: Finding[];
}

/**
 * What changed in the findings against the earlier snapshot of the comparison that ends here.
 * This is the comparison rank.score uses for "new_since": the key pair of the manifest whose end is this
 * snapshot, for example t0..head. null when no such pair exists.
 */
export async function compareFindings(repo: string, snapshotLabel?: string | null): Promise<SnapshotComparison | null> {
  const [manifest, here] = await Promise.all([getManifest(repo), getFindings(repo, snapshotLabel)]);
  const snapshot = here.snapshot;
  if (!manifest || !snapshot || !hasAnalysis(manifest, here)) return null;
  const pair = manifest.pairs.find((entry) => entry.to === snapshot.commit);
  const earlier = pair ? manifest.snapshots.find((entry) => entry.commit === pair.from) : undefined;
  if (!earlier) return null;
  const before = await getFindings(repo, earlier.label);
  if (!hasAnalysis(manifest, before)) return null;
  const now = keysOf(here, manifest);
  return {
    earlier,
    // the mark of the ranking: it is set only when the earlier snapshot was checked for the finding
    fresh: here.ranked.filter((finding) => finding.newSince === earlier.label),
    // gone only when this snapshot was checked for it in full: the thinker that wrote the finding has a finished
    // run here without a refused note, and its detector neither says "not analysed" here nor is at its cap.
    // A key also counts as present without a rank.
    gone: before.ranked.filter((finding) => finding.key.length > 0 && !now.keys.has(finding.key)
      && thinkerRan(manifest, snapshot, writerOf(finding)) && !now.unchecked.has(finding.detector) && !now.unchecked.has(capGroup(finding))),
  };
}

/** One finding by the id of its ranked note or of its candidate. */
export async function getFinding(repo: string, id: string): Promise<Finding | null> {
  return (await getFindingIndex(repo)).byId.get(id) ?? null;
}

/** Findings by note ids, in the given order. Unknown ids and repeated findings are skipped. */
export async function getFindingsById(repo: string, ids: readonly string[]): Promise<Finding[]> {
  const index = await getFindingIndex(repo);
  const seen = new Set<Finding>();
  const result: Finding[] = [];
  for (const id of ids) {
    const finding = index.byId.get(id);
    if (finding && !seen.has(finding)) {
      seen.add(finding);
      result.push(finding);
    }
  }
  return result;
}

export type Tone = "red" | "warn" | "muted";

export interface ModuleFindings {
  count: number;
  /** Best rank among the analysed findings of the module. null: only not analysed ones. */
  bestRank: number | null;
  tone: Tone;
}

/**
 * Findings per module. The tone follows the worst finding: red for a fix-first finding,
 * orange for any other ranked finding, grey when the module only has findings that were not analysed.
 */
export function findingsPerModule(findings: SnapshotFindings): Map<string, ModuleFindings> {
  const result = new Map<string, ModuleFindings>();
  for (const finding of [...findings.ranked, ...findings.unranked, ...findings.notAnalysed]) {
    for (const name of finding.modules) {
      const entry = result.get(name) ?? { count: 0, bestRank: null, tone: "muted" as Tone };
      entry.count += 1;
      if (!finding.notAnalysed) {
        const rank = finding.rank ?? Number.POSITIVE_INFINITY;
        if (entry.bestRank === null || rank < entry.bestRank) entry.bestRank = rank;
      }
      result.set(name, entry);
    }
  }
  for (const entry of result.values()) {
    entry.tone = entry.bestRank === null ? "muted" : entry.bestRank <= FIX_FIRST ? "red" : "warn";
    if (entry.bestRank === Number.POSITIVE_INFINITY) entry.bestRank = null;
  }
  return result;
}
