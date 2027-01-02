import { emailSignInLimit } from "./sign-in-limit";
import { mediaAuth, signInServers } from "./media-auth";
import { Household } from "./household";
import { plexAuth } from "./plex";
import { betterAuth } from "better-auth";
import { MIN_PASSWORD_LENGTH } from "./password-policy";
import { APIError, createAuthMiddleware } from "better-auth/api";
import { getMigrations } from "better-auth/db/migration";
import { jwt } from "better-auth/plugins";
import { DatabaseSync } from "node:sqlite";
import {
  mkdirSync,
  chmodSync,
  readFileSync,
  writeFileSync,
  unlinkSync,
} from "node:fs";
import { join } from "node:path";
import { randomBytes, timingSafeEqual } from "node:crypto";

async function initializeAuth() {
  const dataDir = process.env.CASK_CONFIG_DIR ?? "./.cask";
  const secret = process.env.BETTER_AUTH_SECRET;
  if (!secret || secret.length < 32) {
    throw new Error("BETTER_AUTH_SECRET must contain at least 32 characters");
  }
  mkdirSync(dataDir, { recursive: true, mode: 0o700 });
  const dbPath = join(dataDir, "auth.sqlite");
  const database = new DatabaseSync(dbPath);
  chmodSync(dbPath, 0o600);
  database.exec(
    "PRAGMA journal_mode = WAL; PRAGMA busy_timeout = 5000; PRAGMA foreign_keys = ON;",
  );
  const baseURL = process.env.CASK_BASE_URL ?? "http://localhost:8080";
  const household = new Household(database, new URL(baseURL).origin);
  const setupPath = join(dataDir, "setup-token");
  const registrationAllowed = process.env.CASK_ALLOW_SIGNUP === "true";
  function setupRequired() {
    return !database.prepare('SELECT 1 FROM "user" LIMIT 1').get();
  }
  function validSetupToken(headers?: Headers) {
    const supplied = headers?.get("x-cask-setup-token") ?? "";
    if (supplied.length > 256) return false;
    try {
      const expected = readFileSync(setupPath, "utf8").trim();
      const a = Buffer.from(supplied);
      const b = Buffer.from(expected);
      return b.length >= 32 && a.length === b.length && timingSafeEqual(a, b);
    } catch {
      return false;
    }
  }
  const tokens = jwt({
    jwks: { keyPairConfig: { alg: "EdDSA", crv: "Ed25519" } },
    jwt: {
      issuer: baseURL,
      audience: "cask-api",
      expirationTime: "5m",
      definePayload: ({ user }) => {
        household.requireActive(user.id);
        const row = database
          .prepare('SELECT "caskRole" FROM "user" WHERE "id" = ?')
          .get(user.id);
        return { caskRole: row?.caskRole === "owner" ? "owner" : "member" };
      },
    },
  });
  const allowEmailAttempt = emailSignInLimit();
  const auth = betterAuth({
    database,
    secret,
    baseURL,
    emailAndPassword: { enabled: true, minPasswordLength: MIN_PASSWORD_LENGTH },
    user: {
      additionalFields: {
        caskRole: {
          type: "string",
          required: false,
          defaultValue: "member",
          input: false,
          returned: false,
        },
      },
    },
    hooks: {
      before: createAuthMiddleware(async (ctx) => {
        if (
          ctx.path === "/sign-in/email" &&
          typeof ctx.body?.email === "string" &&
          !allowEmailAttempt(ctx.body.email)
        ) {
          throw new APIError("TOO_MANY_REQUESTS", {
            message: "Too many sign-in attempts. Try again in a minute.",
          });
        }
        if (ctx.path !== "/sign-up/email") return;
        if (setupRequired()) {
          if (!validSetupToken(ctx.headers))
            throw new APIError("FORBIDDEN", {
              message: "A valid setup code is required.",
            });
        } else if (
          ctx.headers?.has("x-cask-setup-token") ||
          (!registrationAllowed && !household.allowsEmail(ctx.headers))
        ) {
          throw new APIError("FORBIDDEN", {
            message:
              "Account registration is disabled or setup has already completed.",
          });
        }
      }),
    },
    databaseHooks: {
      session: { create: { before: async session => {
        household.requireActive(session.userId);
        return { data: session };
      } } },
      user: {
        create: {
          // This second check is made at creation time, not just at HTTP entry.
          // The unique partial index below is the final concurrency guard.
          before: async (user, ctx) => {
            if (setupRequired()) {
              if (!validSetupToken(ctx?.headers))
                throw new APIError("FORBIDDEN", {
                  message: "A valid setup code is required.",
                });
              return { data: { ...user, caskRole: "owner" } };
            }
            if (
              ctx?.headers?.has("x-cask-setup-token") ||
              (!household.consume(ctx?.headers) && !registrationAllowed)
            )
              throw new APIError("FORBIDDEN", {
                message:
                  "Account registration is disabled or setup has already completed.",
              });
            return { data: { ...user, caskRole: "member" } };
          },
          after: async (user) => {
            if (user.caskRole === "owner") {
              try {
                unlinkSync(setupPath);
              } catch {
                /* The used token cannot create another owner. */
              }
            }
          },
        },
      },
    },
    plugins: [
      tokens,
      mediaAuth(baseURL),
      plexAuth({
        household,
        baseURL,
        secret,
        registrationAllowed,
        setupRequired,
        validSetupToken,
        jwt: tokens.options,
      }),
    ],
  });
  const migration = await getMigrations(auth.options);
  await migration.runMigrations();
  database.exec(
    'CREATE UNIQUE INDEX IF NOT EXISTS cask_single_owner ON "user" ("caskRole") WHERE "caskRole" = \'owner\'',
  );
  database.exec(
    "CREATE UNIQUE INDEX IF NOT EXISTS cask_plex_identity ON account(accountId) WHERE providerId='plex'",
  );
  database.exec(
    "CREATE UNIQUE INDEX IF NOT EXISTS cask_plex_user ON account(userId) WHERE providerId='plex'",
  );
  database.exec(`
    CREATE UNIQUE INDEX IF NOT EXISTS cask_media_identity ON account(providerId, accountId) WHERE providerId IN ('jellyfin','emby');
    CREATE UNIQUE INDEX IF NOT EXISTS cask_media_link ON account(providerId, userId) WHERE providerId IN ('jellyfin','emby');
    CREATE TRIGGER IF NOT EXISTS cask_active_session BEFORE INSERT ON "session"
      WHEN EXISTS(SELECT 1 FROM cask_access WHERE subject=NEW.userId AND suspended=1)
      BEGIN SELECT RAISE(ABORT,'Account unavailable'); END;
  `);
  // Existing databases are intentionally not silently promoted. Operators can
  // explicitly delegate administration to their existing subject ID.
  if (setupRequired()) {
    try {
      writeFileSync(setupPath, randomBytes(32).toString("base64url"), {
        mode: 0o600,
        flag: "wx",
      });
    } catch (error) {
      if ((error as NodeJS.ErrnoException).code !== "EEXIST") throw error;
    }
  }
  return {
    auth,
    setupStatus: () => ({
      setupRequired: setupRequired(),
      signInServers: signInServers(baseURL),
      registrationAllowed,
    }),
  };
}

let instance: ReturnType<typeof initializeAuth> | undefined;
function getContext() {
  return (instance ??= initializeAuth());
}
export async function getAuth() {
  return (await getContext()).auth;
}
export async function getSetupStatus() {
  return (await getContext()).setupStatus();
}
