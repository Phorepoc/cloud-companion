<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# AI

Cloud Companion has an AI gateway: one OpenAI-compatible API in front of the AI services you connect. Your phones and
apps use the gateway, and the gateway uses the services. You connect each service once, and its key stays on your server.

You can connect:

- **Ollama** servers, including the one on your board if you turn on **AI models on this server**;
- **OpenAI**;
- **Anthropic**;
- **Nous Portal** (Nous Research's Hermes models);
- **OpenRouter**;
- any server with an **OpenAI-compatible** API, such as llama.cpp's server, vLLM, LM Studio or another Open WebUI.

Every service's models are in one list. A model's name starts with its service, such as `openai/gpt-5-mini`,
`nous/Hermes-4-70B` or `local/qwen3:1.7b`, so you can tell where an answer comes from.

## Connect a service

1. Open **Settings → AI**.
2. Select **Add a service**, then choose the service.
3. Enter its API key, or for Ollama and other servers its address, such as `http://192.168.1.20:11434`.
4. Select **Save**. Cloud Companion checks the key or address before it keeps it.

Each service shows how many models it has, or what went wrong when it does not answer. To change a key, select **Edit**
and enter the new one; leave the field empty to keep the current key. Keys are never shown again after you save them.

To stop using a service for a while, edit it and turn it off. Its models leave the list until you turn it on again.

## Run models on your board

**AI models on this server** runs [Ollama](https://ollama.com/) on a Cloud Companion board. Its models appear in the
gateway as `local/<model>`, and Ollama itself is not reachable from your network.

Models need memory. A small model of 1 to 4 billion parameters needs about 2 to 4 GB, and answers slowly on a board's
processor. Larger models need a computer with more memory, or a graphics card. If you only use services elsewhere, you
don't need this feature.

1. Open **Settings → Features**.
2. Select **AI models on this server**. Optionally enter the first model to download, by its
   [Ollama name](https://ollama.com/search), such as `qwen3:4b`. Leave it empty for `qwen3:1.7b`.
3. Select **Install**. The first model downloads in the background, which takes a few minutes.

With Docker Compose, set `PHE_AI_MODEL` if you want another first model, and run:

```
docker compose -f docker-compose.yml -f docker-compose.ai.yml up -d
```

## Use the models

**In Chats.** Make one of your models a contact that you write to, alone or in a group. See [Agents](agents.md).

**On a phone paired with Cloud Companion.** The phone uses the gateway with its pairing, so it needs no key. Etesian's
Glance finds the gateway by itself.

**In other apps.** Any app that speaks OpenAI's API can use the gateway:

1. Open **Settings → AI** and, under **Other apps**, select **New API key**. Give it a name, such as the app's.
2. Copy the key: it is shown only once.
3. In the app, enter the address shown under **Other apps**, such as `https://cloud.example.org/phe/ai/v1`, and the key.

To stop an app using the gateway, select **Revoke** beside its key.

## Open WebUI (optional)

[Open WebUI](https://openwebui.com/) adds a chat page in the browser, with accounts of its own. On a board it uses the
gateway, so it shows the same models as your phones and you set up services only in Cloud Companion.

1. Open **Settings → Features** and select **Open WebUI**.
2. Enter an email and a password of at least 12 characters for its admin account, then select **Install**.

Open WebUI is at `http://<your board>:3000`. To change the admin email or password, open **Settings → Features**, select
**Open WebUI**, then **Settings**. Cloud Companion changes them in Open WebUI too. Change them there rather than in Open
WebUI itself: if they are changed in Open WebUI, Cloud Companion cannot change them until you change them back.

With Docker Compose, set `PHECLOUD_AI_ADMIN_EMAIL`, `PHECLOUD_AI_ADMIN_PASSWORD` and `PHE_AI_GATEWAY_KEY` (a long random
value), and run:

```
docker compose -f docker-compose.yml -f docker-compose.openwebui.yml up -d
```

**An Open WebUI you already run** keeps its own connections: Cloud Companion does not change them. To give it the
gateway's models, add an OpenAI connection in its **Admin Panel → Settings → Connections**, with the gateway's address
and an API key from **Settings → AI**. You can also tell paired phones where it is with the variables below.

## Settings

| Variable | Description |
|---|---|
| `PHECLOUD_AI_OLLAMA_URL` | An Ollama the gateway always has, as Cloud Companion reaches it, such as `http://192.168.1.20:11434`. It appears as `local`. Set by **AI models on this server** on a board. |
| `PHE_AI_MODEL` | The first model **AI models on this server** downloads. Default: `qwen3:1.7b`. |
| `PHECLOUD_AI_ADMIN_EMAIL`, `PHECLOUD_AI_ADMIN_PASSWORD` | Open WebUI's admin account, with `docker-compose.openwebui.yml`. The password needs at least 12 characters. |
| `PHE_AI_GATEWAY_KEY` | The key Open WebUI uses for the gateway, with `docker-compose.openwebui.yml`. Made for you on a board. |
| `PHE_AI_PORT` | Open WebUI's port. Default: `3000`. |
| `PHE_AI_BIND` | The address Open WebUI's port listens on. Default: `0.0.0.0`, every network of this machine. |
| `PHECLOUD_AI_URL` | An Open WebUI or Ollama of your own that paired phones are told about, as Cloud Companion reaches it. |
| `PHECLOUD_AI_KIND` | Its kind: `open-webui` (default) or `ollama`. |
| `PHECLOUD_AI_PUBLIC_URL` | The address phones use for it, if it differs from `PHECLOUD_AI_URL`. |

Ollama has no accounts or API keys: anyone who can reach its port can use it. Keep its port to your own network, and
reach it through the gateway.

## For phone apps and developers

The gateway follows OpenAI's chat completions API:

```
GET  /phe/ai/v1/models
POST /phe/ai/v1/chat/completions      (stream: true for server-sent events)
```

Each request is either signed by a paired device with **AI models** in its [list](access.md), like the device's other requests, or carries
`Authorization: Bearer <API key>`. Requests to Anthropic are translated to and from its Messages API, so tools, pictures
and streaming work the same way for every service.

A paired device can ask where the AI is:

```
GET /phe/ai     (signed)
-> {"configured": true,
    "gateway": {"path": "/phe/ai/v1", "url": "https://cloud.example.org/phe/ai/v1",
                "providers": [{"id": "local", "kind": "ollama", "name": "This server"}, {"id": "nous", "kind": "nous", "name": "Nous Portal"}]},
    "kind": "open-webui", "url": "http://192.168.1.20:3000", "reachable": true}
```

`configured` is `false` when nothing is set up. `gateway` is there when at least one service is connected; `providers`
names them, never their keys. `kind`, `url` and `reachable` are there when an Open WebUI or Ollama is named by the
variables above or installed on the board: with `open-webui`, its own API is at `<url>/api/chat/completions` with an
Open WebUI API key; with `ollama`, at `<url>/v1/chat/completions` without a key.
