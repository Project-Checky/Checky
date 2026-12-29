import { DEMO } from "@/lib/demo";

export function DemoBanner() {
  if (!DEMO) return null;
  return (
    <p className="m-0 border-b border-border bg-muted px-4 py-2 text-center text-sm text-muted-foreground">
      This is a read-only demo.{" "}
      <a className="text-foreground underline" href="https://github.com/Project-Checky/Checky#quick-start">
        Run Checky on your own repository
      </a>
    </p>
  );
}
