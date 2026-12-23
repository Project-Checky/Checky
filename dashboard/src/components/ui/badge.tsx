import * as React from "react"
import { cva, type VariantProps } from "class-variance-authority"
import { cn } from "cn"
import { Slot } from "radix-ui"

/*
  Tone variants carry the app's colour meanings: det, llm and dm say who wrote
  a note (det: measured; llm: Checky, a model wrote it; dm: Checky's verdict from
  the decision model, dashed so it reads apart even without colour), success, warning
  and danger say how urgent something is, counter is the red count dot.
*/
const badgeVariants = cva(
  "group/badge inline-flex h-[22px] w-fit shrink-0 items-center justify-center gap-1 overflow-hidden rounded-sm border border-transparent px-2 text-xs leading-none font-medium whitespace-nowrap no-underline transition-colors focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 has-data-[icon=inline-end]:pr-1.5 has-data-[icon=inline-start]:pl-1.5 aria-invalid:border-destructive aria-invalid:ring-destructive/20 [&>svg]:pointer-events-none [&>svg]:size-3!",
  {
    variants: {
      variant: {
        default: "bg-primary text-primary-foreground [a]:hover:bg-primary-hover",
        secondary:
          "bg-secondary text-secondary-foreground [a]:hover:bg-secondary/80",
        destructive: "bg-danger-bg text-destructive [a]:hover:bg-danger-bg/80",
        outline:
          "border-border-strong text-foreground [a]:hover:bg-surface-hover",
        ghost: "text-muted-foreground hover:bg-muted",
        link: "text-foreground underline",
        neutral: "bg-muted text-muted-foreground [a]:hover:text-foreground",
        det: "border-det-border bg-det-bg text-det",
        llm: "bg-llm-bg text-llm",
        dm: "border-dashed border-dm-border bg-dm-bg text-dm",
        success: "bg-success-bg text-success",
        warning: "bg-warning-bg text-warning",
        danger: "bg-danger-bg text-destructive",
        info: "bg-info-bg text-primary",
        bonus: "bg-bonus-bg text-bonus",
        counter:
          "h-[18px] min-w-[18px] rounded-full bg-counter px-1.5 text-[11px] font-semibold text-white tabular-nums dark:text-background",
      },
    },
    defaultVariants: {
      variant: "default",
    },
  }
)

function Badge({
  className,
  variant = "default",
  asChild = false,
  ...props
}: React.ComponentProps<"span"> &
  VariantProps<typeof badgeVariants> & { asChild?: boolean }) {
  const Comp = asChild ? Slot.Root : "span"

  return (
    <Comp
      data-slot="badge"
      data-variant={variant}
      className={cn(badgeVariants({ variant }), className)}
      {...props}
    />
  )
}

export { Badge, badgeVariants }
