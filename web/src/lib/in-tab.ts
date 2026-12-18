import { createContext, type ReactNode, useContext, useEffect } from "react";
import { createPortal } from "react-dom";

/** Inside a tab of a thread's dock: a page drawn there leaves the page's title, the sidebar's toggle and its own
 * name (which the tab says) to the dock. */
export const InTab = createContext(false);
export const useInTab = () => useContext(InTab);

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
