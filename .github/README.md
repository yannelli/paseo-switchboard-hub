![Switchboard Hub](cover.jpg)

**Close the laptop. The reply will wait.** Run Switchboard Hub on your own server. It queues encrypted messages for up to seven days and gives you a web inbox on your phone.

[Get the installer](https://github.com/yannelli/paseo-switchboard-hub/releases/latest/download/switchboard-setup.zip) · [Setup guide](https://github.com/yannelli/paseo-switchboard-hub/blob/main/README.md)

## Run setup

Run one command on the machine you want to set up. It downloads the latest kit, verifies its SHA-256 and opens the wizard.

**Windows PowerShell 5.1 or later**

```powershell
irm https://raw.githubusercontent.com/yannelli/paseo-switchboard-hub/main/setup.ps1 | iex
```

**macOS, Linux or Proxmox** (requires `curl` and `unzip`)

```sh
curl -fsSL https://raw.githubusercontent.com/yannelli/paseo-switchboard-hub/main/install.sh | sh
```

Choose **1** for a native server, Docker Compose or Proxmox LXC. Run the same command on each Paseo host and choose **3** for the plugin.

[Pair a device](../README.md#pair-a-device) · [Cloudflare or reverse proxy](../README.md#cloudflare-or-reverse-proxy) · [Install on iPhone](../README.md#iphone-or-ipad)
