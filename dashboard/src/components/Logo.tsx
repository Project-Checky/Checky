import { cn } from "@/lib/utils";

/*
  Checky's face and name (public/checky/logo-white.svg), used as a mask so the
  mark takes `currentColor` wherever it is placed.
*/
export function Logo({ className, title = "Checky" }: { className?: string; title?: string }) {
  return (
    <span
      role="img"
      aria-label={title}
      className={cn("block aspect-[123/35] h-8 bg-current [mask:url(/checky/logo-white.svg)_center/contain_no-repeat]", className)}
    />
  );
}
