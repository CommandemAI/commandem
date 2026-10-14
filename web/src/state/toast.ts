import { Signal } from "./signal";

export const toastSignal = new Signal<string | null>(null);

let hideTimer: ReturnType<typeof setTimeout> | null = null;

export function showToast(message: string): void {
  toastSignal.set(message);
  if (hideTimer) clearTimeout(hideTimer);
  hideTimer = setTimeout(() => toastSignal.set(null), 3000);
}
