# tgproxy

HTTP proxy for the Telegram Bot API, served on a Tailscale tailnet via `tsnet` with automatic HTTPS.

## Config

Set `CONFIG_DIR` and `STATE_DIR`, then create `$CONFIG_DIR/config.toml`:

```toml
bot_token = "123456:ABC..."
```

Tailscale state (node identity and certs) is stored in `$STATE_DIR`.

## Run

```sh
CONFIG_DIR=./.config STATE_DIR=./.state go run .
```

The server listens on `:443` on the tailnet as the node `tgproxy`. Anyone on the tailnet can call:

- `POST https://tgproxy.<tailnet>.ts.net/bot/<method>` — any Telegram Bot API method
- `GET https://tgproxy.<tailnet>.ts.net/file/<file_path>` — download a file from `getFile`
- `GET https://tgproxy.<tailnet>.ts.net/llms.txt` — usage guide
