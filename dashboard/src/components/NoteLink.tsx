import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

import { AppLink } from "./AppLink";

interface NoteLinkProps {
  repo: string;
  id: string;
  /** Link text. Without it the note id is shown. */
  children?: ReactNode;
  className?: string;
  title?: string;
}

export function noteHref(repo: string, id: string): string {
  return `/${encodeURIComponent(repo)}/notes/${encodeURIComponent(id)}`;
}

/** Every mention of a note links to its trace page through this component. */
export function NoteLink({ repo, id, children, className, title }: NoteLinkProps) {
  return (
    <AppLink
      href={noteHref(repo, id)}
      className={cn(
        "link-line hover:text-primary-hover",
        children ? null : "font-mono text-xs whitespace-nowrap",
        className,
      )}
      title={title ?? `Open note ${id} with its trace`}
    >
      {children ?? id}
    </AppLink>
  );
}
