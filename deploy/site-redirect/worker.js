// Sends every commandem.app page to the same path on commandem.ai (owner
// decision 2026-11-19). registry.commandem.app is a different host and is not
// routed here, so installed apps keep reaching the registry unchanged.
// www.commandem.ai uses the same rule so the site has one canonical host
// (Fable site audit 2026-11-19: www served a duplicate copy with a 200).
export default {
  fetch(request) {
    const url = new URL(request.url);
    return Response.redirect("https://commandem.ai" + url.pathname + url.search, 301);
  },
};
