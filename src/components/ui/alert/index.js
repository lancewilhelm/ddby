import { cva } from "class-variance-authority";

export { default as Alert } from "./Alert.vue";
export { default as AlertDescription } from "./AlertDescription.vue";
export { default as AlertTitle } from "./AlertTitle.vue";

export const alertVariants = cva(
  "relative w-full rounded-lg border-2 px-4 py-3 text-sm grid has-[>svg]:grid-cols-[calc(var(--spacing)*4)_1fr] grid-cols-[0_1fr] has-[>svg]:gap-x-3 gap-y-0.5 items-start [&>svg]:size-4 [&>svg]:translate-y-0.5 [&>svg]:text-current",
  {
    variants: {
      variant: {
        default: "bg-card text-card-foreground border-edge shadow-brutal-sm",
        violet: "bg-violet-soft text-violet-ink border-violet/50 shadow-brutal-sm *:data-[slot=alert-description]:text-violet-ink/80",
        warning: "bg-warning text-warning-ink border-warning-ink/40 shadow-brutal-sm *:data-[slot=alert-description]:text-warning-ink/85",
        destructive: "bg-pink text-destructive border-destructive/50 shadow-brutal-sm [&>svg]:text-current *:data-[slot=alert-description]:text-destructive/90",
      },
    },
    defaultVariants: { variant: "default" },
  },
);
