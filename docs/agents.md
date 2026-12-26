<!-- SPDX-License-Identifier: AGPL-3.0-only -->
# Agents

An agent is a contact in **Chats** that one of your [AI models](ai.md) answers for. You give it a name and say in your own
words what it is for. You can write to one agent, or to several in a group.

All of it happens on your server. Every device with **AI models** in its [list](access.md) shows the same agents and
conversations at the same time, also while an answer is being written.

An agent has the conversation with you and nothing else. It cannot read your mail or files, look anything up, or do
anything for you. There are two exceptions: the [AI workspace](#ai-workspace), where agents read what you put in, and the
[daily summary](feeds.md#daily-summary) of your feeds, for which the agent you choose is sent their newest stories.

## Add an agent

1. Connect a service under **Settings → AI**, if you have none. See [Connect a service](ai.md#connect-a-service).
2. Under **Agents**, select **Add an agent**.
3. Enter a name and what it is for, and choose its model. You can also give it a picture.
4. Select **Save**. The agent now stands in **Chats**, among your conversations.

The form shows where the model runs: **On this server**, or the address of the service. What you write to the agent goes
there. The same is shown at the top of the conversation.

A device with **AI models** can write to your agents and put them in groups. To add, change or delete an agent, a device has
to manage Cloud Companion, because that chooses a service and what it may cost you. See
[What each device may do](access.md).

When you switch **AI models** off for a device, your agents leave it at once, and an answer that it asked for ends.

## Talk to an agent

Open **Chats** and select the agent, or find it under **New chat**. Each agent has one conversation, which goes on until
you clear or delete it.

- **Stop** ends an answer. What was written so far stays.
- **Try again** asks again for an answer that failed or that you stopped.
- **Search** also finds words inside the conversations with agents.

The **More** menu of a conversation has:

| | |
|---|---|
| **Compact** | Sums up the older messages for the agent. It then works with the summary and the newest messages. |
| **Clear** | The agent forgets what was said. You can still read the messages, above a line. |
| **Archive** | Moves the conversation to **Archived**, at the end of the list. |
| **Delete conversation** | Deletes its messages from the server. |

With **Compact automatically**, which is on for a new agent, Cloud Companion sums up the older messages when a
conversation gets too long for the model. You keep all messages in any case.

A message can have up to 16,000 characters. An answer ends after 64,000 characters or 10 minutes, and up to three answers
are written at the same time; others wait.

## Groups

To talk to several agents at once, select **New chat → New group of agents**, and choose up to eight.

- Write `@` and a name to ask one agent. When you name nobody, each one is asked in turn, and an agent with nothing to add
  stays silent.
- An agent can ask another one by name. After six messages of theirs they wait for you: select **Go on** or **End**, or
  write something.
- Every agent in the group is given what all of you write there, so it goes to each of their services.

## Write from a phone's own messaging

A phone that uses Cloud Companion for [messaging](messaging.md) can write to an agent as to any other contact.

1. In **Settings → AI**, select **Edit** beside the agent.
2. Under **Reachable from your phones' own messaging**, choose the phone logins that may write to it. None is chosen at
   first.
3. On the phone, write to the address shown there, such as `agent.ada`.

What a phone login may do under **Settings → Connections** doesn't include agents. The choice here is the only one for them.

These logins are for old phones, whose connections can be weakly protected. Whoever uses a login you choose writes in the
same conversation as you, and can ask the agent what you wrote in it. For every other login, the address does not exist.

The whole answer arrives as one message, in several parts if the phone needs that. The answer to a phone goes only to the
login that wrote. Your text messages, your mail and messages from other networks reach an agent only when you put them in the
AI workspace. An agent never writes to a person.

## AI workspace

The AI workspace is one more workspace on the desktop, for questions about your own things: put agents in, and what they
may read, and ask. Turn it on in **Settings → AI**, on a device that can manage Cloud Companion, once you have an agent.
There is one workspace, and every device that is [allowed to](#which-devices-see-it) sees the same.

Open the **Overview** and drag things onto the **AI workspace** card at the top. Hold **Ctrl** and click to pick several
first, or use the menu of the right mouse button.

| You drag | What happens |
|---|---|
| An agent's conversation, from Events | The agent works there. |
| An event, a mail, a post or a text conversation, from Events | The agents can read it. |
| A window | It moves there, and the agents can read what it shows. |
| **Calendar** | You are asked: open it there, or add its feature. With the feature, agents read your events and prepare new ones. |
| **Chats** | You choose the agents, and the conversations they can read: text messages, and those of connected networks. Or you open it there. |
| Any other app | It opens there. |
| Text from another program | The agents can read it. |

For a file, select **Add to AI workspace** in its menu in **Files**. It must be a file of plain text.

Select the card to see what is in the workspace. Write your question below it. The newest answer shows in the same place, and
the whole conversation is in **Chats**, as **AI workspace**. The line under the field says what the agents can read, and
where each one runs: what is in the workspace goes there with your question.

- **Agents only read and prepare.** An event an agent prepared is a button: it opens the calendar's form, filled in, and you
  save it, or not. No agent can send, save, change or delete anything.
- Select **✕** to take something out. No agent can read it from then on. What was said about it stays in the conversation.
- A thing is read where it is, when an agent needs it. When it was deleted there, the workspace says so.
- A window is read when you ask, as it stands then. Passwords you typed are left out. The Browser and Android show a
  picture, which agents can't read.
- A text conversation stands there with its phone number, and agents get its newest 100 messages.
- Settings can't be put in.
- For an event that repeats, agents see only its first time.

A model that can't use tools is given the beginning of each thing instead, as much as it has room for. There is room for
8 agents, 40 things and 12 windows.

Turned off, everything is taken out of the workspace, and its windows move to the first one. The conversation stays in
Chats as a group.

### Which devices see it

A device sees the AI workspace and its conversation when its [list](access.md) has **AI models** and may read everything
that is in it. With a mail in the workspace, that is **Mail**; with a text conversation, **Text messages**. A window counts
as what it shows, and the calendar's feature as **Calendar**.

- On any other device the workspace says which access is missing. It shows nothing else there, and its conversation doesn't
  stand in **Chats**.
- What you take out still counts, because the conversation can tell of it. Select **Clear** in the conversation to end that.
  The messages above the line then show only on devices that may read what they were about.
- You can put in what your device may read. Text from another program counts as nothing, so it hides the workspace from no
  device.
- An answer ends when you take the device that asked the access to something in the workspace.
- To save an event an agent prepared, a device needs **Calendar** with **Read and change**.

The classic view has no workspaces. The conversation is in Chats there, and you can go on with it; what the windows on the
desktop show is not read then.

## Delete an agent

In **Settings → AI**, select **Delete** beside the agent. Its conversation is deleted too. What it wrote in groups stays
there until you delete the group.

Agents and their conversations are in Cloud Companion's database, with your other chats, and are part of its
[backups](hub.md#backup-and-restore).

## For client developers

A device needs `ai` in its [access list](access.md) for the addresses below, and `manage` for those marked **manage**.
Requests carry the `v2` signature of the device. Any other request gets `403`. When the list is the reason, the answer
also has `code: "access"`. An error is `{"error": "…"}`, a sentence that can be shown as it is. The welcome frame of a
server with agents has the feature `agents`.

| Request | Body | Answer |
|---|---|---|
| `GET /phe/agents` | | `{agents}`. A device with `manage` also gets `logins`, the names of the phone logins there are, and gets this answer without `ai` too. |
| `POST /phe/agents` | `{id, name, purpose, model, compact, logins, picture}` | **Manage.** The agent. No `id`: a new one. Fields you leave out stay as they are. `picture` is a `data:` URL of a JPEG or PNG image of up to 512 × 512 pixels, or empty to remove it. |
| `DELETE /phe/agents/{id}` | | **Manage.** |
| `GET /phe/agents/models` | | **Manage.** `{models: [{id, name, service, where}], problems: [{service, error}]}` |
| `GET /phe/agents/chats?q=` | | `{chats}`; with `q` also `found`, the ids of the conversations with those words and the place where they are |
| `POST /phe/agents/chats` | `{agent}` or `{title, members}` | `{id}`: the conversation with an agent, or a new group |
| `GET /phe/agents/chats/{id}?before=` | | `{chat, messages, more}`: the newest 60 messages, or those before a message id. `missing` is there when older messages are left out for this device, and says why. |
| `PUT /phe/agents/chats/{id}` | `{title, members}` | Changes a group |
| `DELETE /phe/agents/chats/{id}` | | |
| `POST /phe/agents/chats/{id}/send` | `{text}` | The answer comes as events |
| `POST /phe/agents/chats/{id}/retry` | `{message}` | |
| `POST /phe/agents/chats/{id}/archive` | `{on}` | |
| `POST /phe/agents/chats/{id}/{stop, goon, compact, clear, read}` | `{}` | |

`send` answers `409` while an answer is being written in a conversation with one agent.

**An agent**: `id`, `name`, `address`, `purpose`, `model`, `compact`, `logins` (for a device with `manage`), `where`
(empty when its service is not connected), `service`, `picture`.

**A conversation**: `id`, `kind` (`agent` or `group`), `name`, `title`, `members` (`id`, `name`, `gone`), `archived`,
`unread`, `last`, `last_role`, `last_sender`, `last_ts`, `where`, and:

- `state`: `writing`, `waiting` (for other answers to end), `compacting` or `paused` (a group that waits for the owner);
  `speaker` is the agent it is about, `next` those that are still to speak.
- `points`: from where on an agent remembers: `{kind, upto, agent}`, where `kind` is `clear` or `compact` and `upto` is
  the last message before the line.
- `workspace`: `true` for the conversation of the AI workspace.

**A message**: `id`, `chat`, `role` (`user`, `agent` or `note`), `sender` (an agent's id, or the phone login that
wrote), `body`, `ts`, `error`, and `state`: `writing`, `failed`, `stopped` (with an `error` when the list of the device
that asked changed), `full` (the conversation is too long for the model), or none when it is complete.
`buttons` is there when an answer in the AI workspace prepared something.

**Events.** Announce the topic `agents` in the `node` frame's `sync` ([Paired devices](nodes.md)). Read the conversations
after the server has confirmed it with the `nodes` event for your device, and again after every reconnection and
after every `access` frame. When `ai` is switched off, no more events come: remove what you show.

| `kind` | `data` | Meaning |
|---|---|---|
| `changed` | | The agents changed: read `/phe/agents` |
| `chat` | `chat` | A conversation is new or changed |
| `deleted` | `chat` | The conversation with this id is deleted, or this device can't see it now |
| `message` | `chat`, `message` | A message is new or changed; it takes the place of the one with its id |
| `text` | `chat`, `id`, `at`, `text` | More of an answer: `text` belongs at position `at`, in UTF-16 code units. When you have less than `at`, read the conversation. |
| `gone` | `chat`, `id` | A message is removed |
| `workspace` | `workspace` | The AI workspace changed; `workspace` is all of it, as `GET /phe/agents/workspace` gives it. Without `workspace`: remove what you show of it and read it again. |
| `again` | | Events were left out: read everything again |

### The AI workspace

The AI workspace is a group whose agents may read what is put into it. Its conversation is used like any other group, through
the addresses above. It is in `/phe/agents/chats`, and has `chat` events, once something was said in it.

| Request | Body | Answer |
|---|---|---|
| `GET /phe/agents/workspace` | | The workspace. A device with `manage` gets an answer without `ai` too. |
| `PUT /phe/agents/workspace` | `{on}` | **Manage.** The workspace. `400` without an agent. Off: everything in it is taken out, and its conversation becomes an ordinary group. |
| `POST /phe/agents/workspace/add` | `{agents, items, apps}` | The workspace. Everything is put in, or nothing. |
| `POST /phe/agents/workspace/remove` | `{agents, items, apps, windows}` | The workspace. Agents can't read what was taken out, also while they write. |
| `GET /phe/agents/workspace/chats` | | `chats`: the newest conversations that this device may read, text messages and those of connected networks, each with `ref`, `name`, `source` and `last_ts`. |
| `POST /phe/agents/workspace/ask` | `{text, zone, windows}` | The workspace. The answers come as events. `zone` is your time zone, such as `Europe/Berlin`. |

A device also needs to read every kind that is in the workspace, or that its conversation tells of since it was last
cleared. Otherwise `GET /phe/agents/workspace` gives only `on`, `can_be_on` and `missing`, a sentence that names the kinds;
every other request for it, or for its conversation, gets `403` with that sentence and `code: "access"`.

**The workspace**: `on`; `can_be_on` (there is an agent); `chat`, its conversation, once it has one; `items`, each with
`item` (its number), `kind`, `name`, `source` and, when it could not be read, `problem`; `apps`, those whose feature was
added, and `offered`, all that have one, each with `app`, `title`, `reads` and `prepares`.

**To add an item**, send `{kind, ref}`. What it is called is read on the server.

| `kind` | `ref` |
|---|---|
| `event` | The `href` of an event |
| `mail` | The id of a message |
| `file` | The path of a file in Files that has text |
| `post` | The id of a post in Feeds |
| `chat` | The connection and the address of a conversation, with a space between: `xmpp:3f2a bob@example.org`. For text messages `sms` and the `key` of the conversation. |
| `text` | None. Send the text itself as `text`: up to 20,000 characters |

There is room for 40 items and 8 agents. A device can add only what it may read itself.

**Windows** are for clients with a desktop. They are sent with a question, and are gone with the next one: up to 12, each
`{id, name, text}` with up to 20,000 characters, or `{id, name, picture: true}` when the window shows a picture. `id` says
which kind it counts as: `browse`, `chats`, `mail`, `calendar`, `contacts`, `files`, `photos`, `feeds`, `music` or
`android`. No other window can be sent.

**A button** is `{button, app, label, event}`. The event has `title`, `start`, `end`, `allday`, `location` and `notes`. Times
are in UTC; a whole-day event has days, and its `end` is the day after the last one. Nothing was saved: open your form for a
new event with these values, and let the user save it.
