# Household access and requests

[Quick start](../README.md#quick-start) · [Discover media](discovery.md) · [Notifications](notifications.md)

- [Plex sign-in and server setup](#plex-sign-in-and-server-setup)
- [Invite your household](#invite-your-household)
- [Review household access](#review-household-access)
- [Sign in with Jellyfin or Emby](#sign-in-with-jellyfin-or-emby)
- [Request permissions](#request-permissions)
- [Standard and 4K requests](#standard-and-4k-requests)

## Plex sign-in and server setup

No Plex developer registration, OAuth client secret or pasted token is needed for the hosted flow. Use the same browser origin as `CASK_BASE_URL`.

- **New installation** — enter the setup code, select **Sign in with Plex** and approve in Plex. Cask creates the single owner automatically. No password, email form or Plex server connection is required. The setup code prevents a visitor claiming an unconfigured server. To start locally instead, choose **Use email and password**.
- **Existing account** — sign in with your password, select your avatar and choose **Link Plex account**. If a Plex server is already connected, the same action appears in **Settings → Media connections → Plex sign-in**. Approve the personal account you want to use. Your role, requests and playback history stay with your existing Cask account.
- **Library works but sign-in fails** — a server token gives Cask access to media. It cannot identify the person signing in. If Cask says the Plex account is unlinked, sign in with your password. Account settings will open so you can link Plex. If sign-in is already enabled, check which account is active in Plex Web before approving again. Cask never links accounts by matching email addresses.
- **Optional password** — within 15 minutes of signing in with Plex, select your avatar → **Add a password**. Sign in with Plex again if needed. Your Plex email becomes your local login and Plex remains available.
- **Playback server** — as an administrator, open **Settings → Media connections → Plex**. Approve discovery and choose an owned server. To enable personal sign-in during the same approval, check **Also enable Plex sign-in** before choosing the address. Review the Plex name and Cask email first. Leave the box unchecked for library access alone. Manual server tokens never enable sign-in. If the current Plex resource list has no usable addresses, Cask checks the original XML feed with the same ownership and security rules. Cask lists secure addresses first. If Plex advertises a private IPv4 address and permits HTTP, you can explicitly confirm that address on a trusted home network. Cask checks the server identity before sending the credential. HTTP is unencrypted. For custom addresses, use **Add connection** and supply a server token manually.

Plex authorizations expire after five minutes and are tied to the browser and session that started them. Keep the original tab open. Restarting Cask cancels pending attempts. Login tokens are discarded after identity verification. Protect `/config` and use HTTPS on untrusted networks. The TMDB read token is still needed for discovery.

## Invite your household

Keep `CASK_ALLOW_SIGNUP=false` and set `CASK_BASE_URL` to a trusted HTTPS address your guests can reach. In Unraid, this setting is **Public base URL**. In Compose, add it to `.env` and run `docker compose up -d`. Open **Settings → Members → Invite member** as an administrator. If you see **Invites only work on this device**, expand the notice before sharing. A guest opening a `localhost` link on their phone would connect to their own phone.

- **Choose from Plex** asks Plex for a fresh authorization to list shared accounts. Select **Invite** beside the person. Send them the ordinary Cask address. They choose **Sign in with Plex** with that account. An invitation checks the numeric Plex ID returned by Plex, never a matching name or email. Managed profiles without independent sign-in are unsupported.
- **Create invite link** makes a private single-use link. The label helps you identify the invitation. Anyone holding the link can accept it, so share it privately and copy it before leaving. The recipient can sign in with Plex or choose **Use email and password**. Cask does not send messages on your behalf.

Both invitations expire after seven days. **Revoke** cancels an unused invitation. An accepted invitation creates a member under your default request policy. In **Members**, search by name or email and select a person to see sign-in methods, library and playback access, and join date. Customize request approvals and rolling limits there or choose **Use default** to restore the household policy. **Request defaults** opens the shared policy editor. Review unclaimed invites in **Invitations**. Local playback permissions remain separate. Removing a Plex share does not delete an existing Cask account.

## Review household access

The owner can use **Invite member > Choose from Plex** with their linked Plex account to compare current shares with linked Cask members. Review anyone marked **No longer listed**. A member linked before this feature may need to sign in with Plex once before Cask can compare their ID. An unavailable share list never changes access.

Open a member in **Members**, select **Suspend access** and confirm. Cask ends their sessions and blocks new sign-ins through every method. An issued API token can last up to five minutes. Requests, policies, files and upstream accounts stay intact. **Restore access** permits a fresh sign-in. The owner cannot be suspended.

## Sign in with Jellyfin or Emby

Set `CASK_JELLYFIN_SIGN_IN_URL` or `CASK_EMBY_SIGN_IN_URL` to a trusted HTTPS server root, including any reverse proxy prefix. Use the web service in split installations. Cask must also use HTTPS or a loopback address. These settings are independent of library connections and disabled by default.

1. Accept an invitation or sign in with an existing Cask account. Open **Account > Sign-in methods** and choose **Link Jellyfin** or **Link Emby**.
2. Enter your own server username and password. Cask verifies them with the configured server and requests logout of the temporary session. Cask stores the link using the server address, server ID and user ID. It does not save the provider password or access token.
3. At the next sign-in, choose the linked server. Passwordless and disabled server users cannot sign in this way. A renamed user can sign in with the same server ID and user ID. Keep a separate sign-in method for outages or a changed server address.

Losing access to a media server blocks that sign-in method on the next attempt. Suspend the member to close existing sessions and disable other sign-in methods.

## Request permissions

Open **Permissions** as an administrator. New installations automatically approve both temporary streams and download requests, including administrator requests. This does not enable public signup, grant playback access, connect a source or enable a download client. Choose **Approval required**, **Automatic approval**, or **Requests disabled** independently for streams and downloads. Under **Members**, select a person and set **Stream approval** or **Request approval**. Stream-only overrides can inherit later changes to the household download default.

Set `CASK_INITIAL_APPROVAL=approval_required` before first launch to start with manual review. Existing saved policies remain unchanged. Older installations keep previously authorized download previews and must select a temporary stream policy to enable the new flow. Review [traffic routing](vpn.md) and [temporary storage](torrent.md) before enabling a client.

In **Settings → Permissions**, enable **Set limits per member** to cap movies and series over a rolling window of 1–365 days. Zero is unlimited. An account override inherits both limits unless you enable **Customize request limits**. Administrators are exempt. Pending and approved titles count from the time of the original request. Cancellation or decline frees a slot. Collections skip existing titles and require enough room for all remaining movies. Members can check usage and the next available slot in **Requests**.

Use exact Better Auth account IDs to add member-specific overrides, either from the member's Requests page or directly from the administrator review queue. Overrides do not grant administrator or catalog access. Changes are enforced by Go on every request and affect new submissions, not existing request decisions. Review the queue by status; automatic approvals are explicitly labeled.

## Standard and 4K requests

1. In **Settings → Permissions**, enable **Separate standard and 4K requests**. Choose the default for each and save. For example, allow automatic approval for standard and disable 4K by default.
2. In **Members**, open a member and choose **Approval required** for 4K to let that person ask for it. Saving an individual 4K override also saves the current standard setting. Choose **Use default** under standard to clear both overrides.
3. In **Discover**, choose the request quality on a movie or series. The choice also applies to a collection or batch of seasons. Check **Requests** for the quality before approving.
4. For automatic downloads, enable the resolutions you want in the [movie or series rule](automation.md). Cask limits the rule to 720p and 1080p for standard or 2160p for 4K. If the rule contains no eligible resolution, review the rule before approving. These requests require native fulfillment. Disable delegation for that media type before using them.

Each member shares one set of limits across both qualities. The existing duplicate checks still apply, so this setting does not create two copies of a title. Requests submitted before enabling the split keep their original behavior. Older clients that omit the quality submit standard requests while the split is enabled. Disabling the split clears the 4K overrides for future submissions.

### Test with a disposable installation

Build the local image and run the isolated browser test from the repository root.

```sh
docker build -t cask:local .
docker build --output=type=cacheonly --target deluge-household-quality -f tests/transfer-browser.Dockerfile .
```

The test uses two accounts, a fixture indexer, a local Deluge daemon and generated videos. It checks the denied request, member override, owner approval, transfer recovery after a restart, and 2160p playback when a more popular 1080p release is also available.
