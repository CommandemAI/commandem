// Sends every commandem.app page to the same path on commandem.ai (owner
// decision 2026-11-19). registry.commandem.app is a different host and is not
// routed here, so installed apps keep reaching the registry unchanged.
export default {
  fetch(request) {
    const url = new URL(request.url);
    return Response.redirect("https://commandem.ai" + url.pathname + url.search, 301);
  },
};
