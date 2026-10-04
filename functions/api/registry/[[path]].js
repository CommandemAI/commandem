// Same-origin proxy for the community recipe registry, so the gallery fetches
// commandem.app/api/registry/... instead of exposing the backend hostname in
// client source. Server-side fetch to the registry backend (AWS Lightsail
// instance scarcrux-1 behind a Cloudflare Tunnel -- see deploy/registry/AWS.md);
// JSON only.
export async function onRequest(context) {
  const { params, request } = context;
  const parts = Array.isArray(params.path) ? params.path : (params.path ? [params.path] : []);
  const path = parts.join("/");
  if (!["GET", "HEAD"].includes(request.method))
    return new Response("Method not allowed", {status: 405, headers: {allow: "GET, HEAD"}});
  if (!["v1/recipes", "v1/plugins", "v1/skills"].includes(path))
    return new Response("Not found", {status: 404});
  const target = "https://registry.commandem.app/" + path;
  try {
  const upstream = await fetch(target, {
    method: request.method,
    redirect: "error",
    signal: AbortSignal.timeout(5000),
    headers: { accept: "application/json" },
  });
  if (!upstream.ok) throw new Error("Registry unavailable");
  const body = request.method === "HEAD" ? null : JSON.stringify(await upstream.json());
  return new Response(body, {
    status: upstream.status,
    headers: {
      "content-type": "application/json; charset=utf-8",
      "cache-control": "public, max-age=300",
    },
  });
  } catch (_) {
    return Response.json({error: "Community registry unavailable"}, {
      status: 502, headers: {"cache-control": "no-store"},
    });
  }
}
