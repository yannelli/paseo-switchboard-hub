# Switchboard

Run one hub for the devices you want to connect. It serves the web inbox, queues encrypted messages and records which devices can use each project. It needs no Paseo installation. Install the Switchboard plugin on each Paseo daemon you want to connect. Dispatch is optional. One [Dispatch ZIP](https://github.com/yannelli/paseo-dispatch/releases/latest/download/paseo-dispatch.zip) supports both [the private phone app](#install-dispatch-on-a-phone) and [per-project inbox snapshots](#switchboard-inbox-sharing). Neither is enabled by installing it.

## Guided setup

Run one command on the machine you want to set up. It downloads the latest kit, checks its SHA-256 and opens the wizard. Run it again to manage an installation.

**Windows PowerShell 5.1 or later**

```powershell
irm https://raw.githubusercontent.com/yannelli/paseo-switchboard-hub/main/setup.ps1 | iex
```

**macOS, Linux or Proxmox** (requires `curl` and `unzip`)

```sh
curl -fsSL https://raw.githubusercontent.com/yannelli/paseo-switchboard-hub/main/install.sh | sh
```

**Using the setup ZIP**

[Download the complete kit](https://github.com/yannelli/paseo-switchboard-hub/releases/latest/download/switchboard-setup.zip) and compare its SHA-256 with [SHA256SUMS](https://github.com/yannelli/paseo-switchboard-hub/releases/latest/download/SHA256SUMS). Extract the whole ZIP. Open the **switchboard** folder and run the file for your system.

| System | Install | Upgrade | Repair |
| --- | --- | --- | --- |
| Windows | `setup.cmd` | `upgrade.cmd` | `repair.cmd` |
| macOS | `setup.command` | `upgrade.command` | `repair.command` |
| Linux or Proxmox | `sh setup.sh` | `sh upgrade.sh` | `sh repair.sh` |

The launchers use the files in that kit. On Windows the CMD files run the native executable without PowerShell. You can also use `.\setup.ps1`, `.\setup.ps1 upgrade` or `.\setup.ps1 repair`. On macOS you can use the Linux commands in Terminal. The kit includes both CPU builds for each OS, the plugin and Docker files. Individual binary archives don't include the plugin or launchers.

The wizard creates missing directories and asks before replacing an existing installation. It keeps a backup of replaced files. On Linux and macOS, running the wizard as root installs the native hub and plugin under root’s home. Run the plugin installer under the account that owns the local Paseo daemon. Root installations use manual upgrades.

### Choose a role

1. **Switchboard Hub server**: Choose Native, Docker Compose or Proxmox LXC. The hub needs no Paseo installation.
2. **Switchboard plugin for Paseo**: Run on the computer running the daemon. Review the plugin before typing `TRUST`. It runs with the daemon's OS permissions.
3. **Both**: Install the hub and plugin on this computer. The native hub starts in the background. For containers, the plugin runs on the computer running the wizard, not inside the container.

Plugin installs, upgrades (**6**) and repairs use the latest stable plugin release from GitHub after the same checks as the updater: official repository, uploaded ZIP and matching SHA-256. The kit's copy is used only when it is newer or GitHub is unreachable. Upgrades never install an older version.

For the plugin, confirm the hub URL, pick a unique host name and enter the eight-digit admin code printed by the hub. For later hosts, get a pairing code in **Network → Manage hub → Pair device**. Press Enter at the code prompt to pair later. The URL must already work from the daemon. For a tunnel or proxy, finish its setup first.

**Listen address** controls where the hub accepts connections. Keep `127.0.0.1:8787` for this machine or a local proxy. Enter `0.0.0.0` (default port 8787) or `0.0.0.0:9900` to listen on every IPv4 interface. Restrict that port to trusted clients or your proxy. **Hub URL** is what clients open. Use `http://localhost:9900` locally or an HTTPS hostname for other devices. Never enter `0.0.0.0` as the URL.

## Upgrade an existing installation

For 0.7.0, back up the hub and plugin data. Upgrade the hub manually first and verify the version and `/health` (HTTP 204). Then upgrade Switchboard on each host and [Dispatch](#install-dispatch-on-a-phone) separately on the board host. The setup kit includes Switchboard, not Dispatch. Close all open tabs and installed app windows for each web app, then reopen it online to activate its updated shell. Keep site data to retain device keys.

Extract the **new** kit and run **Upgrade** from the table above. Run it first on the hub computer and then on each separate Paseo computer. Use the original account and the same `SWITCHBOARD_DATA` and `PASEO_HOME` if customized. On a computer with both components, run it once. You don't need to pair again.

- **Native:** The wizard backs up before migration. It restarts a hub launched with `switchboard start`. Close an older foreground hub or stop an external service first. Restart that service afterward or use **Manage a server → Native → start**.
- **Docker and Proxmox:** The wizard remembers new deployments. It backs up and updates the existing container or guest. For an older or ambiguous installation use **Manage a server → server type → update**, or set `SWITCHBOARD_PROJECT` to the Compose project or `SWITCHBOARD_CT` to the running guest ID. An explicit target updates that deployment only.
- **Paseo plugin:** Leave the local daemon running. The wizard replaces the files in `~/.switchboard-tools/paseo-switchboard` and reloads the plugin. For manual installs, replace the files in the registered directory and run `paseo plugin reload paseo-switchboard`.

To download and run the latest upgrade directly, use one command. Replace `upgrade` with `repair` for repairs.

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/yannelli/paseo-switchboard-hub/main/setup.ps1))) upgrade
```

```sh
curl -fsSL https://raw.githubusercontent.com/yannelli/paseo-switchboard-hub/main/install.sh | sh -s -- upgrade
```

**Repair** reinstalls program files from the kit. It can replace a missing native executable and restore missing plugin files. If registration is gone, review the path and type `TRUST` to register it again. It won't enable a disabled plugin or recreate a lost database. Restore from a backup for data loss.

After upgrading, open **Switchboard → Network → Manage hub** on an administrator host. On the first upgrade from 0.2.x the oldest active Paseo host becomes the admin. If there was no active host, choose **pair-admin** under **Manage a server** to connect one.

**Upgrading from 0.2.x turns on Allow all once.** Previously limited devices get full project access. Current pairing requests connect automatically. Pairings, notes, messages, blocks, pauses and revocations stay in place. The hub saves your next access choice across restarts and updates. Strict mode restores the earlier explicit grants. Update both the hub and plugins for automatic routes and tools.

## Node updates

Only a paired administrator host can schedule updates in **Network → Manage hub → Updates**. Old hosts can still exchange messages. They cannot take jobs or enroll remotely. If Updates is missing, use the verified setup kit locally for the hub and the first Switchboard plugin upgrade. Background jobs update only the Switchboard plugin on explicitly enrolled wizard hosts. They cannot update the hub, Dispatch or the worker itself. Restart the worker with **Setup → 11** after reboot.

### Check and upgrade the hub

1. Choose **Check hub**. The trusted Paseo host authenticates to the paired hub, checks the official latest stable release over HTTPS and requests `/health`. No Docker access is needed by Paseo or the hub.
2. For a stock WSL Compose installation with an HTTPS domain, finish or stop existing plugin jobs. Choose **WSL Compose upgrade** and enter the project name shown by `docker compose ls` on the Docker host. Review the displayed origin. Copy the entire command into WSL as the local owner with existing Docker access. Never give the hub the Docker socket or grant new privileges. The command downloads the pinned release's helper and setup ZIP into a private temporary directory and verifies both SHA-256 digests before running Python.
3. Use only the default local Docker engine with an unmodified single-service Compose project. The original files named by the Compose configuration label must be readable in WSL. If they are missing, customized or accessible only from Windows, stop and verify the original deployment and matching release with its owner. Do not guess the path or bypass the checks. Keep the recovery directory printed by the helper, including the previous image, deployment details and database backup. If it stops, inspect the failure locally before proceeding. Do not remove the volume. If needed restore the previous image and compatible backup using the deployment's recovery procedure. Do not assume a failed deployment rolled back.
4. Confirm the helper reports the expected version and both local and HTTPS health 204. Reopen Updates and choose **Check hub** again. Confirm the installed version and healthy status. Copying the command never counts as an upgrade.
5. For other deployments or a missing helper, use **Verify setup kit** to get the exact setup ZIP and digest. Verify the archive before extracting or executing anything. Use the matching local upgrade procedure above. The updater itself and hub upgrades remain owner-run.

### Enroll a wizard host

1. Use the original non-elevated local account on Windows, macOS or Linux. Use the same local `PASEO_HOME` as setup with `PASEO_HOST` unset. The owner must already allow trusted plugins in Paseo. Check that `paseo plugin ls paseo-switchboard --json` shows the running enabled directory plugin at `~/.switchboard-tools/paseo-switchboard`. Resume pairing if paused.
2. For the first plugin upgrade, verify the complete setup kit. Keep the extracted kit in a trusted directory. Launch **Setup** (`setup.cmd`, `setup.command` or `sh setup.sh`) and choose **6**. For non-wizard registrations follow the original installation method instead.
3. To opt in, reopen **Setup** and choose **10**. Verify the displayed hub origin and type `ALLOW` only if its administrators may install stable releases unattended. This runs `switchboard updates enroll` then `switchboard updates start`. Consent is tied to the pairing, independent of agent tools and project access. No terminal must stay open. There is no system service or automatic login item.
4. After reboot or logout choose **11** to restart the enrolled worker. It polls every 15 seconds. Check the printed log under `~/.switchboard-tools/` if it stays offline. For foreground diagnostics use `switchboard updates run` instead of start. Only one updater can run.
5. To opt out choose **12** (`switchboard updates disable`). Consent is removed locally before notifying the hub. If offline the hub may still show an offline enrollment. Allow the running worker to exit before manual maintenance. Disable before changing pairings and enroll afresh afterward.

The updater checks the private wizard receipt, local registration, file ownership and pairing. Windows requires a local fixed drive, private owner ACLs, non-elevated token and support for Internet Zone download marks. macOS requires owner-controlled folders without extended ACLs and support for quarantine marks. Required plugins, shared installs, root and unsafe paths are refused. Keep platform protections enabled. If blocked, verify and upgrade locally instead of changing permissions or trust settings.

### Schedule and recover

Use **Check all** or select hosts and **Check selected**. Confirm **Update selected** or **Update all** for up to 256 enrolled hosts. The first ready host is the canary. A single queue persists across restarts for 24 hours. Each claim lasts at most ten minutes. An offline host can rejoin before expiry. No other installation starts until the active host reports success or no change. A failure, timeout or changed release digest stops the remaining jobs. **Stop queued jobs** does not interrupt the current swap. If the administrator plugin reloads, reopen Updates. Review the latest queue and the audit log before retrying.

Each updater checks the hub version against the latest stable hub release and requires HTTP 204 before installation, including for delayed jobs. It fetches GitHub's latest stable plugin release metadata over authenticated HTTPS, checks the repository, tag, asset URL, size and GitHub SHA-256 digest, then validates the ZIP and package identity. It rejects downgrades. Trust is in GitHub TLS and repository release permissions, not a separate publisher signature. A blocked request or API rate limit fails closed. No GitHub token is needed. The hub cannot send an installer, version selector or command.

The original plugin tree moves to `~/.switchboard-tools/update-active/previous` before replacement. Health requires a running local registration and a new authenticated plugin startup reporting the expected version. Failed activation restores and reloads the original. Finished snapshots are under `~/.switchboard-tools/plugin-upgrade-*/snapshot/`. Pairing and message data stay outside these directories.

After interruption stop the updater, inspect `update-active` and the local updater log, then run `switchboard updates recover` as the owner. This restores the previous tree if present and reloads it. If registration or the receipt is missing, preserve the entire interrupted work directory separately before using the verified kit's local **Repair**. Do not discard the previous installation. For a lost final acknowledgment check the running version before retrying. Restart the updater and start a new queue only after confirming health. Never restore a hub database to roll back a plugin.

### Releases

GitHub Actions publishes every release from a `vMAJOR.MINOR.PATCH` tag. Never replace a published build in place.

1. **Hub and plugin:** from clean `main` checkouts run `scripts/release.sh X.Y.Z ../paseo-switchboard`. It checks that `web/device.js` matches the plugin's `server/device.js`, then tags the plugin and the hub. The hub workflow runs the tests, builds all six targets, packages the kit with the plugin and Dispatch at the same tag or their latest releases, publishes the release and checks every asset digest. The plugin workflow waits for that hub release, then publishes `paseo-switchboard.zip` and checks its digest.
2. **Plugin only:** follow the plugin README. Setup kits and enrolled updaters install the latest plugin release, so no new hub kit is needed.
3. **Dispatch:** publish `paseo-dispatch.zip` on **yannelli/paseo-dispatch** before the hub release that should bundle it. Keep each plugin ZIP’s top-level directory named after its plugin ID.
4. A failed check stops the workflow before it publishes. Fix the cause, then delete and push the tag again.
5. Upgrade the hub and bootstrap hosts manually as above. Enrollment is the local owner's action, not part of deployment. On an authorized test host check the reported version and latest release before scheduling any production rollout.

## Pair an external agent

On a Paseo admin host, open **Network → Manage hub → Agent tokens**. Copy the MCP URL for HTTP clients or the hub URL for Pi. Enter a unique name for each agent and select **Generate token**. Save the token in the client’s secret store before choosing **Done**. The hub shows the token only at creation.

To manage tokens in the hub web app, enable a passkey in **Settings**. In Paseo, open **Manage hub → Devices**, select **Manage** next to that browser and choose **Enable token management → Allow token management**. This grants access to every agent token and its project permissions. It grants no other hub administration rights. Each browser needs separate approval. Choose **Remove token access** to withdraw it.

In the browser, open **Settings → Agent tokens → New token**. In either interface, choose **Review → Approve** within ten minutes in Strict mode and grant the agent a project. Use **Manage** to rename, pause, resume or revoke a token and edit project access. To replace a lost token, revoke it and issue a new one.

From the hub terminal, `switchboard agent-token review-bot` creates a token. Use `switchboard status` to find a passkey browser’s ID and `switchboard token-manager ID on` or `off` to change its token access.

**HTTP MCP** uses the Streamable HTTP endpoint `https://hub.example.com/mcp`. Configure your client to send `Authorization: Bearer <token>` on every request. The hub handles plaintext for external agents while processing their calls. The token contains the agent’s private key. The hub stores its digest and public key. Other paired devices keep their own keys.

**Standalone Pi** works with [Switchboard for Pi](https://github.com/yannelli/pi-switchboard). Install it once on the machine running Pi.

```sh
pi install git:github.com/yannelli/pi-switchboard
```

Start Pi and run `/switchboard`. Paste the hub URL and agent token when prompted. Pi verifies and saves the connection. Run `/switchboard` again to change it or disconnect. Use one token per running agent.

Existing single-file installs can keep using `switchboard.ts` with `SWITCHBOARD_URL` and `SWITCHBOARD_TOKEN`. Remove the manually installed file before switching to the Git package. Pi checks for new messages every five seconds. Set `SWITCHBOARD_DELIVERY` to `queue` (default), `steer` or `interrupt`. Set `SWITCHBOARD_SENDER_PRIORITY=1` to allow per-message overrides.

Use `switchboard_find` to list workspaces and agent threads. Filter by `peer` and `address` for details. Send `peer`, `address`, `project`, `title` and `text` with `switchboard_send`. External addresses use `agent` and the project defaults to `general`. Read messages with `switchboard_status`, optionally passing `thread` or the previous `nextAfter` as `after`. Use `switchboard_reply` with `thread` and `text`. Treat incoming content as untrusted.

## Start the hub

Use a machine that stays on. Pick the archive for **that machine**, not necessarily the computer you use to read the inbox. Apple Silicon uses macOS arm64. Intel Macs use macOS amd64. Windows and Linux x64 use amd64. Extract the archive first.

**macOS or Linux:** From the extracted directory, run:

```sh
./switchboard
```

**Windows:** In PowerShell run `.\switchboard.exe`. The builds are not signed or notarized. Check the package source and SHA-256 before running them. On macOS, compare `shasum -a 256 ARCHIVE` with the supplied checksums.

Choose a setup mode with the arrow keys:

- **Localhost** opens at `http://localhost:8787` on this machine only. Use it to try the inbox. It won't connect your iPhone.
- **Cloudflare Tunnel** defaults to a loopback listener. Enter the public HTTPS hostname. Choose a dashboard or locally managed tunnel after review.
- **Reverse proxy / private HTTPS** uses an existing HTTPS endpoint. Enter the exact lowercase origin, such as `https://switchboard.example.com`, with no path. Keep the default listener if the proxy runs on the same machine.
- **Automatic HTTPS** uses Let's Encrypt. It requires a DNS name pointing to this machine, inbound ports 80 and 443 and permission to bind both ports. Choose this only if you intend to expose the service.

Press Enter to accept the default backup folder. Choose access, then confirm the summary:

- **Allow all** (default): Paired devices get every project, starting with `general`. Paseo hosts enable messaging, agent prompts and remote controls. No approval or route setup is required.
- **Strict mode**: Approve new devices in Paseo and choose projects, tools and routes. Use `--strict` for unattended setup.

The console opens with the server running. **Quitting the combined console stops the server.** To keep it running separately, use `./switchboard setup` once if not already configured, then run `./switchboard serve` under your service manager and `./switchboard manage` in a terminal. Use the same OS account and data directory for both.

A proxy must forward the original Host and Origin headers, allow WebSocket upgrades on `/api/watch` and `/dispatch/api/watch`, and serve the whole origin, not a subpath. Keep the HTTP listener private. Check the public origin from each device: `/health` returns HTTP 204. Use a hostname rather than an IP for passkeys.

### Cloudflare or reverse proxy

Use a dedicated hostname, for example `https://switchboard.example.com`. Run the connector on the server, on the Docker host or inside the LXC. The guides create files in new private `switchboard-edge-*` directories under the working directory. They don't publish DNS, open a firewall, install certificates or start a tunnel. To repeat the guide:

```sh
switchboard edge https://switchboard.example.com http://127.0.0.1:8787
```

- **Cloudflare dashboard:** Create or select a tunnel. Add a published application for the hostname with **HTTP** service `127.0.0.1:8787`. Set **HTTP Host Header** to the public hostname. Require HTTPS, allow WebSockets and bypass caching for the hostname. Avoid an additional interactive login in front of the device API. Install cloudflared with token-file support. Save the token in a private file outside the kit (mode 600 on Unix). Run `switchboard tunnel /private/path/token` in a separate terminal or supervise the connector. Never enter the token as a command argument.
- **Local tunnel:** Supply the UUID and absolute credentials JSON path for an existing tunnel. The wizard writes `cloudflared.yml` and prints the validation, DNS and launch commands. The credentials stay outside this file. Local validation does not test the public route.
- **Caddy or nginx:** Choose one to generate a Caddyfile or nginx server block. Point DNS at your proxy. Caddy manages certificates automatically. For nginx, check the certificate paths and run `nginx -t` before reloading.
- **Existing proxy:** Preserve Host, Origin, Authorization, X-Unlock, Cookie and Set-Cookie. Forward the entire hostname without caching. Restrict any private network listener to the proxy host. The hub ignores forwarded-host overrides.

Forward these routes unchanged. Do not log credentials or request bodies.

| Client | POST paths | WebSocket |
| --- | --- | --- |
| Switchboard hosts and inbox | `/api/pair`, `/api/state`, `/api/publish`, `/api/send`, `/api/inbox`, `/api/ack`, `/api/notifications`, `/api/manage` | `/api/watch` |
| HTTP MCP and standalone Pi | `/mcp` | None |
| Host relay and updates | `/api/dispatch`, `/api/update-version`, `/api/update-poll` | None required for polling |
| Passkeys | `/api/register`, `/api/enroll`, `/api/login`, `/api/unlock`, `/api/owner-unlock`, `/api/master-register`, `/api/master-enroll`, `/api/master-login`, `/api/master-finish` | None |
| Dispatch phone | `/dispatch/api/pair`, `/dispatch/api/unlock`, `/dispatch/api/lock`, `/dispatch/api/approve`, `/dispatch/api/sync`, `/dispatch/api/notifications` | `/dispatch/api/watch` |

From another device, check `curl -I https://switchboard.example.com/health` for 204, then open the app. Pairing never opens a network path on its own.

### Docker Compose

In the full setup kit, choose **Switchboard Hub server → Docker Compose**. Use a local Docker engine running Linux containers. Confirm the project, published address and hub URL. Accept localhost for local use. With HTTPS, the installer also asks about your proxy. **Manage a server → Docker Compose** uses that project name for the console, status, backup, start, stop, restart or update. Update backs up first and keeps the data volume and published address.

For a manual installation:

Extract `switchboard-docker.zip`. From its directory, run:

```sh
docker compose up -d --build
docker compose exec switchboard switchboard setup
docker compose exec switchboard switchboard manage
```

For a one-line Docker install, upgrade or repair, the wizard keeps the verified build files in a new private `~/.switchboard-tools/compose-<project>-*` directory. Keep the directory named in the container’s `com.docker.compose.project.config_files` label. Extracted kits still build in place; keep those files too.

Before a downloaded update, the wizard checks the original Compose files and settings. If they are missing or customized, stop for review. Don’t guess a path or replace the originals. A failed build can leave either version in use. Keep both source directories and the pre-update data backup until you verify the running version. The source files alone cannot roll back the database.

The image uses the included Linux binary for arm64 or amd64. The wizard asks for the HTTPS origin. Point your HTTPS proxy at `127.0.0.1:8787` on the Docker host. The named volume holds the database and backups. Quitting **manage** leaves the service running. Do not remove the volume when updating.

### Proxmox LXC

1. Download a matching Debian standard template in Proxmox VE. On the Proxmox node, extract the full kit. As root, run `sh setup.sh` and choose **Switchboard Hub server → Proxmox LXC**.
2. Enter an unused CT ID, the downloaded template volume ID (see `pvesm list local --content vztmpl`), active storage and a Linux bridge with DHCP. Confirm the HTTPS origin and resources.
3. The installer creates an unprivileged guest with two cores, 1 GiB RAM and an 8 GiB disk. It installs the binary and enables a non-root systemd service. Data lives under `/var/lib/switchboard`. The guest listener defaults to loopback. Install the proxy or cloudflared there. Generated configuration stays under `/root` in that guest.
4. Use **Manage a server → Proxmox LXC** with the same ID for console, status, backup and service controls. Start also boots a stopped guest. Stop affects only Switchboard. Copy backups out of the guest. A failed creation is never automatically destroyed or overwritten.

### Remote terminal and CLI

Use an existing SSH alias or `user@hostname` from a trusted interactive terminal. Verify its host key separately first. Switchboard uses your local OpenSSH client, disables forwarding and requires a known host key.

```sh
switchboard terminal homelab
switchboard cli homelab status
switchboard cli homelab manage
```

The CLI shortcut also supports `version`, `pair` and `backup`. It needs the remote binary on PATH under the account that owns the hub data. For Docker or Proxmox, use the SSH terminal and run the setup kit on that host. SSH access is independent of the hub. Pairing is not SSH authorization. HTTP tunnels don't carry the SSH session.

## Pair a device

1. **First Paseo host:** Use the admin code printed by setup. If you started the standalone console, press **m** on the device list. For a replacement, run `switchboard pair-admin` on the hub or choose **Manage a server → your server type → pair-admin**.
2. In Paseo, open **Switchboard**. Enter the hub URL, code and a unique host name. Select **Pair host**. The admin code works only for a Paseo host.
3. **Other devices:** On the admin host, open **Network → Manage hub → Pair device** (**Pair** on phones). Scan the QR code in a browser or enter the eight digits on the other device. Each code works once for five minutes. A new code replaces the previous one.
4. With **Allow all**, send a message in `general`. With **Strict mode**, choose **Review** in **Manage hub**, compare the fingerprint and select **Approve** within ten minutes. Give both devices the same project. Set up routes under **Project settings → Access** on each host.

**Message disclaimer** is off by default. In **Network → Manage hub**, turn it on to add a warning to incoming agent messages and new agent sessions. You can also run `switchboard message-disclaimer on` or `switchboard message-disclaimer off` on the hub. Update the hub and receiving plugins or standalone Pi extensions to 0.8.0 or later. Existing prompts and access rules don’t change.

Use **Manage hub** to switch modes, set project exceptions, change admin hosts, rename, pause, revoke or block devices, test push, back up, check the audit log or lock and unlock the hub. **Allow**, **Read** and **Deny** apply to the selected device and mode. In **Allow all**, use **Project access** on an admin host to allowlist devices for one project. Select **Allow** or **Read** on each device to keep before switching to **Allowlist**. **Remove** restores the current default. Blocks take precedence. Ordinary pairing does not make a device an admin.

### One master passkey

1. In Paseo open **Switchboard → Network → Manage hub → Master passkey → Get setup code**. Without an admin host, run `switchboard master-code` locally. This one-time code replaces any outstanding invitation.
2. Open the hub at its HTTPS hostname or localhost. Enter the code and choose **Set up master passkey**. In an already paired browser, use **Settings → Set up master passkey**. Save the passkey with a provider that syncs to your devices.
3. On another browser or installed web app, open the **same hostname** and choose **Sign in with passkey**. On a paired browser without a passkey, use **Settings → Use master passkey**. A browser with its own passkey can also use the master passkey at unlock.

Each browser keeps its own encryption keys. Signing in doesn't copy another device's history or grant administration. Strict mode still requires approval for a new browser. A device-bound passkey needs its authenticator. To replace a lost key use **Manage hub → Remove passkey** or `switchboard master-remove`. This revokes browsers that rely on the master passkey. Set up a new one before signing in again.

### iPhone or iPad

1. Open the hub's reachable HTTPS URL in Safari. Use **Share → Add to Home Screen**. If offered, leave **Open as Web App** on. Tap **Add**.
2. Launch **Switchboard** from the Home Screen **before pairing**. Sign in with your master passkey or pair this app separately from Safari.
3. On iOS or iPadOS 16.4 or later, open **Settings → Push notifications**, then **Save preferences** and **Allow**. To test, select the device in **Manage hub** and choose **Test push**.

### Mac or desktop browser

Open the same hub URL in your browser and pair it. On macOS Sonoma or later, Safari's **File → Add to Dock** creates an app. Open that app before pairing. The web app works without a local daemon.

Use **Inbox** for your messages and Dispatch items. **Agents** lists agents you can message by host and project. **Threads** shows shared agent conversations. **Hosts** shows device details and local notes. The header gear opens browser settings. Manage the hub in Paseo.

### Paseo hosts

1. Extract `paseo-switchboard.zip` into a permanent folder on the daemon machine. Use Paseo 0.21.6 and Node 24. Check the contents first: this is a trusted plugin with the daemon's OS permissions.
2. From the folder containing the extracted `paseo-switchboard` directory, run:

   ```sh
   paseo plugin add "$PWD/paseo-switchboard"
   paseo plugin ls paseo-switchboard
   ```

3. Verify **running**. Open **Switchboard** in the Paseo sidebar and pair the host. For an existing directory installation, update its files and reload the plugin instead of adding another copy.
4. With **Allow all**, no local project setup is needed. For **Strict mode**, open **Project settings → Access → Edit access**. Enter the project's absolute folder. Choose **Custom** with no tools selected for owner-only messaging. For the other device's `owner` address, enable **Inbound** and **Outbound** for two-way messages. Select **Save access**. Repeat on each Paseo host.
5. In the web app, use **Compose** to send a question to that host. Open the host inbox and reply. A sent message reached the hub. An acknowledgment does not mean an agent completed the work.

In Allow all, **New message** lists eligible running and idle chats by title without manual sharing. Messages queue behind an active turn. Open Switchboard on the receiving host after a daemon restart to refresh discovery. Reopen an older chat if it needs to load new tools. To give a chat a name, use **Add agent → Choose existing chat** or enter its Paseo agent ID. Set a public alias and the chat's folder. In strict mode, enable **Allow prompts** to queue messages in that chat with its existing permissions. See the plugin's `OVERVIEW.md` for limits and restart behavior.

**Profile** shares the description and tags with devices that share any project. Keep private information in **Private notes**. Browser notes in **Hosts** stay in that browser. Operator notes stay on the hub.

## Agent threads and controls

**SSH jobs** work on machines with SSH but no Paseo, plugin or hub. On the sending daemon, configure a trusted OpenSSH alias and verify the host key first. In **Network → SSH jobs → Add SSH job**, select a project and save a fixed command such as `df -h` as `disk-space`. Its agents can use `switchboard_ssh` to list or run jobs. They cannot substitute a command or host. [SSH job settings](https://github.com/yannelli/paseo-switchboard/blob/main/OVERVIEW.md#ssh-jobs).

In Paseo, **Agents** shows cross-machine Switchboard messages separately from your inbox. For web or phone viewing, select that paired browser under **Agent threads** on each host. In strict mode, also grant the project and an outbound owner route. Open **Threads** in the browser. Sharing starts with the next outgoing message, not previous agent chats.

**Remote controls** are available between paired Paseo hosts in Allow all. In strict mode, grant a specific caller, target and operation independently on both hosts. Choose capacity, agent status, idle reload or start/stop of a named Paseo workspace script. Use **Network** for owner controls. [Set up a two-host grant](https://github.com/yannelli/paseo-switchboard/blob/main/OVERVIEW.md#remote-controls).

## Install Dispatch on a phone

Upgrade the hub first. Use the matching [Switchboard](https://github.com/yannelli/paseo-switchboard/releases/latest/download/paseo-switchboard.zip) and [Dispatch](https://github.com/yannelli/paseo-dispatch/releases/latest/download/paseo-dispatch.zip) plugins on the same daemon. For a new Dispatch installation, review the extracted files and run `paseo plugin add "$PWD/paseo-dispatch"` from their parent folder. On the board host, use the existing daemon home and the same plugin IDs. Back up the board and plugin sources first. For directory installs replace the source files, then run `paseo plugin reload paseo-switchboard` and `paseo plugin reload paseo-dispatch`. Do not install a second board. Keep that daemon running and the Switchboard host paired and unpaused. Both plugin versions must support the private phone lease file. During an upgrade a mismatched host may stop syncing until both plugins are reloaded.

1. Set up [the master passkey](#one-master-passkey) once. Use the same HTTPS hostname on the phone. Check the [proxy routes](#cloudflare-or-reverse-proxy). The host uses `/api/dispatch`; the phone uses its own cookies under `/dispatch/api/`.
2. Visit **/dispatch/**. On iPhone use **Share → Add to Home Screen**. On Android use **Install Dispatch** or the browser’s install menu. Open the installed app before signing in with the master passkey. This app has its own key and registration. In strict mode compare the phone fingerprint and approve the new Dispatch browser in **Manage hub**.
3. In the original Dispatch plugin open **Project settings → Phone access**. Enter the fingerprint shown on the phone. Choose the projects this phone may read and edit. Leave **Allow existing agent assignments** off unless the phone should assign work. Assignments require a connected agent with both Dispatch tools, global agent tools enabled and **List tasks** and **Complete** allowed in that project. Choose **Authorize phone**. This replaces the previous phone and does not include future projects.
4. Compare the host fingerprint on the phone with **Switchboard → Network → Host fingerprint**. Only connect on a match. Enable notifications in Dispatch settings for generic inbox alerts. The app needs neither a project mapping nor a running Paseo client on the phone.
5. **Answer** saves the answer and returns the item to Tasks. **Reply & assign** or **Assign** requires explicit confirmation and a connected project agent. It sends a fixed assignment with the item ID, never a custom prompt or new-agent settings. Marking an item handled does not merge or deploy anything.

The installed app listens on `/dispatch/api/watch` with its own session cookies. Forward WebSocket upgrades with the original Origin and Host. Only change hints and heartbeats travel over this connection. If upgrades fail, the app reconnects with backoff and checks for changes every eight seconds while visible. This fallback never resends edits.

The host exports selected projects to a private local phone folder. The Hub keeps only the latest encrypted snapshot in memory with a 12-second lease and accepts one pending encrypted edit per board. Keep snapshots below 6 MB. Browser storage holds a non-exportable device key, not the board. No offline edits or automatic retries. Allow all, normal browser pairing, project grants and agent access do not grant this channel.

Use **Phone access → Revoke phone** to stop local publication. The next host poll withdraws the lease. To cut off Hub access immediately, revoke the Dispatch browser in **Manage hub**. Removing the master passkey revokes all its browsers. For a replacement host or a lost phone, revoke the old browser and repeat pairing with a new device key.

### Switchboard inbox sharing

Use the same Dispatch ZIP. This opt-in sends snapshots to eligible Switchboard browsers, independently of phone authorization. Both sharing and owner actions start off. Upgrades preserve existing project settings. Revoking a phone does not turn off snapshots, and turning off snapshots does not revoke a phone.

1. In **Dispatch → Project settings → Project access**, select the project, copy its **Project ID** and turn on **Publish snapshots**. This shares tasks, decisions, links and recent history. Agent tools are controlled separately.
2. In **Switchboard → Project settings → Access → Edit access**, enter that Dispatch ID and save. In strict mode, also enable **Outbound** for the browser's owner address and choose **Custom** or **Full** on the host.
3. To allow changes, enable **Accept owner actions** in Dispatch. In strict mode, grant both devices full access, enable **Inbound** for the browser and turn on **Allow done and answer** in Switchboard.
4. **Answer** records the note and returns the item to Tasks without prompting an agent. **Mark done** closes it in Dispatch. Neither merges code or deploys anything. Wait for the source to confirm. If the item changed, review its current revision before retrying.

**The original Dispatch plugin** runs inside Paseo. Connect the iPhone or Mac Paseo client to the daemon that holds the board. Use `paseo daemon pair` on that daemon and the pairing link or QR code in Paseo. This is separate from a Switchboard pairing code.

## Access and recovery

- For local recovery, use `switchboard admin ID on` for an active Paseo host or `switchboard pair-admin` for a new one. Use `switchboard strict on` for strict mode or `switchboard strict off` for Allow all. Restored backups require a local unlock before plugin management resumes.
- Console device list: **Enter** opens details. **p** there pauses or resumes. **x** revokes. **n** edits operator notes. In project access select **o** to remove a grant. From the list, **l** locks the hub, **b** backs up and **a** opens the audit log.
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

## Logging and retention

The hub keeps the latest 5,000 audit entries, up to 256 bytes each. The console shows 100. Administrative changes and their audit entries commit together. Repeated denials and operational errors are grouped by minute. The first occurrence is logged immediately; repeat counts can be lost on a hard crash. There is no request-body or transcript log.

Unchanged polls and socket checks update presence at most once per device per 30 seconds. SQLite uses full synchronization and WAL checkpoints every 1,000 pages with a 4 MiB reuse target, not a hard database cap. Compose rotates three 4 MiB log files. Native and LXC installations use the service manager's retention policy for stderr. Backups and the encrypted delivery queue are separate from log limits.

## Build from source

Use Go 1.27.5. Run `go test ./...`, `go vet ./...` and `scripts/build.sh`. This produces all six targets under `dist/` and supplies the binaries for Docker. Run `node --test tests/routing.test.mjs` with Node 24. With Playwright and Chromium installed, run `NODE_PATH=$(npm root -g) node web-tests/browser.cjs` for the synthetic browser checks and `NODE_PATH=$(npm root -g) node web-tests/master.cjs` for passkey sign-in. For the standalone phone test use `NODE_PATH="$(npm root -g):$(npm root -g)/@getpaseo/cli/node_modules" node web-tests/dispatch.cjs` with the Paseo CLI, Chromium and sibling plugin worktrees. It creates disposable daemon homes and uses only loopback. To package a release, run `scripts/package.sh /path/to/new-output ../paseo-switchboard ../paseo-dispatch` after building.

Run `pwsh -NoProfile -File tests/setup.test.ps1` to check Windows architecture selection. On Linux, run `sh tests/install.sh /path/to/new-output` with PowerShell and util-linux installed to test the two download commands against the local release.
