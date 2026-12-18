import { SidebarTrigger } from "@/components/ui/sidebar";
import { TabActions, useInTab } from "@/lib/in-tab";

/** The bar atop every page: the sidebar's toggle, then the page's own title and actions. Its h-12 lines up with section dialogs' headers.
 * In a tab of a thread's dock, whose bar has the toggle and whose tab names the page, no second bar: its actions go
 * beside the group's …, as the tab's own (TabActions). */
export function PageHeader({ children }: { children: React.ReactNode }) {
  const inTab = useInTab();
  if (inTab) return <TabActions>{children}</TabActions>;
  return (
    <header className="flex h-12 shrink-0 items-center gap-2 border-b px-3">
      {!inTab && <SidebarTrigger />}
      {children}
    </header>
  );
}

/** A page's name and where it is, in its PageHeader: left out in a tab, which says it. */
export function PageTitle({ children }: { children: React.ReactNode }) {
  return useInTab() ? null : children;
}
