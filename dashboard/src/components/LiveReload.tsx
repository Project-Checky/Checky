"use client";

import { useRouter } from "next/navigation";
import { useEffect, useRef } from "react";
import { BASE_PATH } from "@/lib/demo";

const EVERY_MS = 30_000;

/** Asks when the export was written and loads the page data again when that changed. Renders nothing. */
export function LiveReload({ repo, stamp }: { repo: string; stamp: string | null }) {
  const router = useRouter();
  const seen = useRef(stamp);

  useEffect(() => {
    seen.current = stamp;
  }, [stamp]);

  useEffect(() => {
    const timer = setInterval(async () => {
      if (document.hidden) return;
      try {
        const reply = await fetch(`${BASE_PATH}/api/${encodeURIComponent(repo)}/stamp`, { cache: "no-store" });
        if (!reply.ok) return;
        const { generated_at } = (await reply.json()) as { generated_at: string | null };
        if (generated_at && generated_at !== seen.current) {
          seen.current = generated_at;
          router.refresh();
        }
      } catch {
        // no connection: the next round asks again
      }
    }, EVERY_MS);
    return () => clearInterval(timer);
  }, [repo, router]);

  return null;
}
