import { useLayoutEffect, useState } from "react";
import { Button } from "@radix-ui/themes";
import { Moon, Sun } from "lucide-react";

export type Appearance = "light" | "dark";
const preferenceKey = "cluster-brain-theme";
function initialAppearance(): Appearance {
  try {
    const saved = localStorage.getItem(preferenceKey);
    if (saved === "light" || saved === "dark") return saved;
  } catch {
    /* Theme switching still works when browser storage is unavailable. */
  }
  return window.matchMedia("(prefers-color-scheme: dark)").matches
    ? "dark"
    : "light";
}
export function useAppearance() {
  const [appearance, setAppearance] = useState<Appearance>(initialAppearance);
  useLayoutEffect(() => {
    document.documentElement.dataset.theme = appearance;
    document.documentElement.style.colorScheme = appearance;
    document
      .querySelector('meta[name="theme-color"]')
      ?.setAttribute("content", appearance === "dark" ? "#0b111b" : "#f5f7fb");
  }, [appearance]);
  function toggleAppearance() {
    const next = appearance === "light" ? "dark" : "light";
    setAppearance(next);
    try {
      localStorage.setItem(preferenceKey, next);
    } catch {
      /* Only this non-sensitive preference is persisted. */
    }
  }
  return { appearance, toggleAppearance };
}
export function ThemeToggle({
  appearance,
  onToggle,
}: {
  appearance: Appearance;
  onToggle: () => void;
}) {
  const dark = appearance === "dark";
  return (
    <Button
      variant="soft"
      color="gray"
      className="theme-toggle"
      onClick={onToggle}
      aria-label={`Switch to ${dark ? "light" : "dark"} mode`}
      title={`Switch to ${dark ? "light" : "dark"} mode`}
    >
      {dark ? <Sun size={16} /> : <Moon size={16} />}
      <span className="theme-toggle-label">{dark ? "Light" : "Dark"} mode</span>
    </Button>
  );
}
