import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { DatabaseSync } from "node:sqlite";
import { test } from "node:test";
import { createWorker } from "./worker.mjs";

const origin = "https://commandem.ai";
const address = "test@example.org";
const day = 86_400_000;

function fixture() {
  const db = new DatabaseSync(":memory:");
  db.exec(readFileSync(new URL("./schema.sql", import.meta.url), "utf8"));
  const sent = [];
  const f = {
    now: 1_800_000_000_000,
    replies: 0,
    throttled: false,
    offline: false,
    env: {
      ENABLED: "1",
      SIGNUPS_OPEN: "1",
      PUBLIC_ORIGIN: origin,
      MAIL_FROM: "notify@example.org",
      MAIL_API_KEY: "fixture",
      LINK_KEY: Buffer.alloc(32).toString("base64"),
      DB: {
        prepare(sql) {
          const statement = db.prepare(sql);
          return { bind: (...values) => ({ run: () => ({ meta: { changes: statement.run(...values).changes } }) }) };
        },
      },
      SIGNUP_LIMIT: { limit: async () => ({ success: !f.throttled }) },
    },
    sent,
    rows: () => db.prepare("SELECT * FROM subscribers").all().map(row => ({ ...row })),
  };
  const worker = createWorker({
    now: () => f.now,
    fetch: async (url, init) => {
      f.replies++;
      assert.equal(url, "https://api.resend.com/emails");
      if (f.offline) return new Response(null, { status: 503 });
      sent.push(JSON.parse(init.body));
      return new Response(null, { status: 200 });
    },
  });
  f.request = (path, fields, requestOrigin = origin) => worker.fetch(new Request(new URL(path, origin), {
    method: fields ? "POST" : "GET",
    headers: { Origin: requestOrigin, "CF-Connecting-IP": "192.0.2.1" },
    body: fields && new URLSearchParams(fields),
  }), f.env);
  f.signup = (fields = {}) => f.request("/account-notify/subscribe", { email: address, consent: "yes", ...fields });
  f.links = () => sent.at(-1).text.match(/https:\/\/[^\s]+/g).map(value => new URL(value));
  f.postLink = link => f.request(link.pathname, { token: link.searchParams.get("token") });
  f.prune = () => worker.scheduled(null, f.env);
  return f;
}

test("disabled worker is a 404 and touches no bindings", async () => {
  const worker = createWorker();
  assert.equal((await worker.fetch(new Request(origin + "/account-notify/subscribe"), {})).status, 404);
});

test("only explicit opt-in confirms; duplicate and removal are safe", async () => {
  const f = fixture();
  assert.equal((await f.signup({ consent: "" })).status, 400);
  assert.deepEqual(f.rows(), []);
  assert.equal((await f.signup()).status, 202);
  assert.equal((await f.signup()).status, 202);
  assert.equal(f.sent.length, 1);
  assert.deepEqual(f.rows(), [{ email: address, consent_at: f.now, confirmed: 0 }]);
  const [confirm, remove] = f.links();
  assert.ok(!confirm.href.includes(address));
  const preview = await f.request(confirm);
  assert.equal(preview.status, 200);
  assert.equal(preview.headers.get("referrer-policy"), "strict-origin");
  assert.equal(f.rows()[0].confirmed, 0);
  f.env.SIGNUPS_OPEN = "0";
  assert.equal((await f.signup()).status, 404);
  assert.equal((await f.postLink(confirm)).status, 200);
  assert.equal(f.rows()[0].confirmed, 1);
  f.env.SIGNUPS_OPEN = "1";
  assert.equal((await f.request(remove)).status, 200);
  assert.equal(f.rows().length, 1);
  assert.equal((await f.postLink(remove)).status, 200);
  assert.deepEqual(f.rows(), []);
  f.now++;
  await f.signup();
  await f.postLink(remove);
  assert.equal(f.rows().length, 1);
});

test("honeypot, request size, origin and rate limit suppress mail and storage", async () => {
  const f = fixture();
  assert.equal((await f.signup({ website: "bot" })).status, 202);
  assert.equal((await f.signup({ email: "x".repeat(5000) })).status, 413);
  assert.equal((await f.request("/account-notify/subscribe", { email: address, consent: "yes" }, "https://example.org")).status, 403);
  f.throttled = true;
  assert.equal((await f.signup()).status, 429);
  assert.deepEqual(f.rows(), []);
  assert.deepEqual(f.sent, []);
});

test("mail failure permits retry; confirmation expires; scheduled cleanup removes old rows", async () => {
  const f = fixture();
  f.offline = true;
  assert.equal((await f.signup()).status, 503);
  assert.deepEqual(f.rows(), []);
  f.offline = false;
  await f.signup();
  const [expired] = f.links();
  f.now += day;
  assert.equal((await f.postLink(expired)).status, 400);
  await f.prune();
  assert.deepEqual(f.rows(), []);
  await f.signup();
  const [confirm] = f.links();
  assert.equal((await f.postLink(confirm)).status, 200);
  f.now += 30 * day;
  await f.prune();
  assert.deepEqual(f.rows(), []);
});
