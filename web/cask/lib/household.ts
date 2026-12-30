import { AsyncLocalStorage } from "node:async_hooks";
import { createHash, randomBytes, randomUUIDv7 } from "node:crypto";
import type { DatabaseSync } from "node:sqlite";
import { APIError } from "better-auth/api";
import { readPlexXML } from "./plex-xml";

export function plexLinkRequired(): never {
  throw new APIError("FORBIDDEN", {
    code: "PLEX_LINK_REQUIRED",
    message:
      "This Plex account isn’t linked. Sign in below to open Account settings and link Plex. New here? Ask for an invitation.",
  });
}

export type PlexPerson = { id: string; name: string };

// Plex's shared-user endpoint, also used by Seerr, identifies a share by
// numeric Plex ID. An email or display name never authorizes a sign-in.
export async function sharedPeople(token: string, clientID: string) {
  const people = new Map<string, PlexPerson>();
  let root = false;
  await readPlexXML("users", token, clientID, (parser) => {
    parser.on("opentag", ({ name, attributes: a }) => {
      if (!root) {
        if (name !== "MediaContainer") throw Error();
        root = true;
      }
      if (
        name !== "User" ||
        !/^[1-9]\d{0,15}$/.test(a.id) ||
        a.restricted === "1" ||
        a.restricted === "true"
      )
        return;
      const display = (a.username || a.title || "").trim();
      if (people.size >= 1000) throw Error();
      if (display)
        people.set(a.id, { id: a.id, name: display.slice(0, 128) });
    });
  });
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
   fingerprint TEXT UNIQUE NOT NULL, created_by TEXT NOT NULL, expires INTEGER NOT NULL);
   CREATE TABLE IF NOT EXISTS cask_access(subject TEXT PRIMARY KEY,revision INTEGER NOT NULL,suspended INTEGER NOT NULL);
   CREATE TABLE IF NOT EXISTS cask_plex_share(uuid TEXT PRIMARY KEY,person TEXT NOT NULL)`);
  }
  requireActive(subject: string) {
    if (this.db.prepare("SELECT 1 FROM cask_access WHERE subject=? AND suspended=1").get(subject))
      throw new APIError("FORBIDDEN", { message: "This Cask account is suspended. Contact the owner." });
  }
  owner(subject: string) {
    return !!this.db.prepare("SELECT 1 FROM user WHERE id=? AND caskRole='owner'").get(subject);
  }
  recordPlex(uuid: string, id?: number) {
    if (!id || !Number.isSafeInteger(id)) return;
    this.db.prepare("INSERT INTO cask_plex_share(uuid,person) VALUES(?,?) ON CONFLICT(uuid) DO UPDATE SET person=excluded.person")
      .run(uuid, fingerprint("plex", String(id)));
  }
  review(subject: string, uuid: string, people: PlexPerson[]) {
    if (!this.owner(subject) || !this.db.prepare("SELECT 1 FROM account WHERE userId=? AND providerId='plex' AND accountId=?").get(subject,uuid)) return;
    const shared = new Set(people.map(p => fingerprint("plex",p.id)));
    return this.db.prepare(`SELECT u.id,u.name,p.person,coalesce(c.suspended,0) AS suspended
      FROM user u JOIN account a ON a.userId=u.id AND a.providerId='plex'
      LEFT JOIN cask_plex_share p ON p.uuid=a.accountId LEFT JOIN cask_access c ON c.subject=u.id
      WHERE u.caskRole='member' ORDER BY u.name LIMIT 1000`).all().map(r => ({
        id:r.id, name:r.name, suspended:!!r.suspended,
        sharing: !r.person ? "unknown" : shared.has(String(r.person)) ? "shared" : "missing",
      }));
  }
  setSuspended(owner: string, input: {subject:string; suspended:boolean; revision:number}) {
    if (!this.owner(owner) || owner === input.subject)
      throw new APIError("FORBIDDEN", { message: "Only the owner can manage member access." });
    this.db.exec("BEGIN IMMEDIATE");
    try {
      const row = this.db.prepare(`SELECT coalesce(c.revision,0) AS revision,coalesce(c.suspended,0) AS suspended
        FROM user u LEFT JOIN cask_access c ON c.subject=u.id WHERE u.id=? AND u.caskRole='member'`).get(input.subject);
      if (!row || (row.revision !== input.revision && !!row.suspended !== input.suspended))
        throw new APIError("CONFLICT", { message: "Member access changed. Refresh Members before trying again." });
      if (!!row.suspended !== input.suspended) {
        this.db.prepare(`INSERT INTO cask_access(subject,revision,suspended) VALUES(?,1,?)
          ON CONFLICT(subject) DO UPDATE SET revision=revision+1,suspended=excluded.suspended`)
          .run(input.subject,Number(input.suspended));
        this.db.prepare('DELETE FROM "session" WHERE userId=?').run(input.subject);
      }
      this.db.exec("COMMIT");
    } catch (error) {
      this.db.exec("ROLLBACK");
      throw error;
    }
  }
  private pending() {
    this.db.prepare("DELETE FROM cask_invite WHERE expires<=?").run(Date.now());
    return this.db
      .prepare(
        "SELECT id,kind,label,expires FROM cask_invite ORDER BY expires DESC",
      )
      .all();
  }
  requesterNames(ids: string[]) {
    const params = ids.map(() => "?").join(",");
    return this.db.prepare(`SELECT id,name FROM "user" WHERE id IN (${params})`).all(...ids);
  }

  directory(query: string, cursor: string, viewer: string) {
    const rows = this.db
      .prepare(
        `
      SELECT u.id,u.name,u.email,u.createdAt AS joined,
        coalesce(c.suspended,0) AS suspended,coalesce(c.revision,0) AS revision,
        EXISTS(SELECT 1 FROM account a WHERE a.userId=u.id AND a.providerId='jellyfin') AS jellyfin,
        EXISTS(SELECT 1 FROM account a WHERE a.userId=u.id AND a.providerId='emby') AS emby,
        CASE WHEN u.caskRole='owner' THEN 'owner' ELSE 'member' END AS role,
        EXISTS(SELECT 1 FROM account a WHERE a.userId=u.id AND a.providerId='plex') AS plex,
        EXISTS(SELECT 1 FROM account a WHERE a.userId=u.id AND a.providerId='credential') AS credential
      FROM "user" u LEFT JOIN cask_access c ON c.subject=u.id
      WHERE (instr(lower(u.name),lower(?))>0 OR instr(lower(u.email),lower(?))>0)
        AND (?='' OR (u.createdAt,u.id)<(SELECT createdAt,id FROM "user" WHERE id=?))
      ORDER BY u.createdAt DESC,u.id DESC LIMIT 26
    `,
      )
      .all(query, query, cursor, cursor);
    return {
      address: this.base,
      pending: this.pending(),
      can_suspend: this.owner(viewer),
      total: this.db.prepare('SELECT count(*) AS n FROM "user"').get()?.n ?? 0,
      next: rows.length > 25 ? rows[24].id : undefined,
      members: rows
        .slice(0, 25)
        .map((row) => ({
          ...row,
          plex: !!row.plex,
          jellyfin: !!row.jellyfin,
          emby: !!row.emby,
          suspended: !!row.suspended,
          credential: !!row.credential,
        })),
    };
  }
  list() {
    return {
      address: this.base,
      pending: this.pending(),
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
    if (this.pending().length >= 200)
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
    if (headers.has("x-cask-invitation")) this.invalid();
    if (!registrationAllowed) plexLinkRequired();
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
