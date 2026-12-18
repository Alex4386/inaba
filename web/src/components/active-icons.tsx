import { cn } from "@/lib/utils";

const svg = {
  xmlns: "http://www.w3.org/2000/svg",
  viewBox: "0 0 24 24",
  fill: "none",
  stroke: "currentColor",
  strokeWidth: 2,
  strokeLinecap: "round",
  strokeLinejoin: "round",
} as const;

/** Bot (lucide), the agent at work: its eyes glance side to side and blink, its antenna nods. Still under Reduce Motion. */
export function WorkingIcon({ className, ...props }: React.ComponentProps<"svg">) {
  return (
    <svg {...svg} className={cn("size-4 shrink-0", className)} {...props}>
      <path className="working-antenna" d="M12 8V4H8" />
      <rect width="16" height="12" x="4" y="8" rx="2" />
      <path d="M2 14h2M20 14h2" />
      <g className="working-eyes">
        <path d="M15 13v2" />
        <path d="M9 13v2" />
      </g>
    </svg>
  );
}

/** Workflow (lucide), background work going on: its link flows from the one box to the other. Still under Reduce Motion. */
export function BackgroundIcon({ className, ...props }: React.ComponentProps<"svg">) {
  return (
    <svg {...svg} className={cn("size-4 shrink-0", className)} {...props}>
      <rect width="8" height="8" x="3" y="3" rx="2" />
      <path className="background-flow" d="M7 11v4a2 2 0 0 0 2 2h4" strokeDasharray="2 2.5" />
      <rect className="background-box" width="8" height="8" x="13" y="13" rx="2" />
    </svg>
  );
}
