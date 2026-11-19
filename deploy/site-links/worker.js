// Short brand links on commandem.ai (owner 2026-11-19). Only the routed paths
// reach this Worker; the rest of the site is served by Pages as usual.
const LINKS = {
  "/discord": "https://discord.gg/PaM4JtP8wf",
};
export default {
  fetch(request) {
    const path = new URL(request.url).pathname.replace(/\/+$/, "");
    const target = LINKS[path];
    if (target) return Response.redirect(target, 302);
    return fetch(request);
  },
};
