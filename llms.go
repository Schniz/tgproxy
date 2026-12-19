package main

import "fmt"

// llmsTxt returns the customer-facing usage guide served at /llms.txt.
func llmsTxt(base string) string {
	return fmt.Sprintf(`# tgproxy

> HTTP proxy for the Telegram Bot API on a private Tailscale network. The server holds the bot token and adds it to every request. Customers do not need the token.

Base URL: %[1]s

## Rules

- Access is controlled by Tailscale hostname permissions configured by the proxy operator. A request from a host that is not allowed returns HTTP 403. There is no shared secret or token.
- Call any Telegram Bot API method with `+"`"+`/bot/<method>`+"`"+`.
- The bot token is injected by the server. Never send a token in the path.
- Send JSON with `+"`"+`Content-Type: application/json`+"`"+`, or upload files with `+"`"+`multipart/form-data`+"`"+`.
- Query string parameters are forwarded unchanged.
- The response body and status code are the raw Telegram Bot API response.
- Download files with `+"`"+`/file/<file_path>`+"`"+`, using the `+"`"+`file_path`+"`"+` from `+"`"+`getFile`+"`"+`.
- All methods and parameters are defined at https://core.telegram.org/bots/api.

## Endpoints

- `+"`"+`POST %[1]s/bot/<method>`+"`"+` - call a Telegram Bot API method.
- `+"`"+`GET %[1]s/file/<file_path>`+"`"+` - download a file returned by `+"`"+`getFile`+"`"+`.
- `+"`"+`GET %[1]s/llms.txt`+"`"+` - this guide.

## Examples

Check the bot identity:

    curl -s -X POST %[1]s/bot/getMe

Get queued updates (long polling; use offset = last_update_id + 1):

    curl -s "%[1]s/bot/getUpdates?timeout=30&offset=0"

Send a text message:

    curl -s -X POST %[1]s/bot/sendMessage \
      -H 'Content-Type: application/json' \
      -d '{"chat_id": 123456789, "text": "hello from tgproxy"}'

Upload a photo:

    curl -s -X POST %[1]s/bot/sendPhoto \
      -F chat_id=123456789 \
      -F photo=@./photo.jpg

Download a file (two steps):

    curl -s -X POST %[1]s/bot/getFile -H 'Content-Type: application/json' \
      -d '{"file_id": "AgACAgQAAxkBAAE..."}'

    # Use result.file_path from the response above:
    curl -s -o downloaded.jpg "%[1]s/file/photos/file_1.jpg"
`, base)
}
