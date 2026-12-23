import { AsyncLocalStorage } from "node:async_hooks";
import { createHash, randomBytes, randomUUIDv7 } from "node:crypto";
import type { DatabaseSync } from "node:sqlite";
import { APIError } from "better-auth/api";
import { SaxesParser } from "saxes";

export type PlexPerson = { id: string; name: string };

// Plex's shared-user endpoint, also used by Seerr, identifies a share by
// numeric Plex ID. An email or display name never authorizes a sign-in.
export async function sharedPeople(token: string, clientID: string) {
  const res = await fetch("https://plex.tv/api/users", {
    headers: {
      "X-Plex-Product": "Cask",
      "X-Plex-Client-Identifier": clientID,
      "X-Plex-Token": token,
      Accept: "application/xml",
    },
    cache: "no-store",
    redirect: "error",
    signal: AbortSignal.timeout(9000),
  });
  if (!res.ok || !res.body) throw Error();
  const people = new Map<string, PlexPerson>();
  const parser = new SaxesParser({ xmlns: false });
  parser.on("doctype", () => {
    throw Error();
  });
  parser.on("opentag", ({ name, attributes: a }) => {
    if (
      name !== "User" ||
      !/^[1-9]\d{0,15}$/.test(a.id) ||
      a.restricted === "1" ||
      a.restricted === "true"
    )
      return;
    const display = (a.username || a.title || "").trim();
    if (display && people.size < 1000)
      people.set(a.id, { id: a.id, name: display.slice(0, 128) });
  });
  let total = 0;
  const reader = res.body.getReader(),
    decoder = new TextDecoder();
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      total += value.length;
      if (total > 2 * 1024 * 1024) throw Error();
      parser.write(decoder.decode(value, { stream: true }));
    }
    parser.write(decoder.decode()).close();
  } finally {
    await reader.cancel().catch(() => {});
  }
  return [...people.values()].sort((a, b) => a.name.localeCompare(b.name));
}

function fingerprint(source: "link" | "plex", value: string) {
  return createHash("sha256")
    .update(source + ":" + value)
    .digest("hex");
}

export class Household {
  // Only the server-side Plex exchange may introduce a verified Plex ID.
  private readonly grant = new AsyncLocalStorage<string>();
  constructor(
    private readonly db: DatabaseSync,
    private readonly base: string,
  ) {
    db.exec(`CREATE TABLE IF NOT EXISTS cask_invite(
   id TEXT PRIMARY KEY, kind TEXT NOT NULL, label TEXT NOT NULL,
   fingerprint TEXT UNIQUE NOT NULL, created_by TEXT NOT NULL, expires INTEGER NOT NULL)`);
  }
  list() {
    this.db.prepare("DELETE FROM cask_invite WHERE expires<=?").run(Date.now());
    return {
      address: this.base,
      pending: this.db
        .prepare(
          "SELECT id,kind,label,expires FROM cask_invite ORDER BY expires DESC",
        )
        .all(),
      members: this.db
        .prepare(
          'SELECT id,name FROM "user" WHERE caskRole=? ORDER BY name LIMIT 1000',
        )
        .all("member"),
    };
  }
  revoke(id: string) {
    this.db.prepare("DELETE FROM cask_invite WHERE id=?").run(id);
  }
  invite(admin: string, label: string, person?: PlexPerson) {
    if (this.list().pending.length >= 200)
      throw new APIError("BAD_REQUEST", {
        message: "Revoke an unused invitation first.",
      });
    const kind = person ? "plex" : "link";
    const key = person?.id ?? randomBytes(32).toString("base64url");
    const id = randomUUIDv7();
    this.db
      .prepare(
        `INSERT INTO cask_invite(id,kind,label,fingerprint,created_by,expires)
     VALUES(?,?,?,?,?,?) ON CONFLICT(fingerprint) DO UPDATE SET
       id=excluded.id, label=excluded.label, created_by=excluded.created_by, expires=excluded.expires`,
      )
      .run(
        id,
        kind,
        person?.name ?? label,
        fingerprint(kind, key),
        admin,
        Date.now() + 7 * 86400000,
      );
    return {
      ...this.list(),
      issued: id,
      link: person ? this.base : this.base + "/#join/" + key,
    };
  }
  linkKey(headers?: Headers) {
    const link = headers?.get("x-cask-invitation");
    if (link === null || link === undefined) return;
    if (!/^[a-zA-Z0-9_-]{43}$/.test(link)) this.invalid();
    return fingerprint("link", link);
  }
  private valid(key?: string) {
    return (
      !!key &&
      !!this.db
        .prepare("SELECT 1 FROM cask_invite WHERE fingerprint=? AND expires>?")
        .get(key, Date.now())
    );
  }
  allowsEmail(headers?: Headers) {
    return this.valid(this.linkKey(headers));
  }
  authorizePlex<T>(
    headers: Headers,
    id: number | undefined,
    registrationAllowed: boolean,
    create: () => Promise<T>,
  ) {
    const key =
      this.linkKey(headers) ??
      (id ? fingerprint("plex", String(id)) : undefined);
    if (key && this.valid(key)) return this.grant.run(key, create);
    if (!registrationAllowed || headers.has("x-cask-invitation"))
      this.invalid();
    return create();
  }
  // Consume at the final creation hook. The single conditional DELETE also
  // arbitrates between simultaneous claims and revocation during a Plex PIN.
  consume(headers?: Headers) {
    const key = this.grant.getStore() ?? this.linkKey(headers);
    if (!key) return false;
    const claimed = this.db
      .prepare("DELETE FROM cask_invite WHERE fingerprint=? AND expires>?")
      .run(key, Date.now());
    if (!claimed.changes) this.invalid();
    return true;
  }
  private invalid(): never {
    throw new APIError("FORBIDDEN", {
      message:
        "Ask your Cask administrator for a current invitation, or sign in locally to link Plex.",
    });
  }
}
