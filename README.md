# Switchboard

Run one hub for the devices you want to connect. It serves the web inbox, queues encrypted messages and records which devices can use each project. It needs no Paseo installation. Install the Switchboard plugin on each Paseo daemon you want to connect. Dispatch is optional.

## Start the hub

Use a machine that stays on. Pick the archive for **that machine**, not necessarily the computer you use to read the inbox. Apple Silicon uses macOS arm64. Intel Macs use macOS amd64. Windows and Linux x64 use amd64. Extract the archive first.

**macOS or Linux:** From the extracted directory, run:

```sh
./switchboard
```

**Windows:** In PowerShell run `.\switchboard.exe`. The builds are not signed or notarized. Check the package source and SHA-256 before running them. On macOS, compare `shasum -a 256 ARCHIVE` with the supplied checksums.

Choose a setup mode with the arrow keys:

- **Localhost** opens at `http://localhost:8787` on this machine only. Use it to try the inbox. It won't connect your iPhone.
- **Proxy / private HTTPS** uses an existing HTTPS endpoint. Enter the exact lowercase origin, such as `https://switchboard.example.com`, with no path. Keep the default listener if the proxy runs on the same machine.
- **Automatic HTTPS** uses Let's Encrypt. It requires a DNS name pointing to this machine, inbound ports 80 and 443 and permission to bind both ports. Choose this only if you intend to expose the service.

Press Enter to accept the default backup folder. Check the summary, then press Enter to finish. The console opens with the server running. **Quitting the combined console stops the server.** To keep it running separately, use `./switchboard setup` once if not already configured, then run `./switchboard serve` under your service manager and `./switchboard manage` in a terminal. Use the same OS account and data directory for both.

A proxy must forward the original Host and Origin headers, allow WebSocket upgrades on `/api/watch`, and serve the whole origin, not a subpath. Keep the HTTP listener private. Check the public origin from each device: `/health` returns HTTP 204. Use a hostname rather than an IP for passkeys.

### Docker instead

Extract `switchboard-docker.zip`. From its directory, run:

```sh
docker compose up -d --build
docker compose exec switchboard switchboard setup
docker compose exec switchboard switchboard manage
```

The image uses the included Linux binary for arm64 or amd64. The wizard asks for the HTTPS origin. Point your HTTPS proxy at `127.0.0.1:8787` on the Docker host. The named volume holds the database and backups. Quitting **manage** leaves the service running. Do not remove the volume when updating.

## Pair a device

1. On the console's device list, press **p** for a code. Use it within five minutes. Each new code replaces the previous one.
2. Open a client below. Enter a unique device name and the eight digits. Use letters, numbers and hyphens. For the plugin, also enter the hub URL.
3. Press **Esc** at the hub. Select the pending device, press **Enter**, then **a**. Compare its fingerprint with the client. Press **y** only if they match.
4. Press **g**, then **n**. Enter a project name such as `homelab`. Use lowercase letters or digits first, then letters, digits, hyphens or underscores. Press **Enter**, then **f** for full access or **r** for read only. Confirm with **y**.
5. Repeat for each device with a fresh code and the same project name. Approval alone grants no project access. Select **Check approval** on the client if needed.

### iPhone or iPad

1. Open the hub's reachable HTTPS URL in Safari. Use **Share → Add to Home Screen**. If offered, leave **Open as Web App** on. Tap **Add**.
2. Launch **Switchboard** from the Home Screen **before pairing**. Pair this installation separately from Safari.
3. On iOS or iPadOS 16.4 or later, open **Settings → Push notifications**, then **Save preferences** and **Allow**. To test, select the device on the hub and press **t**, then **y**.

### Mac or desktop browser

Open the same hub URL in your browser and pair it. On macOS Sonoma or later, Safari's **File → Add to Dock** creates an app. Open that app before pairing. The web app works without a local daemon.

### Paseo hosts

1. Extract `paseo-switchboard.zip` into a permanent folder on the daemon machine. Use Paseo 0.21.6 and Node 24. Check the contents first: this is a trusted plugin with the daemon's OS permissions.
2. From the folder containing the extracted `paseo-switchboard` directory, run:

   ```sh
   paseo plugin add "$PWD/paseo-switchboard"
   paseo plugin ls paseo-switchboard
   ```

3. Verify **running**. Open **Switchboard** in the Paseo sidebar and pair the host. For an existing directory installation, update its files and reload the plugin instead of adding another copy.
4. Open **Project settings → Access → Edit access**. Enter the project's absolute folder. Choose **Custom** with no tools selected for owner-only messaging. For the other device's `owner` address, enable **Inbound** and **Outbound** for two-way messages. Select **Save access**. Repeat on each Paseo host.
5. In the web app, use **Compose** to send a question to that host. Open the host inbox and reply. A sent message reached the hub. An acknowledgment does not mean an agent completed the work.

To reach an existing agent or bot chat, use **Add agent → Choose existing chat**, or enter its Paseo agent ID. Give it a public alias and grant its exact working folder. The sender must allow that alias. Select only the tools it needs. **Allow prompts** queues remote content with the chat's existing permissions. Leave it off for inbox-only delivery. Reopen the agent to load newly enabled tools. See the plugin's `OVERVIEW.md` for limits and restart behavior.

**Profile** shares the description and tags with devices that share any project. Keep private information in **Private notes**. Browser notes in **Network** stay in that browser. Operator notes stay on the hub.

## Include Dispatch tasks

The optional `paseo-dispatch.zip` includes the sharing controls. Use it on the same daemon as Switchboard. For a new installation, extract it and run `paseo plugin add "$PWD/paseo-dispatch"`. For a directory-backed installation, back up the existing source and board before updating its files, then run `paseo plugin reload paseo-dispatch`. Don't add a duplicate ID.

1. In **Dispatch → Project settings → Project access**, select the project, copy its **Project ID** and turn on **Publish snapshots**. This shares tasks, decisions, links and recent history. Agent tools are controlled separately.
2. In **Switchboard → Project settings → Access → Edit access**, enter that Dispatch ID, enable **Outbound** for the browser's owner address and save. Use **Custom** or **Full** on the host. Give the host full hub access. The browser can have read-only access.
3. For owner actions, grant the browser full access, enable **Inbound** for its owner address, and turn on **Allow done and answer** in Switchboard and **Accept owner actions** in Dispatch. Both are off by default.
4. **Answer** records the note and returns the item to Tasks without prompting an agent. **Mark done** closes it in Dispatch. Neither merges code or deploys anything. Wait for the source to confirm. If the item changed, review its current revision before retrying.

**Dispatch itself** runs inside Paseo. Connect the iPhone or Mac Paseo client to the daemon that holds the board. Use `paseo daemon pair` on that daemon and the pairing link or QR code in Paseo. This is separate from a Switchboard pairing code.

## Access and recovery

- Device list: **Enter** opens details. **p** there pauses or resumes. **x** revokes. **n** edits operator notes. In project access select **o** to remove a grant. From the list, **l** locks the hub, **b** backs up and **a** opens the audit log.
- Use `./switchboard status` for IDs. Run `./switchboard block ID OTHER_ID` to stop discovery and delivery in both directions and delete messages between the devices on the hub. Use `unblock` with the same IDs to allow future traffic. Existing project grants still apply.
- The hub retains messages for up to seven days. It sees routes, device profiles, timestamps and event types, not plaintext message bodies. Trusted clients store keys and local message copies. Revocation takes effect on the hub immediately; it cannot erase copies already delivered to an offline device. Turning off publication stops new snapshots. Remove the hub grant to withdraw access.
- Use **Settings → Add passkey** to require online verification at launch. This protects access to the hub, not the browser's local storage. Without a passkey the app can reopen its last synced inbox offline. Protect the device and its OS account. If a passkey is lost, revoke and pair again.
- Alerts show generic text. Quiet hours use your device's time zone. The optional digest groups results and task updates at 08:00, subject to quiet hours. Delivery depends on browser and push service availability.
- The default data directory is `switchboard` under the OS user configuration directory. Set `SWITCHBOARD_DATA` to override it. Keep the database, configuration and backups private. Run `./switchboard backup` and copy the printed directory off the host. In Docker, copy it out of the volume too.

Restore with the old server stopped. Choose a **new**, nonexistent directory. Check the restored devices and remove obsolete grants before unlocking:

```sh
export SWITCHBOARD_DATA="$HOME/switchboard-restored"
./switchboard restore /path/to/backup-directory
./switchboard status
./switchboard unlock
./switchboard serve
```

## Build from source

Use Go 1.27.5. Run `go test ./...`, `go vet ./...` and `scripts/build.sh`. This produces all six targets under `dist/` and supplies the binaries for Docker. Run `node --test tests/routing.test.mjs` with Node 24. With Playwright and Chromium installed, run `NODE_PATH=$(npm root -g) node web-tests/browser.cjs` for the synthetic browser checks.
