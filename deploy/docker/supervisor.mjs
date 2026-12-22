import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const mode = process.env.CASK_MODE ?? "all";
const config = process.env.CASK_CONFIG_DIR ?? "/config";
if (mode === "all" || mode === "web") {
  if (!process.env.BETTER_AUTH_SECRET) {
    const secretPath = join(config, "auth-secret");
    try {
      writeFileSync(secretPath, randomBytes(48).toString("base64url"), { mode: 0o600, flag: "wx" });
    } catch (error) {
      if (error.code !== "EEXIST") throw error;
    }
    process.env.BETTER_AUTH_SECRET = readFileSync(secretPath, "utf8").trim();
  }
}

const children = [];
function start(path, args = [], env = {}) {
  const child = spawn(path,args,{stdio:"inherit",env:{...process.env,...env}});
  const state = {child,closed:false};
  children.push(state);
  return state;
}
if (mode === "all" || mode === "web") {
  start("node", ["/opt/cask/web/server.js"], {
    HOSTNAME: process.env.CASK_WEB_BIND_ADDRESS ?? (mode === "web" ? "0.0.0.0" : "127.0.0.1"),
    PORT: process.env.CASK_WEB_PORT ?? "3000",
  });
}
if (mode === "all") start("/usr/local/bin/cask");
if (mode === "api") start("/usr/local/bin/cask-api");
if (mode === "catalog") start("/usr/local/bin/cask-catalog", [], {
  CASK_CATALOG_ADDR: process.env.CASK_CATALOG_ADDR ?? ":8081",
});
if (mode === "acquisition") start("/usr/local/bin/cask-acquisition", [], { CASK_ACQUISITION_ADDR: process.env.CASK_ACQUISITION_ADDR ?? ":8084" });
if (mode === "notifications") start("/usr/local/bin/cask-notifications", [], { CASK_NOTIFICATIONS_ADDR: process.env.CASK_NOTIFICATIONS_ADDR ?? ":8083" });
if (mode === "discovery") start("/usr/local/bin/cask-discovery", [], { CASK_DISCOVERY_ADDR: process.env.CASK_DISCOVERY_ADDR ?? ":8082" });
if (children.length === 0) throw new Error(`Unsupported CASK_MODE: ${mode}`);

let stopping = false;
let exitCode = 0;
let deadline;
function finish() {
  if (stopping && children.every(({closed}) => closed)) {
    clearTimeout(deadline);
    process.exit(exitCode);
  }
}
function stop(code) {
  if (stopping) return;
  stopping = true;
  exitCode = code;
  for (const {child,closed} of children) if (!closed) child.kill("SIGTERM");
  deadline = setTimeout(() => {
    for (const {child,closed} of children) if (!closed) child.kill("SIGKILL");
    process.exit(exitCode || 1);
  }, 10000);
  finish();
}
process.on("SIGINT", () => stop(0));
process.on("SIGTERM", () => stop(0));
for (const state of children) {
  state.child.on("error", error => {console.error(error);stop(1);});
  state.child.on("close", () => {
    state.closed = true;
    if (!stopping) stop(1);
    finish();
  });
}
