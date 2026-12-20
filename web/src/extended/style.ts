import { useSyncExternalStore } from "react";
import type { ThemeColors } from "../api";
import "./index.css";

const key = "rospanel.interfaceStyle";
const root = document.documentElement;
const listeners = new Set<() => void>();
function subscribe(fn: () => void) {
  listeners.add(fn);
  return () => { listeners.delete(fn); };
}
export function isExtended() {
  return root.dataset.rpStyle === "extended";
}
export function useExtended() {
  return useSyncExternalStore(subscribe, isExtended);
}
function apply(extended: boolean) {
  root.dataset.rpStyle = extended ? "extended" : "classic";
  for (const fn of listeners) fn();
}
export function setExtended(extended: boolean) {
  apply(extended);
  try {
    localStorage.setItem(key, extended ? "extended" : "classic");
  } catch { /* The preference still works for this tab. */ }
}
try {
  apply(localStorage.getItem(key) !== "classic");
} catch {
  apply(true);
}
window.addEventListener("storage", (e) => {
  if (e.key === key || e.key === null) apply(e.newValue !== "classic");
});

// Leave a custom palette intact, including a dark theme inheriting a custom accent.
export function aurora(theme: ThemeColors, defaults: ThemeColors, dark: boolean): ThemeColors {
  if ((Object.keys(defaults) as (keyof ThemeColors)[]).some(
    k => theme[k]?.toLowerCase() !== defaults[k]?.toLowerCase()
  )) return theme;
  return dark
    ? { accent: "#72a5ff", bg: "#0b0f17", surface: "#131b28", text: "#e8edf5", muted: "#99a9c0" }
    : { accent: "#245bd6", bg: "#edf2fa", surface: "#ffffff", text: "#142238", muted: "#52647e" };
}
