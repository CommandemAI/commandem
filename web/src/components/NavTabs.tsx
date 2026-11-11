import React from "react";
import type { Route } from "../state/router";
import { navigate } from "../state/router";

type Tab = { screen: Route["screen"]; label: string; icon: React.ReactElement };

const SVG = { width: 22, height: 22, viewBox: "0 0 24 24", fill: "none", stroke: "currentColor", strokeWidth: 2, strokeLinecap: "round" as const, strokeLinejoin: "round" as const, "aria-hidden": true as const, focusable: false as const };

const TABS: Tab[] = [
  { screen: "status", label: "Status", icon: <svg {...SVG}><path d="M3 12h4l3-8 4 16 3-8h4" /></svg> },
  { screen: "inbox", label: "Inbox", icon: <svg {...SVG}><path d="M22 12h-6l-2 3h-4l-2-3H2" /><path d="M5.5 5h13l3.5 7v6a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2v-6z" /></svg> },
  { screen: "chat", label: "Chat", icon: <svg {...SVG}><path d="M21 15a2 2 0 0 1-2 2H8l-5 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z" /></svg> },
  { screen: "queue", label: "Fleet", icon: <svg {...SVG}><rect x="3" y="4" width="18" height="6" rx="1" /><rect x="3" y="14" width="18" height="6" rx="1" /><path d="M7 7h.01M7 17h.01" /></svg> },
  { screen: "roadmap", label: "Roadmap", icon: <svg {...SVG}><path d="M3 6l6-2 6 2 6-2v14l-6 2-6-2-6 2z" /><path d="M9 4v14M15 6v14" /></svg> },
];

/** The unread-style count shown on the Inbox tab; capped so it never
 * widens the bar. */
export function formatBadge(count: number): string {
  return count > 99 ? "99+" : String(count);
}

function inboxLabel(count: number): string {
  return count > 0 ? `Inbox, ${count} ${count === 1 ? "item needs" : "items need"} you` : "Inbox";
}

/** Bottom tab bar (mobile) / sidebar list (desktop, via the `wide` prop
 * toggling the CSS class only -- the screens underneath are identical,
 * matching the design doc's "no separate desktop code path" guidance,
 * section 2.3). Settings is in the app header, not here, so five tabs fit
 * a phone at a readable size. */
export function NavTabs(props: { current: Route; wide: boolean; inboxCount?: number }): React.ReactElement {
  const { current, wide, inboxCount = 0 } = props;
  return (
    <nav className={wide ? "nav-sidebar" : "nav-tabbar"} aria-label="Main">
      {TABS.map((tab) => {
        const active = current.screen === tab.screen;
        const badge = tab.screen === "inbox" && inboxCount > 0;
        return (
          <button
            key={tab.screen}
            type="button"
            className={`nav-tab${active ? " nav-tab-active" : ""}`}
            aria-current={active ? "page" : undefined}
            aria-label={badge ? inboxLabel(inboxCount) : tab.label}
            onClick={() => navigate({ screen: tab.screen } as Route)}
          >
            <span className="nav-icon">
              {tab.icon}
              {badge && <span className="nav-badge" aria-hidden="true">{formatBadge(inboxCount)}</span>}
            </span>
            <span className="nav-label" aria-hidden={badge ? "true" : undefined}>{tab.label}</span>
          </button>
        );
      })}
    </nav>
  );
}
