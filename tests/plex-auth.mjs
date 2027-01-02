import { DatabaseSync } from "node:sqlite";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdtemp, rm, readFile, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { randomBytes } from "node:crypto";
import { setTimeout as pause } from "node:timers/promises";
import { once } from "node:events";

import { emailSignInLimit } from "../web/cask/lib/sign-in-limit.ts";

const allow = emailSignInLimit();
for (let i = 0; i < 12; i++) assert.ok(allow("viewer@example.test", 0));
assert.equal(allow(" Viewer@Example.test ", 59_999), false);
assert.ok(allow("another@example.test", 59_999));
assert.ok(allow("viewer@example.test", 60_000));

const base = "http://127.0.0.1:39147";
async function run(mode) {
  const dir = await mkdtemp(join(tmpdir(), "cask-auth-"));
  const child = spawn(
    process.execPath,
    [
      "--import",
      new URL("./plex-mock.mjs", import.meta.url).href,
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
        CASK_JELLYFIN_SIGN_IN_URL: "https://jellyfin.invalid/server/",
        CASK_EMBY_SIGN_IN_URL: "https://emby.invalid/server",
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
        !JSON.stringify(data).includes("fixture-media-token") &&
        !JSON.stringify(data).includes("fixture-password") &&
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
  async function approve(purpose, headers = {}, status = 200) {
    const flow = await call({ ...start, purpose }, 200, headers);
    assert.match(flow.auth_url, /^https:\/\/app\.plex\.tv\/auth#\?/);
    assert.equal((await call(poll, 200, headers)).pending, true);
    return call(poll, status, headers);
  }
  try {
    for (let i = 0; i < 100; i++) {
      const up = await fetch(base + "/api/auth/cask/setup").catch(() => null);
      if (up?.ok) break;
      await pause(120);
    }
    // Search engines and messengers read the server response without a
    // session. Social images must use the runtime base, never forwarded hosts.
    const html = await (await fetch(base+"/?private=discard-me", {
      headers: {"user-agent":"Twitterbot/1.0", "x-forwarded-host":"other.invalid"}
    })).text();
    const head = html.split("</head>")[0];
    assert.ok(head.includes('property="og:image" content="'+base+'/share-card"'));
    assert.ok(head.includes('name="twitter:image" content="'+base+'/share-card"'));
    assert.ok(head.includes('name="twitter:card" content="summary_large_image"'));
    assert.ok(!head.includes("discard-me") && !head.includes("other.invalid"));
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
    const local = mode !== "plex";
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
      if (mode === "servers") {
        await call({provider:"emby",action:"link",username:"offline",password:"fixture-password"},503,{},"media-server");
        const first = await approve("servers");
        assert.deepEqual(first.sign_in, {
          status:"available", name:"Plex User", email:"fixture-plex@example.test",
        });
        assert.deepEqual(await call({action:"connect",choice:first.servers[0].id}),{connected:true});
        await writeFile(join(dir,"offline"),"1");
        const offline = await approve("servers");
        assert.equal(offline.sign_in.status,"unavailable");
        await call({action:"connect",choice:offline.servers[0].id,linkSignIn:true},403);
        const fallback=await approve("servers");
        assert.equal((await call({action:"connect",choice:fallback.servers[0].id})).connected,true);
        await rm(join(dir,"offline"));
        await writeFile(join(dir,"save-failed"),"1");
        const failed=await approve("servers");
        await call({action:"connect",choice:failed.servers[0].id,linkSignIn:true},403);
        await rm(join(dir,"save-failed"));
        const ownerCookies = new Map(jar);
        jar.clear();
        await call(start);
        await call(poll);
        assert.equal((await call(poll, 403)).code, "PLEX_LINK_REQUIRED");
        for (const [k, v] of ownerCookies) jar.set(k, v);
        const offered = await approve("servers");
        assert.equal(offered.sign_in.status, "available");
        const optIn = {action:"connect",choice:offered.servers[0].id,linkSignIn:true};
        assert.deepEqual(await call(optIn),{connected:true,linked:true});
        await call(optIn,403);
        assert.equal((await approve("link")).linked, true);
        await writeFile(join(dir,"guest"),"1");
        const different=await approve("servers");
        assert.equal(different.sign_in.status,"unavailable");
        await call({action:"connect",choice:different.servers[0].id,linkSignIn:true},403);
        await approve("link",{},403);
        await rm(join(dir,"guest"));
        console.log("PASS: server-only approval, optional sign-in, unavailable profile, failed save, explicit consent and conflicting identities");
        jar.clear();
        assert.equal((await approve("login")).signed_in,true);
        await call({action:"household"});
        return;
      }
      const ownerCookies = new Map(jar);
      jar.clear();
      assert.equal((await approve("login", {}, 403)).code,"PLEX_LINK_REQUIRED");
      for(const [key,value] of ownerCookies)jar.set(key,value);
      assert.equal((await approve("link")).linked,true);
    } else {
      assert.equal((await approve("login", setup)).signed_in, true);
    }
    await call(poll, 403);
    const { servers, sign_in } = await approve("servers");
    assert.equal(sign_in.status,"linked");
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
    await writeFile(join(dir, "legacy"), "1");
    const legacy = (await approve("servers")).servers;
    assert.equal(legacy.length, 1);
    assert.equal(legacy[0].name, "TV & Movies");
    assert.equal(legacy[0].url, "http://192.168.1.42:32400");
    assert.equal((await call({action:"connect", choice:legacy[0].id, confirmLan:true})).connected, true);
    await rm(join(dir, "legacy"));
    await writeFile(join(dir, "shared"), "1");
    assert.match((await approve("servers", {}, 403)).message, /only returned shared servers/);
    await rm(join(dir, "shared"));
    await writeFile(join(dir, "invalid"), "1");
    await approve("servers", {}, 503);
    await rm(join(dir, "invalid"));
    console.log("PASS: Plex XML fallback, ownership, address scopes and invalid documents");
    jar.clear();
    await writeFile(join(dir,"minimal"),"1");
    assert.equal((await approve("login")).signed_in, true);
    await rm(join(dir,"minimal"));
    assert([...jar.keys()].some((k) => k.includes("session_token")));
    const admin = new Map(jar);
    const restoreAdmin = () => {
      jar.clear();
      for (const [k, v] of admin) jar.set(k, v);
    };
    const password = randomBytes(12).toString("hex");
    await call(
      { newPassword: password },
      403,
      { Origin: "https://other.invalid" },
      "cask/password",
    );
    if (!local) {
      await call({ newPassword: password }, 200, {}, "cask/password");
      await call({ newPassword: password + "x" }, 400, {}, "cask/password");
      jar.clear();
      await call(
        { email: "fixture-plex@example.test", password },
        200,
        {},
        "sign-in/email",
      );
      await call({ action: "household" });
      restoreAdmin();
    }
    const roster = await approve("people");
    assert.deepEqual(
      roster.people.map((p) => p.name),
      ["Sam & Co"],
    );
    const invited = await call({
      action: "invite",
      choice: roster.people[0].choice,
    });
    assert.equal(invited.link, base);
    assert.equal(invited.pending[0].kind, "plex");
    assert.equal(invited.members.length, 0);
    await writeFile(join(dir, "guest"), "");
    await writeFile(join(dir, "other"), "");
    jar.clear();
    await call(start);
    await call(poll);
    await call(poll, 403);
    await rm(join(dir, "other"));
    assert.equal((await approve("login")).signed_in, true);
    await call({ action: "members" }, 403);
    await call({action:"requesterNames",ids:["other"]},403);
    await call({ action: "household" }, 403);
    await call({ action: "issue", label: "No" }, 403);
    await call({ ...start, purpose: "people" }, 403);
    await call({ newPassword: password }, 200, {}, "cask/password");
    jar.clear();
    await call(
      { email: "sam42@example.test", password },
      200,
      {},
      "sign-in/email",
    );
    await call({ action: "household" }, 403);
    jar.clear();
    assert.equal((await approve("login")).signed_in, true);
    const server = (provider, action, status=200, username="sam", extra={})=>call({provider,action,username,password:"fixture-password"},status,extra,"media-server");
    await server("jellyfin","link",403,"sam",{Origin:"https://other.invalid"});
    if(local)await server("jellyfin","link",403,"disabled");
    else await server("emby","link",403,"passwordless");
    for(const provider of ["jellyfin","emby"]){
      assert.deepEqual(await server(provider,"link"),{linked:true});
      jar.clear();
      assert.deepEqual(await server(provider,"login"),{signed_in:true});
      await call({action:"members"},403);
    }
    const memberCookies = new Map(jar);
    await call({action:"memberAccess",subject:"a",suspended:true,revision:0},403);
    restoreAdmin();
    const members = await call({ action: "household" });
    assert.equal(members.members.length, 1);
    assert.equal(members.pending.length, 0);
    const directory = await call({action:"members"});
    assert.equal(directory.total, 2);
    assert.equal(directory.members.filter(m=>m.role==="owner").length, 1);
    const result = await call({action:"members",query:"SAM42@"});
    assert.equal(result.members.length, 1);
    const [sam]=result.members;
    assert.deepEqual(await call({action:"requesterNames",ids:[sam.id,"unknown"]}),[{id:sam.id,name:sam.name}]);
    assert.equal(sam.role,"member");
    assert.ok(sam.plex && sam.credential && Date.parse(sam.joined));
    assert.deepEqual(Object.keys(sam).sort(),["credential","email","emby","id","jellyfin","joined","name","plex","revision","role","suspended"]);
    assert.equal((await call({action:"members",query:"%"})).members.length,0);
    assert.ok(sam.jellyfin && sam.emby && !sam.suspended && directory.can_suspend);
    await server("jellyfin","link",403);
    await rm(join(dir,"guest"));
    assert.equal((await approve("people")).review[0].sharing,"shared");
    await writeFile(join(dir,"unshared"),"");
    const missing=await approve("people");
    assert.deepEqual(missing.review,[{id:sam.id,name:sam.name,suspended:false,sharing:"missing"}]);
    await rm(join(dir,"unshared"));
    await writeFile(join(dir,"guest"),"");
    const suspend={action:"memberAccess",subject:sam.id,suspended:true,revision:0};
    await call({...suspend,subject:directory.members.find(m=>m.role==="owner").id},403);
    await call(suspend);
    await call(suspend);
    await call({...suspend,suspended:false},409);
    jar.clear();
    const oldCookie=Array.from(memberCookies,([k,v])=>k+"="+v).join("; ");
    assert.equal((await fetch(base+"/api/auth/token",{headers:{Cookie:oldCookie}})).status,401);
    await server("emby","login",403);
    await call({email:"sam42@example.test",password},403,{},"sign-in/email");
    await approve("login",{},403);
    restoreAdmin();
    await call({...suspend,suspended:false,revision:1});
    jar.clear();
    if(local)await server("jellyfin","login",403,"changed");
    else await server("emby","login",403,"unlinked");
    await server("emby","login");
    restoreAdmin();
    console.log("PASS: private linked server identities, changed server, missing share review, owner-only suspension, session revocation and recovery");
    const issue = async () => call({ action: "issue", label: "New member" });
    const revoked = await issue();
    await call({ action: "revoke", id: revoked.issued });
    const valid = await issue();
    const token = (inv) => ({
      "x-cask-invitation": inv.link.split("#join/")[1],
    });
    const account = {
      name: "New member",
      email: "invited@example.test",
      password,
    };
    assert.ok(
      !JSON.stringify(await call({ action: "household" })).includes(
        valid.link.split("#join/")[1],
      ),
    );
    jar.clear();
    await call(account, 403, token(revoked), "sign-up/email");
    await call(account, 200, token(valid), "sign-up/email");
    await call({ action: "household" }, 403);
    jar.clear();
    if (!local)
      await call(
        { ...account, email: "again@example.test" },
        403,
        token(valid),
        "sign-up/email",
      );
    restoreAdmin();
    const expired = await issue();
    const db = new DatabaseSync(join(dir, "auth.sqlite"));
    try {
      assert.equal(db.prepare("SELECT count(*) AS n FROM account WHERE providerId IN ('jellyfin','emby') AND (accessToken IS NOT NULL OR password IS NOT NULL)").get().n,0);
      // A timestamp tie across pages must neither drop nor duplicate a member.
      const add = db.prepare(`INSERT INTO "user"(id,name,email,emailVerified,createdAt,updatedAt,caskRole)
        VALUES(?,?,?,0,'2025-07-01T12:00:00.000Z','2025-07-01T12:00:00.000Z','member')`);
      for (let n=0;n<28;n++) add.run("paging-"+n,"Paging "+n,"paging-"+n+"@example.test");
      const first = await call({action:"members",query:"paging-"});
      assert.equal(first.members.length,25);
      assert.ok(first.next);
      const second = await call({action:"members",query:"paging-",cursor:first.next});
      assert.equal(second.members.length,3);
      assert.equal(second.next,undefined);
      assert.equal(new Set([...first.members,...second.members].map(m=>m.id)).size,28);
      db.prepare(`DELETE FROM "user" WHERE id LIKE 'paging-%'`).run();
      db.prepare("UPDATE cask_invite SET expires=0 WHERE id=?").run(
        expired.issued,
      );
    } finally {
      db.close();
    }
    await writeFile(join(dir, "other"), "");
    jar.clear();
    await call(start, 200, token(expired));
    await call(poll, 200, token(expired));
    await call(poll, 403, token(expired));
    restoreAdmin();
    const guest = await issue();
    await writeFile(join(dir, "other"), "");
    jar.clear();
    assert.equal((await approve("login", token(guest))).signed_in, true);
    await call({ action: "household" }, 403);
    restoreAdmin();
    const final = await call({ action: "household" });
    assert.equal(final.members.length, 3);
    assert.equal(final.pending.length, 0);
    console.log(
      "PASS: Plex ID invitations, private links, member roles, optional passwords, subsequent Plex login, revocation and reuse rejection",
    );
  } finally {
    child.kill();
    await exited;
    await rm(dir, { recursive: true, force: true });
  }
}
await run("plex");
await run("local");
await run("servers");
console.log(
  "PASS: Plex setup, explicit linking, closed registration, browser binding, replay rejection, secure server choice and returning login",
);
