// Same-origin proxy for the community recipe registry, so the gallery fetches
// commandem.app/api/registry/... instead of exposing the backend hostname in
// client source. Server-side fetch to the registry backend (AWS Lightsail
// instance scarcrux-1 behind a Cloudflare Tunnel -- see deploy/registry/AWS.md);
// JSON only.
export async function onRequest(context) {
  const { params, request } = context;
  const parts = Array.isArray(params.path) ? params.path : (params.path ? [params.path] : []);
  const path = parts.join("/");
  const target = "https://registry.commandem.app/" + path;
  const upstream = await fetch(target, {
    method: request.method === "GET" ? "GET" : "GET", // read-only proxy
    headers: { accept: "application/json" },
  });
  const body = await upstream.text();
  return new Response(body, {
    status: upstream.status,
    headers: {
      "content-type": "application/json; charset=utf-8",
      "cache-control": "public, max-age=300",
    },
  });
}
