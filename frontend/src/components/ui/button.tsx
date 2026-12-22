import * as React from "react";
import { Slot } from "@radix-ui/react-slot";
import { cva, type VariantProps } from "class-variance-authority";
import { cn } from "@/lib/utils";

const buttonVariants = cva(
  "inline-flex items-center justify-center gap-2 whitespace-nowrap text-sm font-medium transition-[background-color,color,transform] duration-150 ease-out active:translate-y-px disabled:opacity-55 disabled:cursor-not-allowed disabled:pointer-events-none [&_svg]:shrink-0 cursor-pointer",
  {
    variants: {
      variant: {
        primary:
          "rounded-full bg-signal text-signal-ink font-semibold hover:bg-signal-hi",
        outline:
          "rounded-full bg-transparent text-ink-primary border border-border-strong hover:bg-paper-raised",
        secondary:
          "rounded-md bg-paper-raised text-ink-primary hover:bg-border",
        ghost:
          "rounded-md bg-transparent text-ink-secondary hover:bg-paper-elevated hover:text-ink-primary",
        destructive:
          "rounded-full bg-transparent text-status-err border border-status-err/50 hover:bg-status-err/15",
      },
      size: {
        default: "h-9 px-4",
        sm: "h-8 px-3 text-xs",
        lg: "h-11 px-6 text-sm",
        icon: "h-9 w-9 p-0",
      },
    },
    defaultVariants: {
      variant: "outline",
      size: "default",
    },
  }
);

export interface ButtonProps
  extends React.ButtonHTMLAttributes<HTMLButtonElement>,
    VariantProps<typeof buttonVariants> {
  asChild?: boolean;
}

export const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(
  ({ className, variant, size, asChild = false, type = "button", ...props }, ref) => {
    const Comp = asChild ? Slot : "button";
    return (
      <Comp
        ref={ref}
        type={asChild ? undefined : type}
        className={cn(buttonVariants({ variant, size, className }))}
        {...props}
      />
    );
  }
);
Button.displayName = "Button";
