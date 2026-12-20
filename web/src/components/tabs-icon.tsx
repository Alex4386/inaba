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

/** One tab on a line with a plus in it, a new tab: TabsIcon's tab drawn alone. */
export function NewTabIcon(props: SVGProps<SVGSVGElement>) {
  return (
    <svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" {...props}>
      <path d="M1 19h3l2.6-11.2A1 1 0 0 1 7.6 7H17.5A1.5 1.5 0 0 1 19 8.5v9A1.5 1.5 0 0 0 20.5 19H23" />
      <path d="M12 10.5v5" />
      <path d="M9.5 13h5" />
    </svg>
  );
}
