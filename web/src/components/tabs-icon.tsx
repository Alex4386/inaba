import type { SVGProps } from "react";

/** Two tabs on a line, the front one raised, as browsers draw them: lucide has none. Drawn in lucide's stroke so it sits among its icons. */
export function TabsIcon(props: SVGProps<SVGSVGElement>) {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" {...props}>
      <path d="M2 17h2.5v-6.5A1.5 1.5 0 0 1 6 9h6.5l1.5 8h8" />
      <path d="M15.5 9.5H20a1.5 1.5 0 0 1 1.5 1.5v2" />
    </svg>
  );
}
