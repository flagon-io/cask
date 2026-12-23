import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdtemp, rm, readFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { resolve, join } from "node:path";
import { randomBytes } from "node:crypto";
import { setTimeout as pause } from "node:timers/promises";
import { once } from "node:events";

const base = "http://127.0.0.1:39147";
async function run(local) {
  const dir = await mkdtemp(join(tmpdir(), "cask-auth-"));
  const child = spawn(
    process.execPath,
    [
      "--import",
      resolve("tests/plex-mock.mjs"),
      "web/cask/.next/standalone/server.js",
    ],
    {
      env: {
        ...process.env,
        HOSTNAME: "127.0.0.1",
        PORT: "39147",
        CASK_BASE_URL: base,
        CASK_CONFIG_DIR: dir,
        BETTER_AUTH_SECRET: randomBytes(48).toString("hex"),
        CASK_ALLOW_SIGNUP: "false",
        CASK_API_URL: "http://gateway.invalid",
      },
      stdio: "inherit",
    },
  );
  const exited = once(child, "exit");
  const jar = new Map();
  async function call(body, status = 200, headers = {}, path = "plex") {
    const r = await fetch(base + "/api/auth/" + path, {
      method: "POST",
      headers: {
        Origin: base,
        "Content-Type": "application/json",
        Cookie: Array.from(jar, ([k, v]) => k + "=" + v).join("; "),
        ...headers,
      },
      body: JSON.stringify(body),
    });
    const data = await r.json();
    assert(
      !JSON.stringify(data).includes("fixture-plex-session") &&
        !JSON.stringify(data).includes("fixture-plex-server"),
    );
    assert.equal(
      r.status,
      status,
      body.action + " " + (data.message ?? r.status),
    );
    for (const entry of r.headers.getSetCookie()) {
      const [key, ...rest] = entry.split(";")[0].split("=");
      if (key === "cask.plex") assert.match(entry, /httponly/i);
      if (rest.join("=")) jar.set(key, rest.join("="));
      else jar.delete(key);
    }
    return data;
  }
  const start = { action: "start", purpose: "login" },
    poll = { action: "poll" };
  async function approve(purpose, headers = {}) {
    const flow = await call({ ...start, purpose }, 200, headers);
    assert.match(flow.auth_url, /^https:\/\/app\.plex\.tv\/auth#\?/);
    assert.equal((await call(poll, 200, headers)).pending, true);
    return call(poll, 200, headers);
  }
  try {
    for (let i = 0; i < 100; i++) {
      const up = await fetch(base + "/api/auth/cask/setup").catch(() => null);
      if (up?.ok) break;
      await pause(120);
    }
    const setup = {
      "x-cask-setup-token": (
        await readFile(join(dir, "setup-token"), "utf8")
      ).trim(),
    };
    await call(start, 403);
    await call(start, 403, { ...setup, Origin: "https://other.invalid" });
    await call({ ...start, purpose: "servers" }, 403);
    await call(start, 200, setup);
    await call(poll, 403, { Cookie: "" });
    await call({ action: "cancel" });
    await call(poll, 403, setup);
    if (local) {
      await call(
        {
          email: "fixture-plex@example.test",
          password: randomBytes(12).toString("hex"),
          name: "Owner",
        },
        200,
        setup,
        "sign-up/email",
      );
      const ownerCookies = new Map(jar);
      jar.clear();
      await call(start);
      await call(poll);
      await call(poll, 403);
      for (const [k, v] of ownerCookies) jar.set(k, v);
      assert.equal((await approve("link")).linked, true);
    } else {
      assert.equal((await approve("login", setup)).signed_in, true);
    }
    await call(poll, 403);
    const { servers } = await approve("servers");
    assert.equal(servers.length, 2);
    assert.equal(servers[0].name, "Cinema");
    assert.equal(
      (await call({ action: "connect", choice: servers[0].id })).connected,
      true,
    );
    await call({ action: "connect", choice: servers[0].id }, 403);
    const lan = (await approve("servers")).servers[1];
    assert.equal(lan.url, "http://192.168.1.42:32400");
    await call({ action: "connect", choice: lan.id }, 403);
    const again = (await approve("servers")).servers[1];
    assert.ok(
      (await call({ action: "connect", choice: again.id, confirmLan: true }))
        .connected,
    );
    jar.clear();
    assert.equal((await approve("login")).signed_in, true);
    assert([...jar.keys()].some((k) => k.includes("session_token")));
  } finally {
    child.kill();
    await exited;
    await rm(dir, { recursive: true, force: true });
  }
}
await run(false);
await run(true);
console.log(
  "PASS: Plex setup, explicit linking, closed registration, browser binding, replay rejection, secure server choice and returning login",
);
