import { cva } from "class-variance-authority";

export { default as Button } from "./Button.vue";

// Neo-brutalist press: buttons lift on hover and sink into their shadow when pressed.
const press = "border-2 border-edge hover:-translate-x-px hover:-translate-y-px active:translate-x-[3px] active:translate-y-[3px] active:shadow-none";

export const buttonVariants = cva(
  "inline-flex items-center justify-center gap-2 whitespace-nowrap rounded-md text-sm font-bold transition-[transform,box-shadow,background-color,color] disabled:pointer-events-none disabled:opacity-50 [&_svg]:pointer-events-none [&_svg:not([class*='size-'])]:size-4 shrink-0 [&_svg]:shrink-0 outline-none focus-visible:ring-ring/60 focus-visible:ring-3 focus-visible:ring-offset-2 focus-visible:ring-offset-background aria-invalid:ring-destructive/20 aria-invalid:border-destructive",
  {
    variants: {
      variant: {
        default: `bg-primary text-primary-foreground shadow-brutal-primary dark:border-primary ${press}`,
        destructive: `bg-destructive text-destructive-foreground shadow-brutal ${press}`,
        outline: `bg-card text-foreground shadow-brutal-sm hover:bg-muted ${press}`,
        secondary: `bg-secondary text-secondary-foreground shadow-brutal-sm ${press}`,
        ghost: "text-muted-foreground hover:bg-muted hover:text-foreground",
        link: "text-violet-ink underline-offset-4 hover:underline dark:text-violet",
      },
      size: {
        default: "h-10 px-4 py-2 has-[>svg]:px-3.5",
        xs: "h-6 gap-1 rounded-md px-2 text-xs has-[>svg]:px-1.5 [&_svg:not([class*='size-'])]:size-3",
        sm: "h-8 rounded-md gap-1.5 px-3 text-xs has-[>svg]:px-2.5",
        lg: "h-11 rounded-md px-6 has-[>svg]:px-4",
        icon: "size-10",
        "icon-xs": "size-6 rounded-md [&_svg:not([class*='size-'])]:size-3",
        "icon-sm": "size-8",
        "icon-lg": "size-11",
      },
    },
    defaultVariants: { variant: "default", size: "default" },
  },
);
