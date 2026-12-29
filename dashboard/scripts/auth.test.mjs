// Tests of the login tokens and passwords (src/lib/auth.ts). Run: pnpm test:auth
import assert from "node:assert/strict";
import { createHmac, randomBytes, scryptSync } from "node:crypto";
import { mkdtempSync, readFileSync } from "node:fs";
import { registerHooks } from "node:module";
import { tmpdir } from "node:os";
import path from "node:path";
import { test } from "node:test";

// The app uses extensionless imports, which Node's TypeScript loader needs resolved.
registerHooks({
  resolve(specifier, context, next) {
    if (context.parentURL?.includes("/src/lib/") && /^\.\/\w+$/.test(specifier)) return next(new URL(`${specifier}.ts`, context.parentURL).href, context);
    return next(specifier, context);
  },
});

process.env.CHECKY_AUTH = "on";
process.env.CHECKY_JWT_SECRET = "x".repeat(48);
process.env.CHECKY_AUTH_STATE = path.join(mkdtempSync(path.join(tmpdir(), "checky-auth-")), "state.json");
const hash = (password) => {
  const salt = randomBytes(16);
  const key = scryptSync(password, salt, 32, { N: 1024, r: 8, p: 1 });
  return ["scrypt", 1024, 8, 1, salt.toString("base64url"), key.toString("base64url")].join("$");
};
process.env.CHECKY_PASSWORD_HASHES = `read:${hash("read-password-1")},ask:${hash("ask-password-22")},admin:${hash("admin-password-333")}`;

const auth = await import("../src/lib/auth.ts");

const b64 = (value) => Buffer.from(JSON.stringify(value)).toString("base64url");
const signWith = (secret, head, body) => createHmac("sha256", secret).update(`${head}.${body}`).digest("base64url");

test("each password gives its role, a wrong one none", async () => {
  assert.equal(await auth.checkPassword("read-password-1"), "read");
  assert.equal(await auth.checkPassword("ask-password-22"), "ask");
  assert.equal(await auth.checkPassword("admin-password-333"), "admin");
  assert.equal(await auth.checkPassword("admin-password-334"), null);
  assert.equal(await auth.checkPassword(""), null);
});

test("at most two password checks run at once, and a check does not block the thread", async () => {
  const pending = [auth.checkPassword("read-password-1"), auth.checkPassword("ask-password-22"), auth.checkPassword("admin-password-333")];
  assert.ok(pending[0] instanceof Promise);
  assert.deepEqual(await Promise.all(pending), ["read", "ask", "busy"]);
  assert.equal(await auth.checkPassword("admin-password-333"), "admin"); // free again
});

test("other work runs while a password is checked", async () => {
  // A hash off the main thread lets the event loop turn, so the immediate runs before the check ends.
  let ran = false;
  setImmediate(() => { ran = true; });
  assert.equal(await auth.checkPassword("admin-password-333"), "admin");
  assert.equal(ran, true);
});

test("a token of the server is accepted with its role", () => {
  const { token, viewer } = auth.issueToken("ask");
  assert.deepEqual(auth.verifyToken(token), viewer);
});

test("a changed role, another secret, alg none and an expired token are refused", () => {
  const { token } = auth.issueToken("read");
  const [head, body] = token.split(".");
  const claims = JSON.parse(Buffer.from(body, "base64url").toString());
  const admin = b64({ ...claims, role: "admin" });
  assert.equal(auth.verifyToken(`${head}.${admin}.${token.split(".")[2]}`), null, "role changed, old signature");
  assert.equal(auth.verifyToken(`${head}.${admin}.${signWith("y".repeat(48), head, admin)}`), null, "signed with another secret");
  const none = b64({ alg: "none", typ: "JWT" });
  assert.equal(auth.verifyToken(`${none}.${admin}.`), null, "alg none");
  const hs512 = b64({ alg: "HS512", typ: "JWT" });
  assert.equal(auth.verifyToken(`${hs512}.${admin}.${signWith("x".repeat(48), hs512, admin)}`), null, "other algorithm");
  const now = Math.floor(Date.now() / 1000);
  assert.equal(auth.verifyToken(token, now + 24 * 60 * 60 + 1), null, "expired after 24 hours");
  const long = b64({ ...claims, exp: claims.iat + 7 * 24 * 60 * 60 });
  assert.equal(auth.verifyToken(`${head}.${long}.${signWith("x".repeat(48), head, long)}`), null, "lifetime above 24 hours");
  assert.equal(auth.verifyToken("garbage"), null);
});

test("a logged-out token stops working, others keep working", () => {
  const first = auth.issueToken("ask");
  const second = auth.issueToken("ask");
  auth.revoke(first.viewer);
  assert.equal(auth.verifyToken(first.token), null);
  assert.deepEqual(auth.verifyToken(second.token), second.viewer);
});

test("a question belongs to the login that asked it", () => {
  auth.recordOwner("login-a", ["n_question", "n_answer"]);
  assert.equal(auth.ownedBy("n_question", "login-a"), true);
  assert.equal(auth.ownedBy("n_answer", "login-a"), true);
  assert.equal(auth.ownedBy("n_question", "login-b"), false);
});

test("a short secret is refused", () => {
  const saved = process.env.CHECKY_JWT_SECRET;
  process.env.CHECKY_JWT_SECRET = "short";
  assert.throws(() => auth.issueToken("read"));
  process.env.CHECKY_JWT_SECRET = saved;
});

test("rate limit: a key is refused over its limit and free again after the window", async () => {
  const { hit } = await import("../src/lib/rateLimit.ts");
  const t0 = 1_000_000;
  assert.equal(hit("t:login", 1, 15_000, t0), 0);
  assert.ok(hit("t:login", 1, 15_000, t0 + 1000) > 0, "second question within 15 s");
  assert.equal(hit("t:login", 1, 15_000, t0 + 15_001), 0, "after 15 s");
  // 20 logins: each passes its own limit, the shared one stops at 12 per minute
  let shared = 0;
  for (let i = 0; i < 20; i += 1) {
    if (hit(`t:login:${i}`, 1, 15_000, t0) === 0 && hit("t:all", 12, 60_000, t0 + i) === 0) shared += 1;
  }
  assert.equal(shared, 12);
});

test("only an admin may give a verdict on a decision, and a dashboard without a login is its own admin", () => {
  assert.equal(auth.canReview("admin"), true);
  assert.equal(auth.canReview("ask"), false);
  assert.equal(auth.canReview("read"), false);
  assert.equal(auth.canReview(undefined), false);
  assert.equal(auth.canReview(auth.OPEN_VIEWER.role), true);
});

test("the actions behind a verdict check the role before they read the form or start a command", () => {
  // An action needs the Next.js runtime, so this reads the sources: the check must come first, because an
  // action can be called without the page that hides the form and the button.
  for (const [file, name] of [["reviewAction.ts", "reviewDecision"], ["applyReviewsAction.ts", "applyReviews"]]) {
    const source = readFileSync(new URL(`../src/lib/${file}`, import.meta.url), "utf8");
    const body = source.slice(source.indexOf(`export async function ${name}`));
    const check = body.indexOf("if (!canReview(viewer.role)) return");
    assert.ok(check > 0, `${name} refuses a viewer who may not review`);
    for (const later of ["form.get(", "field(form", "runReview(", "startApplyReviews(", "listRepos("]) {
      const at = body.indexOf(later);
      assert.ok(at === -1 || at > check, `${name}: ${later} comes after the role check`);
    }
  }
});
