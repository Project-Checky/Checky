// The text roles every page shares. A heading takes one of these instead of sizes of its own,
// so the same role has the same size, weight and colour on every page.

/** The title of a page (h1). PageHeader draws it. */
export const pageTitle = "text-[28px] leading-tight font-semibold text-foreground sm:text-[34px]";

/** A head that groups several cards of a page (h2 outside a card). */
export const sectionTitle = "text-xl leading-snug font-semibold text-foreground";

/** The title of a card. Panel draws it; a card built by hand uses the same. */
export const cardTitle = "text-base leading-snug font-semibold text-foreground";

/** The one quiet line under a card title or a section head. */
export const cardCaption = "text-sm text-muted-foreground";

/** A head inside a card (h3, or h4 below it). */
export const subTitle = "text-sm leading-snug font-semibold text-foreground";
