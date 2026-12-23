import { DEFAULT_MASCOT_VARIANT, mascotSrc, SMALL_MAX, type MascotMood, type MascotVariant } from "@/lib/mascot";

interface MascotProps {
  mood?: MascotMood;
  variant?: MascotVariant;
  /** Edge length in pixels. Up to 32 he shows only his head, without motion. */
  size?: number;
  /** Shows the drawing without motion, for example in dense lists. */
  still?: boolean;
  /** Text for screen readers. Leave empty when text next to Checky says the same. */
  label?: string;
  /** Offers this box to the companion as a place to stand, with this mood (components/checky). */
  perch?: boolean;
}

/**
 * Checky. The drawing is an SVG file that animates itself, so a new variant needs no code change.
 * The page cannot pause motion inside an <img>, so `still` loads the copy without motion.
 */
export function Mascot({ mood = "calm", variant = DEFAULT_MASCOT_VARIANT, size = 64, still = false, label = "", perch = false }: MascotProps) {
  const form = size <= SMALL_MAX ? "small" : still ? "still" : "moving";
  return (
    <span
      className="inline-block flex-none leading-none"
      style={{ width: size, height: size }}
      data-checky-perch={perch ? "" : undefined}
      data-checky-mood={perch ? mood : undefined}
    >
      {/* A plain img keeps the SVG files swappable and needs no image optimizer. */}
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img className="block size-full" src={mascotSrc(variant, mood, form)} width={size} height={size} alt={label} draggable={false} />
    </span>
  );
}
