import { Signal } from "./signal";

export interface BeforeInstallPromptEvent extends Event {
  prompt: () => Promise<void>;
  userChoice: Promise<{ outcome: "accepted" | "dismissed" }>;
}

/** Holds the browser's one-shot install prompt for the whole session. The
 * browser fires `beforeinstallprompt` early (often while the user is on
 * Bridge), so the listener must live at startup, not with the Settings
 * screen, or the event is lost and Settings never offers Install. */
export function createInstallPrompt(target: EventTarget) {
  const deferred = new Signal<BeforeInstallPromptEvent | null>(null);
  const installed = new Signal<boolean>(false);
  target.addEventListener("beforeinstallprompt", (e) => {
    e.preventDefault();
    deferred.set(e as BeforeInstallPromptEvent);
  });
  target.addEventListener("appinstalled", () => {
    installed.set(true);
    deferred.set(null);
  });
  return { deferred, installed };
}

export const installPrompt = createInstallPrompt(typeof window !== "undefined" ? window : new EventTarget());
