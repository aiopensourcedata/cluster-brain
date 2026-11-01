import { useEffect, useState } from "react";

export function useSidebar() {
  const [sidebarCollapsed, setSidebarCollapsed] = useState(() => {
    try {
      return localStorage.getItem("cluster-brain-sidebar-collapsed") === "true";
    } catch {
      return false;
    }
  });
  const [isMobile, setIsMobile] = useState(
    () => window.matchMedia("(max-width: 720px)").matches,
  );
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  useEffect(() => {
    const media = window.matchMedia("(max-width: 720px)");
    const update = () => {
      setIsMobile(media.matches);
      setMobileNavOpen(false);
    };
    media.addEventListener("change", update);
    return () => media.removeEventListener("change", update);
  }, []);
  useEffect(() => {
    if (!isMobile || !mobileNavOpen) return;
    const sidebar = document.getElementById("workspace-sidebar");
    const focusable = () =>
      Array.from(
        sidebar?.querySelectorAll<HTMLElement>(
          "a[href], button:not([disabled])",
        ) ?? [],
      );
    focusable()[0]?.focus();
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    const keyboard = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        setMobileNavOpen(false);
      }
      if (event.key === "Tab") {
        const elements = focusable(),
          first = elements[0],
          last = elements[elements.length - 1];
        if (event.shiftKey && document.activeElement === first) {
          event.preventDefault();
          last?.focus();
        } else if (!event.shiftKey && document.activeElement === last) {
          event.preventDefault();
          first?.focus();
        }
      }
    };
    document.addEventListener("keydown", keyboard);
    return () => {
      document.removeEventListener("keydown", keyboard);
      document.body.style.overflow = previousOverflow;
      document.getElementById("sidebar-toggle")?.focus();
    };
  }, [isMobile, mobileNavOpen]);
  function toggleSidebar() {
    if (isMobile) {
      setMobileNavOpen((current) => !current);
      return;
    }
    setSidebarCollapsed((current) => {
      try {
        localStorage.setItem(
          "cluster-brain-sidebar-collapsed",
          String(!current),
        );
      } catch {
        /* Navigation remains usable when storage is blocked. */
      }
      return !current;
    });
  }
  return {
    sidebarCollapsed,
    isMobile,
    mobileNavOpen,
    setMobileNavOpen,
    toggleSidebar,
  };
}
