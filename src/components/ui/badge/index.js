import { cva } from "class-variance-authority";

export { default as Badge } from "./Badge.vue";

export const badgeVariants = cva(
  "inline-flex items-center justify-center rounded-[5px] border px-1.5 py-0.5 text-[11px] font-bold w-fit whitespace-nowrap shrink-0 [&>svg]:size-3 gap-1 [&>svg]:pointer-events-none focus-visible:ring-ring/50 focus-visible:ring-3 transition-[color,box-shadow] overflow-hidden",
  {
    variants: {
      variant: {
        default: "border-transparent bg-primary text-primary-foreground",
        secondary: "border-transparent bg-muted text-muted-foreground",
        violet: "border-violet/30 bg-violet-soft text-violet-ink",
        lime: "border-edge bg-lime text-lime-ink font-mono tracking-wide uppercase text-[10px]",
        warning: "border-transparent bg-warning text-warning-ink",
        destructive: "border-transparent bg-pink text-pink-ink",
        outline: "text-foreground border-edge",
      },
    },
    defaultVariants: { variant: "default" },
  },
);
