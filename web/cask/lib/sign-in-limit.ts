import { createHmac, randomBytes } from "node:crypto";

// Better Auth already limits requests per address. A second, process-local
// bucket limits email sign-ins for the same account across different clients.
// Never look up the account or retain its email in the limiter.
export function emailSignInLimit() {
  const key = randomBytes(32);
  const buckets = new Map<string, { until: number; attempts: number }>();
  return (email: string, now = Date.now()) => {
    const id = createHmac("sha256", key)
      .update(email.trim().toLowerCase())
      .digest("hex");
    const bucket = buckets.get(id);
    if (bucket && now < bucket.until) {
      if (bucket.attempts >= 12) return false;
      bucket.attempts++;
      return true;
    }
    // Entries are ordered by window start. Bound memory even when the
    // supplied addresses are all distinct.
    buckets.delete(id);
    if (buckets.size >= 4096) {
      const oldest = buckets.keys().next();
      if (!oldest.done) buckets.delete(oldest.value);
    }
    buckets.set(id, { until: now + 60_000, attempts: 1 });
    return true;
  };
}
