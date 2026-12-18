import { createContext, useContext } from "react";

/** Inside a tab of a thread's dock: a page drawn there leaves the page's title, the sidebar's toggle and its own
 * name (which the tab says) to the dock. */
export const InTab = createContext(false);
export const useInTab = () => useContext(InTab);
