import { type ComponentType, createContext, type ReactNode, useContext, useEffect } from "react";
import { createPortal } from "react-dom";

/** Inside a tab, whether it is the one in front, whose title the browser's tab takes; undefined on a page of its own, as
 * the admin's. A tab leaves the sidebar's toggle and its own name to its tab bar. */
export const InTab = createContext<boolean | undefined>(undefined);
export const useInTab = () => useContext(InTab);

/** Names the tab a page is drawn in, set by the page. */
export const TabFaceSlot = createContext<((face: { title?: string; icon?: ComponentType<{ className?: string }> }) => void) | undefined>(undefined);
export function useTabFace(title: string | undefined, icon?: ComponentType<{ className?: string }>) {
  const set = useContext(TabFaceSlot);
  useEffect(() => set?.({ title, icon }), [set, title, icon]);
}

/** Where a tab's own buttons go: beside its group's …, while it is the tab in front. */
export const TabSlot = createContext<HTMLElement | null | undefined>(undefined);

/** A tab's own buttons, drawn beside its group's … while it is in front; nothing while it is not. */
export function TabActions({ children }: { children: ReactNode }) {
  const slot = useContext(TabSlot);
  return slot ? createPortal(children, slot) : null;
}

/** An item a tab adds to its group's … menu, above Pane Actions, while it is in front. */
export interface TabMenuItem {
  label: string;
  icon?: ReactNode;
  disabled?: boolean;
  onSelect: () => void;
}

/** Where a tab's … items are kept, read when the menu opens. */
export const TabMenu = createContext<((items: TabMenuItem[]) => void) | undefined>(undefined);

/** A tab's own items in its group's … menu. Kept at each draw, so they always act on what the tab shows now. */
export function useTabMenu(items: TabMenuItem[]) {
  const set = useContext(TabMenu);
  useEffect(() => {
    set?.(items);
  });
  useEffect(() => () => set?.([]), [set]);
}
