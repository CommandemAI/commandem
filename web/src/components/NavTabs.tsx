import React from "react";
import type { Route } from "../state/router";
import { navigate } from "../state/router";

const TABS: Array<{ screen: Route["screen"]; label: string }> = [
  { screen: "status", label: "Status" },
  { screen: "inbox", label: "Needs You" },
  { screen: "chat", label: "Chat" },
  { screen: "queue", label: "Fleet" },
  { screen: "roadmap", label: "Roadmap" },
  { screen: "settings", label: "Settings" },
];

/** Bottom tab bar (mobile) / sidebar list (desktop, via the `wide` prop
 * toggling the CSS class only -- the screens underneath are identical,
 * matching the design doc's "no separate desktop code path" guidance,
 * section 2.3). */
export function NavTabs(props: { current: Route; wide: boolean }): React.ReactElement {
  const { current, wide } = props;
  return (
    <nav className={wide ? "nav-sidebar" : "nav-tabbar"} aria-label="Main">
      {TABS.map((tab) => {
        const active = current.screen === tab.screen;
        return (
          <button
            key={tab.screen}
            type="button"
            className={`nav-tab${active ? " nav-tab-active" : ""}`}
            aria-current={active ? "page" : undefined}
            aria-label={tab.label}
            onClick={() => navigate({ screen: tab.screen } as Route)}
          >
            {tab.label}
          </button>
        );
      })}
    </nav>
  );
}
