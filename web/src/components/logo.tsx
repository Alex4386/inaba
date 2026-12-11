import type { SVGProps } from "react";

/** The inaba mark: a rabbit's head, ears up, with the banner's face. Drawn like a lucide icon, so it sizes and colors the same way. */
export function Logo(props: SVGProps<SVGSVGElement>) {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={2} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" {...props}>
      <ellipse cx="8.7" cy="6.8" rx="2.6" ry="5.3" transform="rotate(-10 8.7 6.8)" />
      <ellipse cx="15.3" cy="6.8" rx="2.6" ry="5.3" transform="rotate(10 15.3 6.8)" />
      <ellipse cx="12" cy="16.6" rx="7.6" ry="5.4" />
      <g fill="currentColor" stroke="none">
        <ellipse cx="9.4" cy="16.4" rx="0.6" ry="0.85" />
        <ellipse cx="14.6" cy="16.4" rx="0.6" ry="0.85" />
      </g>
      <path d="M11.4 18.4h1.2l-0.6 0.7z" fill="currentColor" strokeWidth={0.6} />
    </svg>
  );
}
