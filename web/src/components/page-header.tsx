import { SidebarTrigger } from "@/components/ui/sidebar";

/** The bar atop a page that is no tab, as the admin's: the sidebar's toggle, then its title and actions. Its h-12 lines up with section dialogs' headers. */
export function PageHeader({ children }: { children: React.ReactNode }) {
  return (
    <header className="flex h-12 shrink-0 items-center gap-2 border-b px-3">
      <SidebarTrigger />
      {children}
    </header>
  );
}
