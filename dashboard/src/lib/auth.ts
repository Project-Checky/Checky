import { createHmac, randomBytes, scrypt, timingSafeEqual, type ScryptOptions } from "node:crypto";
import { readFileSync, renameSync, statSync, writeFileSync } from "node:fs";
import path from "node:path";

import { DEMO } from "./demo";

// Login with a password per role, and a signed session token (JWT, HS256) in an HttpOnly cookie.
// Without CHECKY_AUTH=on the dashboard runs open, as on a laptop: every viewer is an admin.
// The proxy (src/proxy.ts) checks the token on every request; pages and actions check it again.
// Node built-ins only, so the proxy, route handlers and server actions share this file.

export type Role = "read" | "ask" | "admin";
export const ROLES: readonly Role[] = ["read", "ask", "admin"];

export interface Viewer {
  role: Role;
  /** A random id per login. Questions asked under it are shown to this login only. */
  sub: string;
  /** Token id, for logout. */
  jti: string;
  exp: number;
}

export const SESSION_COOKIE = "checky_session";
export const SESSION_SECONDS = 24 * 60 * 60;

export function authEnabled(): boolean {
  return process.env.CHECKY_AUTH?.trim() === "on";
}

/**
 * A verdict on a derived decision reruns a part of the analysis and may call a model, and it changes what
 * every reader sees. On a dashboard with a login only an admin gives one. Without a login every viewer is
 * the admin of a local dashboard (OPEN_VIEWER).
 */
export function canReview(role: Role | undefined): boolean {
  return role === "admin";
}

/** The viewer when login is off: sees and may do everything. In the demo it can only read. */
export const OPEN_VIEWER: Viewer = { role: DEMO ? "read" : "admin", sub: "local", jti: "local", exp: Number.MAX_SAFE_INTEGER };

function secret(): Buffer {
  const value = process.env.CHECKY_JWT_SECRET ?? "";
  // A short secret could be guessed; then anyone could sign a token for any role.
  if (value.length < 32) throw new Error("CHECKY_JWT_SECRET must have at least 32 characters when CHECKY_AUTH=on");
  return Buffer.from(value, "utf8");
}

const b64url = (data: Buffer | string) => Buffer.from(data).toString("base64url");

function sign(input: string): Buffer {
  return createHmac("sha256", secret()).update(input).digest();
}

export function issueToken(role: Role, now = Math.floor(Date.now() / 1000)): { token: string; viewer: Viewer } {
  const viewer: Viewer = { role, sub: randomBytes(12).toString("base64url"), jti: randomBytes(12).toString("base64url"), exp: now + SESSION_SECONDS };
  const header = b64url(JSON.stringify({ alg: "HS256", typ: "JWT" }));
  const body = b64url(JSON.stringify({ role, sub: viewer.sub, jti: viewer.jti, iat: now, exp: viewer.exp }));
  const token = `${header}.${body}.${b64url(sign(`${header}.${body}`))}`;
  return { token, viewer };
}

const HEADER = b64url(JSON.stringify({ alg: "HS256", typ: "JWT" }));

/** The viewer of a token, or null for a token that is malformed, forged, expired or logged out. */
export function verifyToken(token: string | undefined | null, now = Math.floor(Date.now() / 1000)): Viewer | null {
  if (!token || token.length > 1024) return null;
  const [head, body, signature, ...extra] = token.split(".");
  // The header must be exactly ours: no other algorithm, no "none".
  if (head !== HEADER || body === undefined || signature === undefined || extra.length > 0) return null;
  const expected = sign(`${head}.${body}`);
  const given = Buffer.from(signature, "base64url");
  if (given.length !== expected.length || !timingSafeEqual(given, expected)) return null;
  let claims: Record<string, unknown>;
  try {
    claims = JSON.parse(Buffer.from(body, "base64url").toString("utf8")) as Record<string, unknown>;
  } catch {
    return null;
  }
  const { role, sub, jti, exp, iat } = claims;
  if (typeof role !== "string" || !ROLES.includes(role as Role)) return null;
  if (typeof sub !== "string" || typeof jti !== "string" || typeof exp !== "number" || typeof iat !== "number") return null;
  if (exp <= now || iat > now + 60 || exp - iat > SESSION_SECONDS) return null;
  if (isRevoked(jti)) return null;
  return { role: role as Role, sub, jti, exp };
}

// ---------------------------------------------------------------------------
// Passwords: one scrypt hash per role in CHECKY_PASSWORD_HASHES, "read:<hash>,ask:<hash>,admin:<hash>".
// A hash is "scrypt$<N>$<r>$<p>$<salt base64url>$<key base64url>" (scripts/hash-password.mjs).
// ---------------------------------------------------------------------------

function roleHashes(): Array<{ role: Role; hash: string }> {
  return (process.env.CHECKY_PASSWORD_HASHES ?? "")
    .split(",")
    .map((entry) => entry.trim())
    .filter(Boolean)
    .map((entry) => {
      const at = entry.indexOf(":");
      return { role: entry.slice(0, at) as Role, hash: entry.slice(at + 1) };
    })
    .filter((entry) => ROLES.includes(entry.role));
}

const scryptAsync = (password: string, salt: Buffer, length: number, options: ScryptOptions) =>
  new Promise<Buffer>((resolve, reject) =>
    scrypt(password, salt, length, options, (error, key) => (error ? reject(error) : resolve(key))));

async function matches(password: string, hash: string): Promise<boolean> {
  const [scheme, n, r, p, salt, key] = hash.split("$");
  if (scheme !== "scrypt" || !salt || !key) return false;
  const want = Buffer.from(key, "base64url");
  const got = await scryptAsync(password, Buffer.from(salt, "base64url"), want.length, { N: Number(n), r: Number(r), p: Number(p), maxmem: 256 * 1024 * 1024 });
  return timingSafeEqual(got, want);
}

/** At most this many password checks run at once: each one takes a thread of the pool that file reads need too. */
const MAX_CHECKS = 2;
let checking = 0;

/**
 * The role whose password this is, null for a wrong one, or "busy" when MAX_CHECKS checks already run.
 * Every hash is checked, so the time does not tell which role matched. The hashing runs off the main thread.
 */
export async function checkPassword(password: string): Promise<Role | null | "busy"> {
  if (password.length === 0 || password.length > 200) return null;
  if (checking >= MAX_CHECKS) return "busy";
  checking += 1;
  try {
    let found: Role | null = null;
    for (const { role, hash } of roleHashes()) {
      if ((await matches(password, hash)) && found === null) found = role;
    }
    return found;
  } finally {
    checking -= 1;
  }
}

// ---------------------------------------------------------------------------
// State on disk: logged-out tokens and which login asked which question.
// A file, because the proxy and the pages may not share memory. CHECKY_AUTH_STATE names it.
// ---------------------------------------------------------------------------

interface AuthState {
  /** jti -> exp of tokens that were logged out. */
  revoked: Record<string, number>;
  /** note id (question or answer) -> subs of the logins that asked it. */
  owners: Record<string, string[]>;
}

function stateFile(): string {
  // The state lies outside the app, so the bundler must not trace this path.
  return path.resolve(/* turbopackIgnore: true */ process.cwd(), process.env.CHECKY_AUTH_STATE?.trim() || "auth-state.json");
}

let cached: { stamp: string; state: AuthState } | null = null;

function readState(): AuthState {
  const file = stateFile();
  let stamp = "missing";
  try {
    const stat = statSync(file);
    stamp = `${stat.mtimeMs}:${stat.size}`;
  } catch {
    // no file yet
  }
  if (cached && cached.stamp === stamp) return cached.state;
  let state: AuthState = { revoked: {}, owners: {} };
  if (stamp !== "missing") {
    try {
      const parsed = JSON.parse(readFileSync(file, "utf8")) as Partial<AuthState>;
      state = { revoked: parsed.revoked ?? {}, owners: parsed.owners ?? {} };
    } catch {
      // unreadable: start empty rather than lock everyone out
    }
  }
  cached = { stamp, state };
  return state;
}

function writeState(change: (state: AuthState) => void): void {
  const state = structuredClone(readState());
  change(state);
  const now = Math.floor(Date.now() / 1000);
  for (const [jti, exp] of Object.entries(state.revoked)) if (exp <= now) delete state.revoked[jti];
  const file = stateFile();
  const temp = `${file}.${process.pid}.tmp`;
  writeFileSync(temp, JSON.stringify(state), { mode: 0o600 });
  renameSync(temp, file);
  cached = null;
}

export function isRevoked(jti: string): boolean {
  return authEnabled() && jti in readState().revoked;
}

export function revoke(viewer: Viewer): void {
  writeState((state) => {
    state.revoked[viewer.jti] = viewer.exp;
  });
}

export function recordOwner(sub: string, ids: readonly string[]): void {
  writeState((state) => {
    for (const id of ids) {
      const owners = new Set(state.owners[id] ?? []);
      owners.add(sub);
      state.owners[id] = [...owners];
    }
  });
}

/** True when this login asked the question or got the answer with this id. */
export function ownedBy(id: string, sub: string): boolean {
  return readState().owners[id]?.includes(sub) ?? false;
}

// ---------------------------------------------------------------------------
// Cookie
// ---------------------------------------------------------------------------

function secureCookie(): boolean {
  return process.env.CHECKY_COOKIE_SECURE?.trim() !== "off";
}

export function sessionCookie(token: string): string {
  return `${SESSION_COOKIE}=${token}; Path=/; Max-Age=${SESSION_SECONDS}; HttpOnly; SameSite=Lax${secureCookie() ? "; Secure" : ""}`;
}

export function clearedCookie(): string {
  return `${SESSION_COOKIE}=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax${secureCookie() ? "; Secure" : ""}`;
}

/** The value of the session cookie in a Cookie header. */
export function tokenFromCookieHeader(header: string | null): string | null {
  if (!header) return null;
  for (const part of header.split(";")) {
    const [name, ...rest] = part.trim().split("=");
    if (name === SESSION_COOKIE) return rest.join("=");
  }
  return null;
}
