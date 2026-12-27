import { createAuthClient } from "better-auth/react";
import { jwtClient } from "better-auth/client/plugins";

export const authClient = createAuthClient({
  plugins: [jwtClient()],
  fetchOptions: {
    onRequest(context) {
      const {url, method, signal} = context;
      if (method !== "GET" || !/\/(get-session|token)$/.test(String(url).split("?")[0])) return;
      const deadline = AbortSignal.timeout(8000);
      context.signal = signal ? AbortSignal.any([signal, deadline]) : deadline;
    },
  },
});
