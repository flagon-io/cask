import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const config = process.env.CASK_CONFIG_DIR ?? "/config";
const path = join(config, "auth-secret");
if (!process.env.BETTER_AUTH_SECRET) {
  try {
    writeFileSync(path, randomBytes(48).toString("base64url"), { mode: 0o600, flag: "wx" });
  } catch (error) {
    if (error.code !== "EEXIST") throw error;
  }
  process.env.BETTER_AUTH_SECRET = readFileSync(path, "utf8").trim();
}

const mode = process.env.CASK_MODE ?? "all";
const options = { stdio: "inherit", env: process.env };
const children = [];
if (mode === "all" || mode === "web") children.push(spawn("node", ["/opt/cask/web/server.js"], options));
if (mode === "all") children.push(spawn("/usr/local/bin/cask", [], options));
if (mode === "api") children.push(spawn("/usr/local/bin/cask-api", [], options));
if (mode === "catalog") children.push(spawn("/usr/local/bin/cask-catalog", [], options));
if (children.length === 0) throw new Error(`Unsupported CASK_MODE: ${mode}`);
let stopping = false;
function stop(code) {
  if (stopping) return;
  stopping = true;
  for (const child of children) child.kill("SIGTERM");
  const timeout = setTimeout(() => {
    for (const child of children) child.kill("SIGKILL");
  }, 10000);
  const finish = () => {
    if (children.every((child) => child.exitCode !== null || child.signalCode !== null)) {
      clearTimeout(timeout);
      process.exit(code);
    }
  };
  for (const child of children) child.once("exit", finish);
  finish();
}
process.on("SIGINT", () => stop(0));
process.on("SIGTERM", () => stop(0));
for (const child of children) {
  child.on("error", (error) => { console.error(error); stop(1); });
  child.on("exit", () => stop(1));
}
