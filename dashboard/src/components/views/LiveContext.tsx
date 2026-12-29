"use client";

import { useRouter } from "next/navigation";
import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from "react";

import { BASE_PATH } from "@/lib/demo";
import { SILENT_AFTER_MS, parseLiveMessage, type LiveCommand, type LiveStatus } from "@/lib/liveStatus";
import { dotKey, type DotStatus } from "@/lib/pipeline";

export interface Live {
  /** The status file as the stream sent it last. null: no round was followed yet, or the stream is not open. */
  status: LiveStatus | null;
  /** The last command the page started. Admins only. */
  command: LiveCommand | null;
  /** A round runs and wrote a status within the last ten minutes. */
  running: boolean;
  /** A round said it runs, but wrote nothing for ten minutes: the process was stopped. */
  silent: boolean;
  /** The last round broke. */
  failed: boolean;
  /** How the runs of the round under way ended, by thinker and frame, as the events told it. */
  ended: ReadonlyMap<string, DotStatus>;
  /** The first line of the error of each run of the round that has one, by thinker and frame. */
  errors: ReadonlyMap<string, string>;
  /** The stream is connected. */
  connected: boolean;
  /** The time now, read every two seconds, so "x seconds ago" moves. */
  now: number;
}

const EMPTY: Live = {
  status: null,
  command: null,
  running: false,
  silent: false,
  failed: false,
  ended: new Map(),
  errors: new Map(),
  connected: false,
  now: 0,
};
const LiveContext = createContext<Live>(EMPTY);

export const useLive = (): Live => useContext(LiveContext);

/** The status of the rounds of one repository, shared by every part of the page that shows it. */
export function LiveProvider({ repo, children }: { repo: string; children: ReactNode }) {
  const router = useRouter();
  const [state, setState] = useState<{
    status: LiveStatus | null;
    command: LiveCommand | null;
    round: string;
    ended: Map<string, DotStatus>;
    errors: Map<string, string>;
    connected: boolean;
  }>({
    status: null,
    command: null,
    round: "",
    ended: new Map(),
    errors: new Map(),
    connected: false,
  });
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 2000);
    return () => clearInterval(timer);
  }, []);

  useEffect(() => {
    const stream = new EventSource(`${BASE_PATH}/api/${encodeURIComponent(repo)}/status`);
    stream.onopen = () => setState((before) => ({ ...before, connected: true }));
    // the browser connects again by itself after a break
    stream.onerror = () => setState((before) => ({ ...before, connected: false }));
    stream.onmessage = (event) => {
      const { status, command } = parseLiveMessage(String(event.data));
      setState((before) => {
        const round = status?.round_started_at ?? "";
        // the file keeps the last 30 runs of a round; the page keeps every run it saw since it opened
        const same = round === before.round;
        const ended = new Map(same ? before.ended : []);
        const errors = new Map(same ? before.errors : []);
        for (const item of status?.events ?? []) {
          const key = dotKey(item.thinker, item.frame_key);
          ended.set(key, item.status === "skipped" ? "waits" : item.status);
          if (item.error) errors.set(key, item.error);
          else errors.delete(key);
        }
        return { status, command, round, ended, errors, connected: true };
      });
    };
    return () => stream.close();
  }, [repo]);

  const { status } = state;
  const fresh = status !== null && now - Date.parse(status.updated_at) < SILENT_AFTER_MS;
  const running = status?.state === "running" && fresh;
  const silent = status?.state === "running" && !fresh;
  const failed = status?.state === "failed";

  // the export is written at the end of a round: load the page data again when a round ended
  const wasRunning = useRef(false);
  useEffect(() => {
    if (wasRunning.current && !running) {
      const timer = setTimeout(() => router.refresh(), 2500);
      wasRunning.current = false;
      return () => clearTimeout(timer);
    }
    wasRunning.current = running;
  }, [running, router]);

  return (
    <LiveContext
      value={{
        status,
        command: state.command,
        running,
        silent,
        failed,
        ended: state.ended,
        errors: state.errors,
        connected: state.connected,
        now,
      }}
    >
      {children}
    </LiveContext>
  );
}
