import { cn } from "@/lib/utils";

/** Fold Vertical (lucide), its arrows pressing in on the dashed line while the conversation is compacted; still
 * under Reduce Motion, which stops the animation. */
export function CompactingIcon({
  className,
  ...props
}: React.ComponentProps<"svg">) {
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      strokeLinejoin="round"
      className={cn("size-4 shrink-0", className)}
      {...props}
    >
      <path d="M2 12h2M8 12h2M14 12h2M20 12h2" />
      <g className="compacting-down">
        <path d="M12 2v6" />
        <path d="m15 5-3 3-3-3" />
      </g>
      <g className="compacting-up">
        <path d="M12 22v-6" />
        <path d="m15 19-3-3-3 3" />
      </g>
    </svg>
  );
}
