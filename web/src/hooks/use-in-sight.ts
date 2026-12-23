import { useEffect, useState } from "react";

/** Whether the browser tab is in front: a hidden one shows no picture, so a stream can stop. */
export function usePageShown() {
  const [shown, setShown] = useState(!document.hidden);
  useEffect(() => {
    const look = () => setShown(!document.hidden);
    document.addEventListener("visibilitychange", look);
    return () => document.removeEventListener("visibilitychange", look);
  }, []);
  return shown;
}

/** Whether el is seen: it has a size (a panel behind another tab has none) and the browser tab is in front. */
export function useInSight(el: HTMLElement | null) {
  const page = usePageShown();
  return useSized(el) && page;
}

/** Whether el has a size: a panel behind another tab has none. */
export function useSized(el: HTMLElement | null) {
  const [sized, setSized] = useState(false);
  useEffect(() => {
    if (!el) return setSized(false);
    const observer = new ResizeObserver(() => setSized(el.clientWidth > 0));
    observer.observe(el);
    return () => observer.disconnect();
  }, [el]);
  return sized;
}
