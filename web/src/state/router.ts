// A tiny hash-based router -- no react-router dependency (the whole app is
// 4 screens plus a detail view; a route table this small does not justify
// a routing library, matching the render-performance doctrine's "don't
// convert/add what doesn't need it" spirit applied to dependencies).
import { Signal } from "./signal";

export type Route =
  | { screen: "status" }
  | { screen: "inbox" }
  | { screen: "queue" }
  | { screen: "project"; name: string };

function parseHash(hash: string): Route {
  const path = hash.replace(/^#\/?/, "");
  const [screen, ...rest] = path.split("/").filter(Boolean);
  if (screen === "project" && rest[0]) {
    return { screen: "project", name: decodeURIComponent(rest[0]) };
  }
  if (screen === "inbox") return { screen: "inbox" };
  if (screen === "queue") return { screen: "queue" };
  return { screen: "status" };
}

export function routeToHash(route: Route): string {
  switch (route.screen) {
    case "status":
      return "#/status";
    case "inbox":
      return "#/inbox";
    case "queue":
      return "#/queue";
    case "project":
      return `#/project/${encodeURIComponent(route.name)}`;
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
