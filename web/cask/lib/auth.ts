import { betterAuth } from "better-auth";
import { getMigrations } from "better-auth/db/migration";
import { jwt } from "better-auth/plugins";
import { DatabaseSync } from "node:sqlite";
import { mkdirSync } from "node:fs";
import { join } from "node:path";

async function initializeAuth() {
  const dataDir = process.env.CASK_CONFIG_DIR ?? "./.cask";
  const secret = process.env.BETTER_AUTH_SECRET;
  if (!secret || secret.length < 32) {
    throw new Error("BETTER_AUTH_SECRET must contain at least 32 characters");
  }
  mkdirSync(dataDir, { recursive: true, mode: 0o700 });
  const database = new DatabaseSync(join(dataDir, "auth.sqlite"));
  database.exec("PRAGMA journal_mode = WAL; PRAGMA busy_timeout = 5000; PRAGMA foreign_keys = ON;");
  const baseURL = process.env.CASK_BASE_URL ?? "http://localhost:8080";
  const auth = betterAuth({
    database,
    secret,
    baseURL,
    emailAndPassword: {
      enabled: true,
      disableSignUp: process.env.CASK_ALLOW_SIGNUP !== "true",
    },
    plugins: [jwt({
      jwks: { keyPairConfig: { alg: "EdDSA", crv: "Ed25519" } },
      jwt: { issuer: baseURL, audience: "cask-api", expirationTime: "5m", definePayload: () => ({}) },
    })],
  });
  const migration = await getMigrations(auth.options);
  await migration.runMigrations();
  return auth;
}

let instance: ReturnType<typeof initializeAuth> | undefined;
export function getAuth() {
  return instance ??= initializeAuth();
}
