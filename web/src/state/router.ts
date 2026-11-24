// A tiny hash-based router -- no react-router dependency (the whole app is
// a handful of screens plus a couple of detail views; a route table this
// small does not justify a routing library, matching the render-performance
// doctrine's "don't convert/add what doesn't need it" spirit applied to
// dependencies).
import { Signal } from "./signal";

/** Chat's session id sentinel for "start a fresh session" (resume: "") --
 * a literal string rather than `undefined` so the route stays a plain,
 * URL-roundtrippable value (`#/chat/<project>/new`). */
export const NEW_CHAT_SESSION = "new";

export type Route =
  | { screen: "status" }
  | { screen: "inbox" }
  | { screen: "queue" }
  | { screen: "project"; name: string }
  | { screen: "diff"; project: string }
  | { screen: "chat" }
  | { screen: "chat"; project: string }
  | { screen: "chat"; project: string; session: string }
  | { screen: "roadmap" }
  | { screen: "swarms" }
  | { screen: "swarm"; id: string }
  | { screen: "settings" }
  | { screen: "share"; title: string; text: string; url: string };

// Exported (unlike the rest of this module's previously-private surface)
// specifically so the "share" route's query-string DECODE direction has a
// unit test: routeToHash below only proves the encode direction, and the
// share_target redirect (web.go's shareTargetRedirectPath) depends on this
// function correctly reading back what it wrote.
export function parseHash(hash: string): Route {
  const path = hash.replace(/^#\/?/, "");
  // "share" is the only screen that carries a QUERY STRING alongside its
  // name (the Web Share Target redirect -- see web.go's shareTargetRedirectPath):
  // split that off BEFORE the "/"-segment split below, so a shared URL/text
  // containing "/" never gets misparsed as extra path segments.
  const [pathPart, queryPart] = path.split("?");
  const [screen, ...rest] = pathPart.split("/").filter(Boolean);
  if (screen === "project" && rest[0]) {
    return { screen: "project", name: decodeURIComponent(rest[0]) };
  }
  if (screen === "diff" && rest[0]) {
    return { screen: "diff", project: decodeURIComponent(rest[0]) };
  }
  if (screen === "swarm" && rest[0]) {
    return { screen: "swarm", id: decodeURIComponent(rest[0]) };
  }
  if (screen === "swarms") return { screen: "swarms" };
  if (screen === "chat") {
    if (rest[0] && rest[1]) {
      return { screen: "chat", project: decodeURIComponent(rest[0]), session: decodeURIComponent(rest[1]) };
    }
    if (rest[0]) return { screen: "chat", project: decodeURIComponent(rest[0]) };
    return { screen: "chat" };
  }
  if (screen === "inbox") return { screen: "inbox" };
  // The tabs read Plan, Bridge and Review; the older hashes still resolve
  // (bookmarks, and the installed app's manifest shortcuts).
  if (screen === "queue" || screen === "review") return { screen: "queue" };
  if (screen === "roadmap" || screen === "plan") return { screen: "roadmap" };
  if (screen === "settings") return { screen: "settings" };
  if (screen === "share") {
    const params = new URLSearchParams(queryPart ?? "");
    return {
      screen: "share",
      title: params.get("title") ?? "",
      text: params.get("text") ?? "",
      url: params.get("url") ?? "",
    };
  }
  return { screen: "status" };
}

export function routeToHash(route: Route): string {
  switch (route.screen) {
    case "status":
      return "#/bridge";
    case "inbox":
      return "#/inbox";
    case "queue":
      return "#/review";
    case "roadmap":
      return "#/plan";
    case "settings":
      return "#/settings";
    case "project":
      return `#/project/${encodeURIComponent(route.name)}`;
    case "diff":
      return `#/diff/${encodeURIComponent(route.project)}`;
    case "swarms":
      return "#/swarms";
    case "swarm":
      return `#/swarm/${encodeURIComponent(route.id)}`;
    case "share": {
      const params = new URLSearchParams();
      if (route.title) params.set("title", route.title);
      if (route.text) params.set("text", route.text);
      if (route.url) params.set("url", route.url);
      const q = params.toString();
      return q ? `#/share?${q}` : "#/share";
    }
    case "chat":
      if ("session" in route) {
        return `#/chat/${encodeURIComponent(route.project)}/${encodeURIComponent(route.session)}`;
      }
      if ("project" in route) return `#/chat/${encodeURIComponent(route.project)}`;
      return "#/chat";
  }
}

export const routeSignal = new Signal<Route>(
  typeof window !== "undefined" ? parseHash(window.location.hash) : { screen: "status" },
);

export function navigate(route: Route): void {
  const hash = routeToHash(route);
  if (typeof window !== "undefined" && window.location.hash !== hash) {
    window.location.hash = hash;
  } else {
    routeSignal.set(route);
  }
}

export function installRouter(): () => void {
  const onHashChange = () => routeSignal.set(parseHash(window.location.hash));
  window.addEventListener("hashchange", onHashChange);
  return () => window.removeEventListener("hashchange", onHashChange);
}
