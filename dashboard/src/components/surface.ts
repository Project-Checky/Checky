// The surfaces every page shares (DESIGN.md, "Surfaces"). A box built by hand takes these instead of
// classes of its own, so a card has one outline, one corner and one padding on every page.

/** A flat card with a hairline edge. Do not add a border, it would double the hairline. */
export const surface = "rounded-lg bg-card shadow-card";

/** The padding of a card without a header of its own. Panel has its own header and body padding. */
export const surfacePad = "px-5 py-4";

/** A quiet box inside a card: a note, a hint, a group of facts. No outline, the fill sets it apart. */
export const surfaceInset = "rounded-lg bg-muted px-4 py-3";

/** A row of a list that can be clicked (a module in a side panel, a run in a list). */
export const rowButton = "rounded-md px-2 py-1.5 text-left transition-colors hover:bg-row-hover";

/** What floats above the page: a popover, a hover card of a chart. The menus in ui/ use the same shadow. */
export const overlay = "rounded-lg bg-popover text-popover-foreground shadow-overlay";
