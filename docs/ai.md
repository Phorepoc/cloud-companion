<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# AI models

Cloud Companion can run language models on your server, so your phone's assistant can use them without sending your
questions to an outside service. Two programs do the work:

- [Ollama](https://ollama.com/) runs the models.
- [Open WebUI](https://openwebui.com/) puts accounts, a chat page and an OpenAI-compatible API in front of them.

Your phone talks to Open WebUI directly, with an API key from your Open WebUI account. Ollama is not reachable from your
network: everything goes through Open WebUI and its accounts.

## Before you begin

Models need memory. A small model of 1 to 4 billion parameters needs about 2 to 4 GB besides Open WebUI, and answers
slowly on a board's processor. Larger models need a computer with more memory, or a graphics card.

## Turn on AI models

**On a Cloud Companion board**

1. Open **Settings → Features**.
2. Select **AI models**, then enter:
   - an email and a password of at least 12 characters for Open WebUI's admin account. You sign in to Open WebUI with
     them;
   - optionally, the first model to download, by its [Ollama name](https://ollama.com/search), such as `qwen3:4b`. Leave
     it empty for `qwen3:1.7b`.
3. Select **Install**. The first model downloads in the background, which takes a few minutes.

Open WebUI is at `http://<your board>:3000`. Sign in there to chat, to download more models (**Admin Panel → Settings →
Models**), and to make API keys.

To change the admin email or password, open **Settings → Features**, select **AI models**, then **Settings**. Cloud
Companion changes them in Open WebUI too, and API keys you already made keep working. Change them there rather than in
Open WebUI itself: if they are changed in Open WebUI, Cloud Companion cannot change them until you change them back.

**With Docker Compose**

1. Set `PHECLOUD_AI_ADMIN_EMAIL` and `PHECLOUD_AI_ADMIN_PASSWORD` for Open WebUI's admin account, and optionally
   `PHE_AI_MODEL` for the first model.
2. Run:

   ```
   docker compose -f docker-compose.yml -f docker-compose.ai.yml up -d
   ```

## Use the models on your phone

1. In Open WebUI, open **Settings → Account**, then **API keys**, and create a key. Copy it.
2. On the phone, add a backend of the kind **Open WebUI**, with the address `http://<your board>:3000` and the key.

A phone paired with Cloud Companion can ask it for the address, so you need not type it. The key always comes from
Open WebUI: Cloud Companion never holds it.

Models, tools and knowledge you set up in Open WebUI's workspace apply to the phone's chats too.

## Connect models you already run

If you already run Open WebUI or Ollama, on this machine or another one, you can tell paired phones where it is instead
of installing the feature. Set these variables for the `phecloud` service:

| Variable | Description |
|---|---|
| `PHECLOUD_AI_URL` | The server's address as Cloud Companion reaches it, such as `http://192.168.1.20:3000`. Cloud Companion checks that it answers. |
| `PHECLOUD_AI_KIND` | `open-webui` (default) or `ollama`. |
| `PHECLOUD_AI_PUBLIC_URL` | The address phones use, if it differs from `PHECLOUD_AI_URL`. |

Ollama has no accounts or API keys: anyone who can reach its port can use it. Prefer Open WebUI in front of it, or keep
Ollama's port to your own network.

### Settings

| Variable | Description |
|---|---|
| `PHECLOUD_AI_ADMIN_EMAIL` | The email of Open WebUI's admin account, with `docker-compose.ai.yml`. |
| `PHECLOUD_AI_ADMIN_PASSWORD` | Its password, at least 12 characters. |
| `PHE_AI_MODEL` | The first model to download. Default: `qwen3:1.7b`. |
| `PHE_AI_PORT` | Open WebUI's port. Default: `3000`. |
| `PHE_AI_BIND` | The address Open WebUI's port listens on. Default: `0.0.0.0`, every network of this machine. |

## For phone apps

A paired device can ask where the models are:

```
GET /phe/ai     (signed, like the device's other requests)
-> {"configured": true, "kind": "open-webui", "url": "http://192.168.1.20:3000", "reachable": true}
```

`configured` is `false` when no models are set up. With `kind` `open-webui`, the OpenAI-compatible API is at
`<url>/api/chat/completions` and the models at `<url>/api/models`, both with `Authorization: Bearer <API key>`. With
`ollama`, it is at `<url>/v1/chat/completions` and `<url>/api/tags`, without a key.
