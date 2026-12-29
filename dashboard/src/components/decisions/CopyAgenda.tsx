"use client";

import { CheckIcon, CopyIcon } from "lucide-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";
import { agendaText, type AgendaPoint } from "@/lib/agenda";
import { BASE_PATH } from "@/lib/demo";

async function copy(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    // No clipboard API (an address without https): the old way, through a selected field.
    const field = document.createElement("textarea");
    field.value = text;
    field.setAttribute("readonly", "");
    field.style.position = "fixed";
    field.style.opacity = "0";
    document.body.appendChild(field);
    field.select();
    const done = document.execCommand("copy");
    field.remove();
    return done;
  }
}

/** Copies the agenda as plain text, with the address of every point, for a message or a meeting note. */
export function CopyAgenda({ heading, points }: { heading: string; points: readonly AgendaPoint[] }) {
  const [copied, setCopied] = useState(false);
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      onClick={async () => {
        if (!(await copy(agendaText(heading, points, window.location.origin + BASE_PATH)))) return;
        setCopied(true);
        window.setTimeout(() => setCopied(false), 2000);
      }}
    >
      {copied ? <CheckIcon data-icon="inline-start" aria-hidden="true" /> : <CopyIcon data-icon="inline-start" aria-hidden="true" />}
      <span aria-live="polite">{copied ? "Copied" : "Copy agenda"}</span>
    </Button>
  );
}
