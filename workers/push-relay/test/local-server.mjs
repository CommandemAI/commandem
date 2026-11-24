// Runs the real Worker module behind a plain HTTP server on 127.0.0.1 with an
// in-memory KV and fake APNs/FCM, for the Go end-to-end test. Prints
// "LISTENING <url>" once ready. GET /__test/requests returns what the fake
// APNs/FCM saw. Test-only; never deployed.
import { createServer } from "node:http";
import { makeWorld } from "./helpers.mjs";

const world = await makeWorld({ RATE_PER_MIN: "30" });
const server = createServer(async (req, res) => {
  const chunks = [];
  for await (const c of req) chunks.push(c);
  const body = Buffer.concat(chunks);
  if (req.url === "/__test/requests") {
    res.setHeader("content-type", "application/json");
    res.end(JSON.stringify(world.net.requests));
    return;
  }
  world.state.now = Date.now();
  const headers = new Headers();
  for (const [k, v] of Object.entries(req.headers)) headers.set(k, Array.isArray(v) ? v.join(",") : v);
  const request = new Request(`https://relay.test${req.url}`, {
    method: req.method,
    headers,
    body: ["GET", "HEAD"].includes(req.method) ? undefined : body,
  });
  const out = await world.relay.fetch(request, world.env);
  res.statusCode = out.status;
  out.headers.forEach((v, k) => res.setHeader(k, v));
  res.end(Buffer.from(await out.arrayBuffer()));
});
server.listen(0, "127.0.0.1", () => console.log(`LISTENING http://127.0.0.1:${server.address().port}`));
process.stdin.on("end", () => process.exit(0));
process.stdin.resume();
