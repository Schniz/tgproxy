# tgproxy

> [!WARNING]
> This repository is AI generated. Here be dragons.

HTTP proxy for the Telegram Bot API, served on a Tailscale tailnet via `tsnet` with automatic HTTPS.

## Config

Set `CONFIG_DIR` and `STATE_DIR`, then create `$CONFIG_DIR/config.toml`:

```toml
bot_token = "123456:ABC..."
```

Tailscale state (node identity and certs) is stored in `$STATE_DIR`.

`$CONFIG_DIR/config.toml` is watched and reloaded automatically. Invalid updates are logged and the last valid config stays active.

## Zero secret access control

Access is controlled by Tailscale node identity. Customers do not need a shared secret or token.

Deny everyone by default, then allow specific tailnet hostnames:

```toml
bot_token = "123456:ABC..."
allowed = false
hostnames.my-host.allowed = true
```

`allowed` is the default for all tailnet hosts. The default is `false`. Each `hostnames.<name>.allowed` entry overrides the default for that MagicDNS hostname. To allow every tailnet host, set `allowed = true`. Then use `hostnames.<name>.allowed = false` to deny specific hosts.

## Run

```sh
CONFIG_DIR=./.config STATE_DIR=./.state go run .
```

The server listens on `:443` on the tailnet as the node `tgproxy`. Allowed tailnet hosts can call:

- `POST https://tgproxy.<tailnet>.ts.net/bot/<method>` — any Telegram Bot API method
- `GET https://tgproxy.<tailnet>.ts.net/file/<file_path>` — download a file from `getFile`
- `GET https://tgproxy.<tailnet>.ts.net/llms.txt` — usage guide

## Docker Compose

```yaml
services:
  tgproxy:
    image: ghcr.io/schniz/tgproxy:latest
    restart: unless-stopped
    environment:
      CONFIG_DIR: /config
      STATE_DIR: /state
      # Optional: use an auth key for non-interactive first login.
      # TS_AUTHKEY: tskey-auth-...
    volumes:
      - ./config:/config:ro
      - ./state:/state
```

The container runs as non-root (uid `65532`). Make `./config/config.toml` readable by uid `65532`, and make `./state` writable by it:

```sh
mkdir -p config state
chown 65532:65532 state
```
