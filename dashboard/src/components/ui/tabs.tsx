"use client"

import * as React from "react"
import { cva, type VariantProps } from "class-variance-authority"
import { cn } from "cn"
import { Tabs as TabsPrimitive } from "radix-ui"

function Tabs({
  className,
  orientation = "horizontal",
  ...props
}: React.ComponentProps<typeof TabsPrimitive.Root>) {
  return (
    <TabsPrimitive.Root
      data-slot="tabs"
      data-orientation={orientation}
      className={cn(
        "group/tabs flex gap-4 data-horizontal:flex-col",
        className
      )}
      {...props}
    />
  )
}

// Tabs are one track with a hairline border; the active segment is filled with ink.
// Horizontal tracks scroll inside their own box on narrow screens so they never widen the page,
// unless `wrap` is set: then they wrap below sm, onto a second row.
const tabsListVariants = cva(
  "group/tabs-list inline-flex items-center text-muted-foreground group-data-horizontal/tabs:w-full group-data-horizontal/tabs:justify-start group-data-horizontal/tabs:gap-1 group-data-horizontal/tabs:overflow-x-auto group-data-horizontal/tabs:rounded-lg group-data-horizontal/tabs:bg-card group-data-horizontal/tabs:p-1 group-data-horizontal/tabs:shadow-[inset_0_0_0_1px_var(--border)] group-data-horizontal/tabs:[scrollbar-width:none] group-data-horizontal/tabs:sm:w-fit group-data-horizontal/tabs:sm:max-w-full group-data-vertical/tabs:h-fit group-data-vertical/tabs:flex-col group-data-vertical/tabs:items-stretch group-data-vertical/tabs:shadow-[inset_-1px_0_0_var(--border)]",
  {
    variants: {
      variant: {
        default: "",
        line: "",
      },
      wrap: {
        true: "group-data-horizontal/tabs:max-sm:flex-wrap",
        false: "",
      },
    },
    defaultVariants: {
      variant: "default",
      wrap: false,
    },
  }
)

function TabsList({
  className,
  variant = "default",
  wrap = false,
  ...props
}: React.ComponentProps<typeof TabsPrimitive.List> &
  VariantProps<typeof tabsListVariants>) {
  return (
    <TabsPrimitive.List
      data-slot="tabs-list"
      data-variant={variant}
      className={cn(tabsListVariants({ variant, wrap }), className)}
      {...props}
    />
  )
}

function TabsTrigger({
  className,
  ...props
}: React.ComponentProps<typeof TabsPrimitive.Trigger>) {
  return (
    <TabsPrimitive.Trigger
      data-slot="tabs-trigger"
      className={cn(
        "relative inline-flex shrink-0 items-center justify-center gap-1.5 border-0 bg-transparent text-sm font-semibold whitespace-nowrap text-foreground transition-colors outline-none hover:bg-accent focus-visible:ring-3 focus-visible:ring-ring/40 disabled:pointer-events-none disabled:opacity-50 data-active:bg-primary data-active:text-primary-foreground data-active:[&_*]:text-inherit [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
        "group-data-horizontal/tabs:h-9 group-data-horizontal/tabs:rounded-md group-data-horizontal/tabs:px-4 group-data-vertical/tabs:h-9 group-data-vertical/tabs:w-full group-data-vertical/tabs:justify-start group-data-vertical/tabs:rounded-md group-data-vertical/tabs:px-3",
        className
      )}
      {...props}
    />
  )
}

function TabsContent({
  className,
  ...props
}: React.ComponentProps<typeof TabsPrimitive.Content>) {
  return (
    <TabsPrimitive.Content
      data-slot="tabs-content"
      className={cn("flex-1 text-sm outline-none", className)}
      {...props}
    />
  )
}

export { Tabs, TabsList, TabsTrigger, TabsContent, tabsListVariants }
