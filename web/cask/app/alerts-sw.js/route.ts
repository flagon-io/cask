// A push-only worker. Do not intercept requests or cache account data.
export function GET() {
  return new Response(
    `
self.addEventListener("push", event => {
  const data = event.data?.json();
  if (!data || typeof data.title !== "string") return;
  event.waitUntil(self.registration.showNotification("Cask", {
    body: data.title, tag: data.id
  }));
});
self.addEventListener("notificationclick", event => {
  event.notification.close();
  event.waitUntil(self.clients.openWindow("/#requests"));
});
`,
    {
      headers: {
        "Content-Type": "application/javascript",
        "Cache-Control": "no-cache",
      },
    },
  );
}
