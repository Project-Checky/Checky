import { DataTable, type Column } from "@/components/DataTable";
import { Fold } from "@/components/Fold";
import { NoteLink } from "@/components/NoteLink";
import { Card } from "@/components/ui/card";
import { moduleEndpoints, surfaceNoteOf, type Endpoint } from "@/lib/apiModules";
import { getAttachment, getNotes } from "@/lib/board";
import { formatInt } from "@/lib/format";
import { fileUrl } from "@/lib/graph";

interface ModuleEndpointsProps {
  repo: string;
  module: string;
  /** Frame and commit of the snapshot the page shows. */
  frame?: string;
  commit: string;
  /** Label of that snapshot, as the neighbours on the page name it. */
  label?: string;
  github?: string;
}

const MONO_LINK = "font-mono text-xs [overflow-wrap:anywhere] link-line";
const baseName = (path: string): string => path.split("/").at(-1) ?? path;

/** The HTTP endpoints of one module at the chosen snapshot, from the attachment of its api.surface note. Nothing without endpoints. */
export async function ModuleEndpoints({ repo, module, frame, commit, label, github }: ModuleEndpointsProps) {
  const note = surfaceNoteOf(await getNotes(repo, "api.surface"), frame, commit);
  if (!note?.has_attachment) return null;
  const endpoints = moduleEndpoints(await getAttachment(repo, note.id), module);
  if (endpoints.length === 0) return null;
  const at = commit || (typeof note.payload.commit === "string" ? note.payload.commit : "");

  const columns: Column<Endpoint>[] = [
    { id: "method", header: "Method", nowrap: true, cell: (row) => <b className="font-mono text-xs font-semibold">{row.method || "?"}</b> },
    { id: "path", header: "Path", cell: (row) => <span className="font-mono text-xs [overflow-wrap:anywhere]">{row.path}</span> },
    { id: "handler", header: "Handler", cell: (row) => <span className="font-mono text-xs [overflow-wrap:anywhere]">{row.handler || "unknown"}</span> },
    {
      id: "code",
      header: "Code",
      cell: (row) => {
        const url = fileUrl(github, at, row.file, row.line);
        const text = row.file ? `${baseName(row.file)}${row.line > 0 ? `:${row.line}` : ""}` : "";
        if (!text) return <span className="text-faint">unknown</span>;
        return url ? (
          <a href={url} target="_blank" rel="noreferrer" className={MONO_LINK} title={row.file}>
            {text}
          </a>
        ) : (
          <span className="font-mono text-xs [overflow-wrap:anywhere]" title={row.file}>
            {text}
          </span>
        );
      },
    },
  ];

  return (
    <Fold summary="Endpoints" count={formatInt(endpoints.length)} className="col-span-12" contentClassName="mt-2">
      <Card data-checky-box="" data-checky-title={`Endpoints of ${module}`} data-checky-sources={note.id} className="min-w-0 gap-0 py-0">
        <DataTable
          columns={columns}
          rows={endpoints}
          rowKey={(row, index) => `${row.method} ${row.path} ${index}`}
          caption={`${formatInt(endpoints.length)} HTTP ${endpoints.length === 1 ? "endpoint" : "endpoints"} of ${module} at ${label ?? "this snapshot"}, found in the code`}
        />
        <p className="border-t border-border px-5 py-3 text-xs text-faint">
          Source:{" "}
          <NoteLink repo={repo} id={note.id}>
            {note.summary || note.id}
          </NoteLink>
        </p>
      </Card>
    </Fold>
  );
}
