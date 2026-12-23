// Class strings shared by the header pieces and the layouts.

/**
 * Page width and side padding. Header rows and <main> use the same box so their edges line up.
 * The cap is a 1280px content column plus the side padding, so the content itself is 1280 wide.
 */
export const shellContainer = "mx-auto w-full max-w-[1328px] px-4 sm:px-6";

/**
 * The content area. A page that needs the full window width (the map canvas)
 * puts `data-shell-wide` on any element it renders, and :has() lifts the cap,
 * so the layout needs no knowledge of the page.
 */
export const shellMain = `${shellContainer} min-w-0 pt-6 pb-12 has-[[data-shell-wide]]:max-w-none`;

/** Focus of the controls in the header: the standard outline, with the ring of the Button switched off so the two do not stack. */
export const headerFocus = "outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-solid focus-visible:outline-ring focus-visible:ring-0";

/** Quiet control in the header: ink, with a light fill on hover and while its menu is open. */
export const headerGhost = "text-foreground no-underline transition-colors hover:bg-accent aria-expanded:bg-accent";

/**
 * For a block inside a full-width <main>: lines up with the header box. The
 * inner width is the header box minus its side padding (2 x 1.5rem), and below
 * that width the padding of <main> itself does the same job.
 */
export const shellWideAlign = "mx-auto w-full max-w-[1280px]";

/**
 * An icon with its label beside it. Below sm only the icon stays; the label then becomes sr-only, and
 * `relative` keeps that absolutely positioned label from widening the page.
 */
export const headerItem =
  "relative inline-flex h-9 shrink-0 items-center justify-center gap-2 rounded-md px-2.5 text-sm font-medium whitespace-nowrap [&_svg]:size-[18px] [&_svg]:shrink-0 max-sm:h-10 max-sm:min-w-10 max-sm:px-2";

/** The label next to a header item's icon. */
export const headerItemLabel = "max-w-32 truncate max-sm:sr-only";
