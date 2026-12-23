"use client";

import { TriangleAlert } from "lucide-react";
import { useRef, useState } from "react";

import { AppLink } from "@/components/AppLink";
import { RESULT_LINK } from "@/components/ResultCard";
import { formatInt } from "@/lib/format";
import { cn } from "@/lib/utils";

/** One cell of the matrix: what the row module takes from the column module. */
export interface MatrixCell {
  /** References from the row module to the column module. 0: none. */
  weight: number;
  /** The tint: 0 for no reference, 1 to 5 from few to many. */
  step: number;
  /** The dependency did not exist at the snapshot of the comparison. */
  isNew: boolean;
  /** A ranked finding names this dependency: the column module is less stable than the row module. */
  unstable: boolean;
  /** One sentence that names the pair and the number. Empty on the diagonal. */
  text: string;
  /** Where a marked cell leads: the finding, or the drift page. */
  href: string | null;
  linkLabel: string;
}

interface UsesMatrixGridProps {
  /** The modules, in the order of the rows and of the columns. */
  names: readonly string[];
  /** cells[row][column]. */
  cells: readonly (readonly MatrixCell[])[];
  /** The module the reader chose, or the empty string. Its row and column are named in bold. */
  chosen: string;
}

/** Five steps of the blue of the data marks. The darkest two carry light text. */
const TINT = ["", "bg-chart-1/10", "bg-chart-1/25", "bg-chart-1/45", "bg-chart-1/70", "bg-chart-1"];
/** From this step on a cell shows its number. */
const NUMBERED = 5;

/** A cell is a square. It is larger where the page has the room. */
const CELL = "size-[34px] min-w-[34px] rounded-sm p-0 xl:size-[42px] xl:min-w-[42px]";
const FRAME_NEW = "outline-2 outline-dashed outline-warning-strong";
const FRAME_UNSTABLE = "outline-2 outline-solid outline-destructive";

/**
 * The table of the matrix and the line that reads one cell out. Pointing at a cell, or tapping it, names
 * the pair and the number in the line below. A marked cell is a link: a mouse click follows it at once,
 * a finger names the cell with the first tap and follows the link with the second.
 */
export function UsesMatrixGrid({ names, cells, chosen }: UsesMatrixGridProps) {
  const [active, setActive] = useState<{ row: number; column: number } | null>(null);
  const activeKey = useRef("");
  // False only after the first tap of a finger on a cell: that tap reads the cell out instead of leaving the page.
  const follow = useRef(true);

  const enter = (row: number, column: number, pointer: string) => {
    const key = `${row}:${column}`;
    follow.current = pointer !== "touch" || activeKey.current === key;
    activeKey.current = key;
    setActive({ row, column });
  };

  const shown = active ? cells[active.row]?.[active.column] : undefined;
  const head = (index: number, axis: "row" | "column") =>
    cn("font-mono font-normal", names[index] === chosen || active?.[axis] === index ? "font-semibold text-foreground" : "text-muted-foreground");

  return (
    <div className="flex min-w-0 flex-col gap-2">
      {/* The matrix scrolls inside this box on a phone; the page does not. The module names of the rows stay in view. */}
      <div className="max-w-full overflow-x-auto overscroll-x-contain p-0.5">
        <table className="border-separate border-spacing-0.5 text-xs">
          <caption className="sr-only">References between modules. A row module uses a column module.</caption>
          <thead>
            <tr>
              <td className="sticky left-0 z-10 bg-card p-0 pr-2 pb-1.5 text-right align-bottom text-[11px] leading-tight text-faint">
                row uses
                <br />
                column
              </td>
              {names.map((name, column) => (
                <th key={name} scope="col" className="h-[112px] p-0 pb-1.5 align-bottom">
                  <span title={name} className={cn("inline-block max-h-[104px] rotate-180 truncate [writing-mode:vertical-rl]", head(column, "column"))}>
                    {name}
                  </span>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {names.map((rowName, row) => (
              <tr key={rowName}>
                <th scope="row" className="sticky left-0 z-10 bg-card p-0 pr-2 text-right">
                  <span title={rowName} className={cn("block max-w-[96px] truncate sm:max-w-[150px]", head(row, "row"))}>
                    {rowName}
                  </span>
                </th>
                {names.map((columnName, column) => {
                  const cell = cells[row]![column]!;
                  if (row === column) return <td key={columnName} className={cn(CELL, "bg-muted")} />;
                  const content = (
                    <>
                      {cell.step >= NUMBERED ? formatInt(cell.weight) : cell.unstable ? <TriangleAlert className={cn("size-3.5", cell.step >= 4 ? "text-card" : "text-destructive")} aria-hidden="true" /> : null}
                      {cell.isNew ? <span className="absolute top-[3px] right-[3px] size-1.5 rounded-full bg-warning-strong" aria-hidden="true" /> : null}
                    </>
                  );
                  return (
                    <td
                      key={columnName}
                      onPointerEnter={(event) => enter(row, column, event.pointerType)}
                      className={cn(
                        CELL,
                        "relative text-center align-middle text-[11px] leading-none font-semibold tabular-nums",
                        cell.step === 0 ? "shadow-[inset_0_0_0_1px_var(--border)]" : TINT[cell.step],
                        cell.step >= 4 ? "text-card" : "text-chart-1",
                        cell.unstable ? FRAME_UNSTABLE : cell.isNew ? FRAME_NEW : null,
                        active?.row === row && active.column === column && "z-[1] shadow-[0_0_0_2px_var(--foreground)]",
                      )}
                    >
                      {cell.href ? (
                        <AppLink
                          href={cell.href}
                          aria-label={`${cell.text} ${cell.linkLabel}`}
                          className="flex size-full items-center justify-center rounded-sm text-inherit no-underline focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                          onFocus={() => setActive({ row, column })}
                          onKeyDown={() => {
                            follow.current = true;
                          }}
                          onClick={(event) => {
                            if (!follow.current) event.preventDefault();
                          }}
                        >
                          {content}
                        </AppLink>
                      ) : (
                        <>
                          {content}
                          {cell.weight > 0 ? <span className="sr-only">{cell.step >= NUMBERED ? " references" : cell.text}</span> : null}
                        </>
                      )}
                    </td>
                  );
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <p className="flex min-h-10 flex-wrap items-baseline gap-x-3 gap-y-0.5 text-[13px] text-muted-foreground">
        {shown?.text ? (
          <>
            <span className="text-foreground [overflow-wrap:anywhere]">{shown.text}</span>
            {shown.href ? (
              <AppLink href={shown.href} className={RESULT_LINK}>
                {shown.linkLabel}
              </AppLink>
            ) : null}
          </>
        ) : (
          "Point at a cell, or tap it, to read the two modules and the number of references."
        )}
      </p>
    </div>
  );
}
