"use client";

import { useEffect, useState } from "react";

import type { QuestionEntry, QuestionList } from "@/lib/checkyTypes";
import { BASE_PATH } from "@/lib/demo";
import { cn } from "@/lib/utils";

interface DeskHistoryProps {
  repo: string;
  /** The answer on the board: its question is marked. */
  active: string | null;
  onOpen: (answerId: string, text: string) => void;
}

type Loaded = { state: "loading" } | { state: "failed"; error: string } | { state: "done"; list: Extract<QuestionList, { ok: true }> };

/** Why a question has nothing to open. */
function missing(entry: QuestionEntry): string {
  return entry.failed ? "The last try failed. It is asked again when its notes change." : "No answer in the export yet.";
}

function Entry({ entry, active, onOpen }: { entry: QuestionEntry; active: boolean; onOpen: DeskHistoryProps["onOpen"] }) {
  const meta = [entry.persona, entry.implicit ? "implicit" : "", entry.fromRepoFile ? "from the repo file" : entry.when].filter(Boolean).join(" · ");
  const body = (
    <>
      <span className="checky-history__text">{entry.text}</span>
      <span className="checky-history__meta">{meta}</span>
      <span className="checky-history__answer">{entry.answerId ? entry.title : missing(entry)}</span>
    </>
  );
  if (!entry.answerId) {
    return (
      <li className="checky-history__item" data-missing="">
        <div className="checky-history__entry">{body}</div>
      </li>
    );
  }
  const answerId = entry.answerId;
  return (
    <li className="checky-history__item">
      <button type="button" className={cn("checky-history__entry")} aria-current={active ? "true" : undefined} onClick={() => onOpen(answerId, entry.text)}>
        {body}
      </button>
    </li>
  );
}

function Section({ title, hint, entries, active, onOpen }: { title: string; hint: string; entries: readonly QuestionEntry[]; active: string | null; onOpen: DeskHistoryProps["onOpen"] }) {
  return (
    <section className="checky-history__section" aria-label={title}>
      <h3 className="checky-history__heading">
        {title} <span>{hint}</span>
      </h3>
      <ul className="checky-history__list">
        {entries.map((entry) => (
          <Entry key={entry.id} entry={entry} active={entry.answerId !== null && entry.answerId === active} onOpen={onOpen} />
        ))}
      </ul>
    </section>
  );
}

/**
 * The history in the chat column of his desk (docs/adr/0320): the saved questions and the viewer's own,
 * from GET /api/<repo>/questions. An entry puts its answer on the board. Read anew at every opening, so
 * a question asked a moment ago is in it.
 */
export function DeskHistory({ repo, active, onOpen }: DeskHistoryProps) {
  const [loaded, setLoaded] = useState<Loaded>({ state: "loading" });

  useEffect(() => {
    let wanted = true;
    fetch(`${BASE_PATH}/api/${encodeURIComponent(repo)}/questions`, { cache: "no-store" })
      .then(async (response) => (await response.json()) as QuestionList)
      .then((list) => {
        if (!wanted) return;
        setLoaded(list.ok ? { state: "done", list } : { state: "failed", error: list.error });
      })
      .catch(() => {
        if (wanted) setLoaded({ state: "failed", error: "I can't reach the server. Try again in a moment." });
      });
    return () => {
      wanted = false;
    };
  }, [repo]);

  if (loaded.state === "loading") {
    return (
      <div className="checky-history" role="status">
        <span className="sr-only">Loading the questions.</span>
        {[0, 1, 2].map((row) => (
          <div key={row} className="checky-history__bone" />
        ))}
      </div>
    );
  }
  if (loaded.state === "failed") {
    return (
      <div className="checky-history">
        <p className="checky-history__note text-destructive">{loaded.error}</p>
      </div>
    );
  }
  const { saved, asked } = loaded.list;
  if (saved.length === 0 && asked.length === 0) {
    return (
      <div className="checky-history">
        <p className="checky-history__note">No question yet. Ask me one in the chat: it is listed here with its answer.</p>
      </div>
    );
  }
  return (
    <div className="checky-history">
      {saved.length > 0 ? <Section title="Saved questions" hint="answered again on every run" entries={saved} active={active} onOpen={onOpen} /> : null}
      {asked.length > 0 ? <Section title="Earlier questions" hint="newest first" entries={asked} active={active} onOpen={onOpen} /> : null}
    </div>
  );
}
