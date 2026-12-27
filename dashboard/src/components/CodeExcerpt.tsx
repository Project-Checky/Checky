import { lineRange, shortCommit } from "@/lib/format";
import { cn } from "@/lib/utils";

interface CodeExcerptProps {
  path: string;
  /** Number of the first line of text. */
  start: number;
  end?: number | null;
  text: string;
  language?: string | null;
  commit?: string | null;
  /** Link to the same lines on GitHub. */
  url?: string | null;
  /** Lines shown before the excerpt is cut. */
  maxLines?: number;
  /** Line numbers to mark, for example the line a finding names inside a larger excerpt. */
  highlight?: readonly number[];
  className?: string;
}

/** Code with line numbers, the file path and a link to GitHub. */
export function CodeExcerpt({ path, start, end, text, language, commit, url, maxLines, highlight, className }: CodeExcerptProps) {
  const lines = text.replace(/\n$/, "").split("\n");
  const shown = maxLines ? lines.slice(0, maxLines) : lines;
  const hidden = lines.length - shown.length;
  const last = end ?? start + lines.length - 1;
  const width = String(start + shown.length - 1).length;
  const marked = new Set(highlight);

  return (
    <figure className={cn("m-0 min-w-0 overflow-hidden rounded-lg bg-code-bg text-code-fg", className)}>
      <figcaption className="flex flex-wrap items-baseline gap-x-3 gap-y-1 border-b border-code-rule px-3.5 py-2 font-mono text-xs">
        <span className="min-w-0 truncate text-code-fg" title={path}>
          {path}
        </span>
        <span className="whitespace-nowrap text-code-faint">{lineRange(start, last)}</span>
        {language ? <span className="whitespace-nowrap text-code-faint">{language}</span> : null}
        {commit ? <span className="whitespace-nowrap text-code-faint">@{shortCommit(commit)}</span> : null}
        {url ? (
          <a className="ml-auto font-sans whitespace-nowrap text-code-link link-line" href={url} target="_blank" rel="noreferrer">
            Open on GitHub
          </a>
        ) : null}
      </figcaption>
      <pre className="m-0 overflow-x-auto py-2.5 font-mono text-xs leading-[1.6] [tab-size:4]">
        <code className="text-[length:inherit]">
          {shown.map((line, index) => {
            const number = start + index;
            const isMarked = marked.has(number);
            return (
              <span
                key={index}
                className={cn("block border-l-2 border-transparent pr-4", isMarked && "border-code-mark bg-code-mark-bg")}
              >
                <span
                  className={cn("mr-4 inline-block box-content pl-3 text-right text-code-faint select-none", isMarked && "text-code-mark")}
                  style={{ width: `${width}ch` }}
                  aria-hidden="true"
                >
                  {number}
                </span>
                <span className="whitespace-pre">{line.length > 0 ? line : " "}</span>
                {"\n"}
              </span>
            );
          })}
        </code>
      </pre>
      {hidden > 0 ? (
        <p className="border-t border-code-rule px-3.5 py-2 text-xs text-code-faint">
          {hidden} more {hidden === 1 ? "line" : "lines"} in this excerpt.
        </p>
      ) : null}
    </figure>
  );
}
