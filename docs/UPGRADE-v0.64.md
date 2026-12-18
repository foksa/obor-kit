# Upgrading an obor project from v0.63 to v0.64

## v0.64.0 (plugins, Tailscale status on Settings, serve starts herdr)

From v0.63.2. Nothing to change in a project's config.

```sh
# nothing to do in the projects
```

- **Telegram notifier (`mods/needs-you-telegram`):** If you ran the notifier by hand (`bun run mods/needs-you-telegram/main.ts` or your own launchd job), stop that process, then add it as a plugin in a plain terminal tab: `obor plugin add ~/.obor/kit/mods/needs-you-telegram`. Enter `bot_token` and `chat_id` at the prompts (and optionally `push_after_min` via `obor plugin set needs-you-telegram` or on obor web's **Settings** page); if you kept `~/.config/obor-mods/telegram.env`, carry over `TELEGRAM_BOT_TOKEN` as `bot_token`, `TELEGRAM_CHAT_ID` as `chat_id`, and `PUSH_AFTER_MIN` as `push_after_min`. The plugin starts afresh: it tells you of waits that begin after it starts, and a message the old notifier sent is not marked as answered, so answer what is open before you switch. There is no `web_url` setting (`OBOR_WEB_URL` in `telegram.env` is unused): obor web passes the address of a `tailscale serve` rule at the root (or a direct Tailscale `--listen` address) as `OBOR_WEB_URL`, and without one messages carry no link. Open obor web → **Settings** → **Other devices** to check the rule or copy `tailscale serve --bg 6267`.
- **Machine notification kinds (`~/.obor/settings.json`):** Three new kinds default to on (`terminal_gone`, `internet_open`, `plugin`); no edit to `~/.obor/settings.json` is required, and each can be toggled on the **Settings** page.
