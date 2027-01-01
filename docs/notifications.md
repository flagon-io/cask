# Notification delivery

[Quick start](../README.md#quick-start) · [Request discussions](discovery.md#availability-and-request-discussions) · [System health](recovery.md#system-health)

## Notifications

**Personal alerts.** Under **Requests > My request alerts**, choose events for your own requests, save, then enable this browser. Each account can subscribe up to eight browsers. Use HTTPS or localhost and allow browser notifications. Only the event label appears on the lock screen. Open the notification to see Requests after signing in. Uncheck all events and save to stop alerts everywhere, or remove one browser before sharing a device. A push already accepted by a provider can still arrive. Push support requires a compatible browser and a supported push service (Google, Mozilla, Apple or Microsoft). Set `CASK_WEB_PUSH_CONTACT` to the operator email or HTTPS contact URL in Compose. Browser endpoints, subscription keys and the generated VAPID private key are sensitive notification state.

**Health and failures.** Choose **Request failure or stall**, **Wanted failure or stall**, **Service unavailable** or **Service restored** on an administrator destination. Media filters apply to title events. Notifications checks Catalog, Discovery, Acquisition and Notifications about once a minute, retaining the latest 240 observations under **System health**. The first failed check and subsequent state changes trigger subscribed alerts. No observations are made while Notifications is offline.

**Plex availability.** The same two service events include each configured Plex connection. Catalog checks the authenticated library list with a two-second timeout. A timeout, rejected token or invalid response means Cask cannot reach that library. Use a recognizable, non-sensitive connection name because it appears in alerts. Repeated failures stay in history without sending duplicate alerts. A failed Catalog check records no Plex sample. Recovery means the library list responded again. It does not verify every file or a viewer’s own Plex sign-in.

**Transfer access.** In **Requests**, an administrator can open **View transfer** for the affected torrent to see its exact download client and progress. Members do not receive this link or access to the client list.

**Delivery history.** Select **Replay event** and confirm to requeue a delivered event to its original, unchanged destination. The new record links to the original. Webhooks retain their CloudEvent ID, so receivers that deduplicate can ignore the replay. Failed deliveries use **Retry delivery**.

Open **Notifications** as an administrator. Select Discord or Slack for incoming webhooks, Telegram for a bot and numeric chat ID, Pushbullet for account-wide notes, Pushover for an application token and user or group key, or ntfy.sh for an anonymous topic. Anyone with the ntfy topic can read it. Use a long random value and avoid it for private media. Subscribe to pending review, approval, decline or cancellation events. Each destination can receive movies, series or both. You can restrict approval notices to manual or automatic decisions without filtering the other selected events. Click **Send test** and check the delivery history for confirmation. A test is queued, not sent synchronously. Up to 16 distinct destinations are supported.

For **Email**, choose your SMTP host, a verified sender address and a single recipient. Cask supports Gmail, Yahoo, iCloud, Fastmail, SendGrid, Mailgun and Brevo submission hosts with SMTP PLAIN authentication over verified TLS. Use STARTTLS on port 587 or implicit TLS on 465 according to your provider. Use an app password where required. The username, password and addresses are write-only. Create a fresh destination to change hosts. Test messages use the same queue as request updates.

For **Gotify** and **Webhook**, add named receivers to the Compose `.env` file. With split services this setting goes to the notifications service. Recreate the container after a change.

```dotenv
CASK_NOTIFICATION_ENDPOINTS='{"home":{"provider":"gotify","url":"https://push.example.com/message"},"jobs":{"provider":"webhook","url":"https://events.example.com/cask"}}'
```

Choose the receiver by name in Notifications and enter a Gotify application token or webhook bearer token (8–256 characters). Up to 32 HTTPS receivers are supported. Credentials stay bound to the exact configured URL. If that URL changes, remove and recreate its destination. The service checks the binding before each send, including retries, and never follows redirects.

Gotify uses priority 5. Generic webhooks receive JSON with binary-mode CloudEvents headers, including `Ce-Id`, `Ce-Type`, `Ce-Time`, `Ce-Source` and `Ce-Specversion`. Verify the Authorization bearer token and deduplicate by source and event ID. Request events carry the [request payload](events/request.v1.json). A `request.failed` event carries the approved decision. A `monitor.failed` event uses a monitor UUID and the status `failed`. Health events use the source `/notifications` and a service name as the subject. Health and test events contain only a title. Respond with HTTP 2xx to acknowledge.

Select **Movie imported** to notify a destination when Cask publishes an approved movie request to the library. Existing destinations keep their subscriptions. Direct monitors, delegated requests and failed imports do not send this event. An import can finish before the next library refresh. Browser playback also depends on the viewer's permissions and codec support.

Request decisions and completed imports commit together with their respective outbox entries. Notifications are dispatched asynchronously. Temporary failures retry with exponential backoff and jitter, and Discord rate limits are respected. Failed deliveries appear in the history and can be retried when the destination is unchanged. Invalidated Discord webhooks disable their destination, avoiding repeated unauthorized calls. Editing or removing a destination cancels queued deliveries. An already-started network call may still complete. New subscriptions do not backfill historic requests.

Cask transmits the media title, event type, time and event ID to Discord, not account IDs, emails, local paths, or account tokens. Provider credentials and recipient keys are write-only and persisted with mode 0600 in `/config/notifications/state.json`. Protect and back up the configuration directory. Only built-in providers and operator-configured receivers are accepted; redirects are not followed. Delivery is **at least once**: if Discord accepts a message before Cask can persist its acknowledgement, a repeated message is possible. Discord does not offer an idempotency key for ordinary incoming webhooks.

The queue is bounded to 2,000 pending deliveries, with 250 retained terminal records and 25,000 deduplication receipts. If the delivery queue is full, request events remain in discovery's durable outbox. Its count is shown independently in Notifications. The service is single-instance per state directory. The Discord transport fixture override is for trusted operators running tests only. Leave `CASK_DISCORD_FIXTURE_URL` unset in real deployments.
