import { SidebarTrigger } from "@/components/ui/sidebar";
import { useInTab } from "@/lib/in-tab";

/** The bar atop every page: the sidebar's toggle, then the page's own title and actions. Its h-12 lines up with section dialogs' headers.
 * In a tab of a thread's dock, whose bar has the toggle and whose tab names the page, no second bar: only the actions,
 * floating at the top right of the page (which is relative). */
export function PageHeader({ children }: { children: React.ReactNode }) {
  const inTab = useInTab();
  if (inTab) return <div className="absolute top-2 right-3 z-10 flex items-center gap-2 empty:hidden">{children}</div>;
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
