const mode = process.env.CASK_MODE ?? "all";
const checks = mode === "acquisition"
  ? ["http://127.0.0.1:8084/healthz"]
  : mode === "notifications"
  ? ["http://127.0.0.1:8083/healthz"]
  : mode === "discovery"
  ? ["http://127.0.0.1:8082/healthz"]
  : mode === "catalog"
  ? ["http://127.0.0.1:8081/healthz"]
  : mode === "web"
    ? ["http://127.0.0.1:3000/api/auth/get-session"]
    : ["http://127.0.0.1:8080/healthz", "http://127.0.0.1:8080/api/auth/get-session"];
try {
  const responses = await Promise.all(checks.map(url => fetch(url, {signal:AbortSignal.timeout(3500)})));
  process.exit(responses.every(r => r.ok) ? 0 : 1);
} catch { process.exit(1); }
