import { useDefaultLayout } from "react-resizable-panels";

/**
 * A group's layout, kept in this browser, as the person last dragged it. Only a drag is saved: a group inside another
 * one lays itself out before its parent has its width, and saving that left the file tree at its widest and the editor
 * at nothing on every visit. A layout saved so before, with a panel at nothing, is dropped: none of these panels folds.
 */
export function useSavedLayout(id: string, panelIds: string[]) {
  const layout = useDefaultLayout({ id, panelIds, onlySaveAfterUserInteractions: true });
  const saved = layout.defaultLayout;
  return { ...layout, defaultLayout: saved && Object.values(saved).every((size) => size > 0) ? saved : undefined };
}
