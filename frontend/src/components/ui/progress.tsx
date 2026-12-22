import { cn } from "@/lib/utils";

interface ProgressProps {
  value: number;
  className?: string;
  label?: string;
}

export function Progress({ value, className, label }: ProgressProps) {
  const clamped = Math.max(0, Math.min(100, value));
  return (
    <div
      role="progressbar"
      aria-label={label ?? "진행률"}
      aria-valuenow={clamped}
      aria-valuemin={0}
      aria-valuemax={100}
      className={cn("h-2 w-full overflow-hidden rounded-full bg-paper-base border border-border", className)}
    >
      <div
        className="h-full w-full origin-left bg-signal transition-transform duration-200 ease-out"
        style={{ transform: `scaleX(${clamped / 100})` }}
      />
    </div>
  );
}
