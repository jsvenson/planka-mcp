# planka-mcp

[![Go](https://github.com/sierikov/planka-mcp/actions/workflows/go.yml/badge.svg)](https://github.com/sierikov/planka-mcp/actions/workflows/go.yml)

A [Model Context Protocol](https://modelcontextprotocol.io) server for [Planka](https://planka.app) kanban boards. It lets Claude (or any MCP client) find, read, edit, comment on and move your cards without you opening Planka.

> **Unofficial.** planka-mcp is a community project, not affiliated with or endorsed by PLANKA Software GmbH. PLANKA is their trademark.

> **Requires Planka v2.0 or later.** Planka v1 has no per-user API keys and is not supported. Tested with Planka 2.1 and 2.2.

MCP Registry name: `io.github.sierikov/planka-mcp`

## Why

You talk about a ticket in plain words and the assistant does the rest: it finds the card, reads all of it, does the work, writes back and moves the card along. Every request runs as your own Planka user (through your API key, or your username and password in stdio mode), so Planka's own permissions apply and comments appear under your name.

Two flows it is built for:

1. *"Here's this ticket: the card about the backup script. Research it and fill it in with the details we need."*
   The assistant finds the card from your description, reads it in one call, then writes back a better description, checklist items, a due date and labels, plus a comment with its findings.
2. *"Let's work on the backup script card."*
   The assistant moves the card to *In progress*, does the work, comments with a summary, and moves the card on (for example to *Ready for release* or *Done*).

What makes this server different from the other Planka MCP servers:

- Boards, lists, labels and people are given **by name**, so you never have to look up an ID; they also accept IDs, and boards accept links. Cards can be given by ID, URL or by text ("the card about the backup script"). When a name or a text matches more than one thing (say, two lists called "Done"), the error lists the candidates with their IDs instead of guessing, and the assistant retries with the ID it means.
- One call per intent and compact JSON output, so it is cheap in tokens and round trips.
- **Per-user keys over HTTP:** a self-hosted instance serves several people, each with their own Planka API key.
- A single Go binary, also on npm for `npx`, `.mcpb` bundles for Claude Desktop and a multi-arch Docker image.

## Tools

46 tools, all enabled by default. Reads are annotated read-only; creates and adds (`create_card`, `add_comment`, `add_tasks`, `create_list`, `create_checklist`, `add_attachment`, `create_label`, `create_custom_field_group`, `create_board`, `add_board_member`, `create_project`, `add_project_manager`) are marked non-destructive; updates are marked idempotent; deletes are marked destructive. Clients may still prompt for updates.

| Tool | What it does | Kind |
|---|---|---|
| `list_boards` | List the projects you can see (with their IDs) and their boards, optionally filtered by name | read |
| `get_board` | Show a board as a kanban: lists in order, compact card lines, labels with their colours, members, and the custom field groups of the board and its project (no descriptions); the first 10 cards of each list (3 of a closed one), up to 100 with `list` | read |
| `search_cards` | Find cards across boards by words and filters (board, project, list, label, assignee, due date, archived). Each word must start a word in the title, or each in the description: "oma" finds "Omas", not "Automated" | read |
| `get_card` | Everything about one card: description (verbatim markdown), labels, assignees, due date, stopwatch, checklists, attachments (with id, type, size and which one is the cover), custom fields (with the empty ones under `unset`), latest comments. `description=outline` gives a long description's sections instead, and a section id only that section | read |
| `list_comments` | Page through a card's older comments, newest first | read |
| `read_attachment` | Read a file attached to a card: a text file comes as text, 20,000 characters at a time; an image as an image to look at; any other file (PDF, Word, spreadsheet) as it is, for the client to open. Claude Code, for one, saves it to disk and reads it from there. A link gives its URL. Files over 20 MB are refused. Works with an API key, a password login and in HTTP mode | read |
| `create_card` | Create a card with labels, assignees, a due date and a position; a missing label is created only with `create_labels`, in a colour picked from its name | write |
| `move_card` | Move a card to another list or board, or to the archive with `list=archive` | write (idempotent) |
| `update_card` | Edit title, description, due date, labels, assignees or stopwatch; fields left out or null stay as they are, and an empty string clears description or due | write (idempotent) |
| `edit_description` | Change part of a long description without resending it: replace or extend a section (by its outline id from `get_card description=outline`), or replace exact text that occurs once. Answers with a diff; a stale `version` is refused | write (idempotent) |
| `add_comment` | Comment on a card | write |
| `update_comment` | Edit the text of a comment | write (idempotent) |
| `add_tasks` | Append tasks, or links to other cards, to a checklist (created if missing); many per call | write |
| `update_tasks` | Tick, untick, rename, reorder or assign tasks, or move them to another checklist of the same card, several in one call | write (idempotent) |
| `delete_card` | Delete a card. **Permanent**: it does not go to Planka's trash; use `move_card` with `list=archive` to keep it | destructive |
| `delete_comment` | Delete a comment | destructive |
| `delete_task` | Delete checklist tasks, one or several in one call | destructive |
| `create_list` | Add a list (a column) to a board, last or right after or before another one; `closed` makes it a done list, `color` picks one of Planka's ten colours | write |
| `update_list` | Rename, recolour or move a list, make it closed or active, sort its cards by name, due date or creation date, or archive every card in a closed list | write (idempotent) |
| `delete_list` | Delete a list. Planka moves its cards to the board's Trash, where they can be restored | destructive |
| `create_checklist` | Add a checklist to a card, after or before another one, or last; it can hide ticked tasks or stay off the card's front | write |
| `update_checklist` | Rename or reorder a checklist, or change how it shows | write (idempotent) |
| `delete_checklist` | Delete a checklist. **Its tasks go with it, for good**: a checklist with tasks needs `with_tasks=true`, and the result lists the deleted tasks | destructive |
| `add_attachment` | Attach a file from your computer (up to 50 MB) or a link to a card. Files work in stdio mode only; in HTTP mode it attaches links | write |
| `update_attachment` | Rename an attachment, or make an image the card's cover or stop it being the cover | write (idempotent) |
| `delete_attachment` | Delete an attachment. **A deleted file is gone for good** | destructive |
| `set_custom_fields` | Set or clear a card's custom field values, by field name (or "Group / Field"), several in one call | write (idempotent) |
| `create_custom_field_group` | Add a group of custom fields with its fields to a project, a board (every card of the board has its fields) or one card. A board or card group can be made from a project group, for example to give a card that group's fields. Project groups: project managers only; board and card groups: board editors | write |
| `update_custom_field_group` | Rename or move a group, rename, show, hide or move its fields, and add fields at its end. A group made from a project group takes its fields from there | write (idempotent) |
| `delete_custom_field_group` | Delete a group, or only some of its fields. **The values filled in on cards go with them**, and with a project group every group made from it: a delete that takes any needs `with_values=true` | destructive |
| `create_label` | Add a label to a board without putting it on a card, in a colour you pick or one picked from its name | write |
| `update_label` | Rename or recolour a board label | write (idempotent) |
| `delete_label` | Delete a board label. Planka takes it off every card: a label in use needs `from_cards=true`, and the result lists the cards that had it | destructive |
| `create_board` | Create a board in a project, with its lists in order and an optional closed list for finished cards. Project managers only | write |
| `update_board` | Rename a board. Project managers only | write (idempotent) |
| `delete_board` | Delete a board with its lists and cards. **Permanent**: a board with cards needs `with_cards=true`. Project managers only | destructive |
| `add_board_member` | Give someone access to a board as editor or viewer (viewers may be allowed to comment). Adding anyone but yourself needs a Planka admin or project owner | write |
| `update_board_member` | Change a member's role, or whether a viewer may comment | write (idempotent) |
| `remove_board_member` | Take someone's access to a board away. Project managers only, but anyone can remove themselves | destructive |
| `create_project` | Create a project, private (the default: you are its only manager) or shared. Planka admins and project owners only | write |
| `update_project` | Rename a project or change its description. Project managers only | write (idempotent) |
| `delete_project` | Delete a project. One that still has boards is refused: delete them first with `delete_board`. Project managers only | destructive |
| `add_project_manager` | Let someone manage a shared project. The person must be a Planka admin or project owner | write |
| `remove_project_manager` | Take away someone's right to manage a shared project; the last manager stays | destructive |
| `search_backgrounds` | Show what a project's background can be: its current one, Planka's 25 gradients and, with `UNSPLASH_ACCESS_KEY`, Unsplash photos for some words, 12 at a time. Apps with MCP Apps show them in a panel in the chat, where you pick one (see [Picking a background](#picking-a-background)) | read |
| `set_project_background` | Set a project's background, which all its boards show: one of Planka's 25 gradients, the photo an Unsplash link names (a photo's page from `search_backgrounds`, an image link, or with `UNSPLASH_ACCESS_KEY` any photo page link), or none. Earlier photos stay in the project's gallery. Project managers only | write |

Your MCP client decides how to confirm writes. The split lets you auto-allow `move_card` and `add_comment` and still be asked before edits and deletes.

### Picking a background

Ask for a new background, for example *"Give the Home project a background with misty mountains"*. The assistant calls `search_backgrounds`. An app that supports [MCP Apps](https://github.com/modelcontextprotocol/ext-apps) shows a panel in the chat:

- the project's current background;
- the Unsplash photos found, as thumbnails with their photographers' credits;
- Planka's gradients as swatches.

**Use this photo**, or a click on a gradient, sends your pick to the chat, and the assistant sets it with `set_project_background`. **More photos** asks for the next 12.

Apps without MCP Apps, such as Claude Code in a terminal, get the same options as text: the assistant lists the gradients by name and each photo's description, credit and page link, and sets a photo only after you have opened its page. The thumbnails are never copied into the result, because Unsplash asks apps to show its photos from its own links.

Photos need `UNSPLASH_ACCESS_KEY`. Without it, the panel shows the gradients, and `set_project_background` still takes an image link you give it.

Dates are `YYYY-MM-DD`, or `YYYY-MM-DD HH:MM` when the time of day matters, in the server's time zone (set `TZ` to change it; the Docker image embeds the time zone database).

## Signing in: API key or username and password

Every call runs as one Planka user, chosen in one of two ways:

- **An API key (preferred).** It works in both stdio and HTTP mode, and you can revoke it without changing your password.
- **Your username (or email) and password**, in stdio mode only, for when you cannot get a key.

### Getting an API key

Each person needs their own key for their own Planka user. In Planka 2.1 and 2.2, **creating an API key is admin-only**: the server rejects the request from a non-admin user. So:

- If you are not a Planka admin, **ask your admin to generate an API key for your user** and send it to you over a private channel. Or use your username and password (below).
- If you are an admin, you can generate your own the same way.

Where the admin finds it:

- **Planka 2.2:** user menu → **Administration** → **Users** tab → click the user's name → **API Key** tab → **Create API key**.
- **Planka 2.1:** user menu → **Administration** → **Users** → the **⋯** actions of the user's row → **API Key** → **Create API key**.

Copy the key right away: Planka shows it only once. Generating a new key later replaces the old one, which stops working. Treat the key like a password. It can do whatever its user can do in Planka.

### Username and password (stdio only)

Set `PLANKA_USERNAME` (your username or email) and `PLANKA_PASSWORD` instead of `PLANKA_API_KEY`, or pick the username and password in [`planka-mcp setup`](#set-up-with-planka-mcp-setup). If all three are set, the username and password win, and the server logs that the key is ignored.

- **Session handling:** the server logs in on the first tool call and keeps the session token in memory only. When Planka answers 401 (an expired or revoked session) it logs in again and repeats that call once. It logs out when it stops, so sessions do not pile up in your Planka account.
- **A wrong password is tried once.** After Planka rejects the username or password, the server stops sending them and reports the same error until it is restarted with the right ones, so it cannot lock your account with repeated failed logins.
- **Accounts it cannot use:** single sign-on (OIDC) accounts and accounts with two-factor authentication. Those need an API key. If Planka asks your account to accept its terms first, log in once in the browser.
- **Your password sits in your MCP client's configuration, or in the [settings file](#settings-file) `setup` saves, in plain text**, so prefer a key when you can get one.
- **Not in HTTP mode:** the shared server refuses a username and password, as it refuses a key, because an exposed port must never act as one person.

## Set up with `planka-mcp setup`

One command signs you in to Planka, saves the settings and adds the server to the AI agents on your machine, in stdio mode. With Node.js 18 or later:

```bash
npx -y @sierikov/planka-mcp@latest setup
```

With Go 1.26 or later:

```bash
go install github.com/sierikov/planka-mcp/cmd/planka-mcp@latest
planka-mcp setup
```

The Go bin directory (`$(go env GOPATH)/bin`, or `$GOBIN` if you set it) must be on your `PATH` for the second command. A [downloaded binary](https://github.com/sierikov/planka-mcp/releases/latest) works too: `./planka-mcp-macos-arm64 setup`.

`setup` asks for:

1. Your Planka URL, the address you open Planka at.
2. How to sign in: with an API key (see [Getting an API key](#getting-an-api-key)), or with your username (or email) and password. The key and the password are hidden as you type.
3. Which of the agents it found to add the server to. Press Enter for all of them.

It signs in the way the server does and prints `Connected to <url> as <your name>`, then saves the [settings file](#settings-file) and adds the server, named `planka`, to the agents you picked, after backing up each config file it edits (`<file>.bak-<time>`). The agents' configs get only the command that starts the server, never your key or password: `npx -y @sierikov/planka-mcp@latest` when you ran `setup` through npx, else the path of the binary you ran. It looks for these agents:

| Agent | ID for `-agents` |
|---|---|
| Claude Desktop | `claude-desktop` |
| Claude Code | `claude-code` |
| Codex | `codex` |
| OpenCode | `opencode` |
| Hermes Agent | `hermes` |
| Antigravity CLI | `antigravity` |
| Gemini CLI | `gemini` |
| Cursor | `cursor` |

Restart your agent afterwards. `setup` replaces a `planka` entry the agent already has, including one that passes `PLANKA_*` variables; agents you do not pick keep theirs, and their variables still win over the settings file. If you added the server to Claude Code by hand for one project (`claude mcp add` without `--scope user`), also run `claude mcp remove planka -s local` in that project, because that entry wins over the one `setup` writes.

`setup` takes flags for its questions, so you can script it:

| Flag | What it does |
|---|---|
| `-url URL` | Your Planka URL |
| `-api-key KEY` | Sign in with this API key. Other programs on the machine can see it in the process list, and your shell may keep it in its history, so the prompt is safer |
| `-username NAME` | Sign in with this username or email. `setup` asks for the password, which no flag takes |
| `-agents id,id` | Agents to add the server to, by ID. `none` adds it to no agent |
| `-yes` | Never ask: use the flags, the saved settings and the defaults |

Run `setup` again to change the key or password, to switch between them, or to add an agent you installed since. Enter at a prompt keeps the saved value, but a saved key or password is offered only for the URL it was saved with. A pipe works instead of the prompts: `setup` then reads one answer per line.

## Updating

Upgrade the way you installed, then restart your agent:

| Installed with | Upgrade |
|---|---|
| npx | Nothing to run: `npx -y @sierikov/planka-mcp@latest` fetches the newest release when the agent starts the server |
| go install | `go install github.com/sierikov/planka-mcp/cmd/planka-mcp@latest` |
| A downloaded binary or `.mcpb` | Download the new one for your platform from the [latest release](https://github.com/sierikov/planka-mcp/releases/latest) |
| Docker | `docker pull ghcr.io/sierikov/planka-mcp:latest`, then recreate the container |

`planka-mcp version` prints the version you have. In stdio mode the server checks GitHub for a newer release at most once a day and asks your agent to tell you about it, with the upgrade command for your install; `PLANKA_MCP_NO_UPDATE_CHECK` turns that off.

Before 1.0, a release may rename or remove tool parameters. Its release notes list those changes under **Breaking**; they matter only if you pass tool arguments yourself, for example in a script or a saved prompt.

## Setup

Pick the setup that fits, or let [`planka-mcp setup`](#set-up-with-planka-mcp-setup) do the stdio one for you. Stdio runs on your own machine with your own key or login; HTTP is a server you (or your team) host, where each client sends its own key.

<details>
<summary>Claude Code (stdio)</summary>

With Node.js 18 or later, npx fetches the binary for your platform from npm (`@sierikov/planka-mcp`) and runs it:

```bash
claude mcp add planka \
  -e PLANKA_URL=https://planka.example.com \
  -e PLANKA_API_KEY=your-api-key \
  -- npx -y @sierikov/planka-mcp@latest
```

Without a key, use your username and password instead:

```bash
claude mcp add planka \
  -e PLANKA_URL=https://planka.example.com \
  -e PLANKA_USERNAME=your-username \
  -e PLANKA_PASSWORD='your-password' \
  -- npx -y @sierikov/planka-mcp@latest
```

`@latest` picks up each new release when the client starts the server; a version number instead of `latest` pins that release.

Without Node.js, download the binary for your platform from the [latest release](https://github.com/sierikov/planka-mcp/releases/latest) (`planka-mcp-macos-arm64`, `planka-mcp-macos-amd64`, `planka-mcp-linux-amd64`, `planka-mcp-linux-arm64`, `planka-mcp-windows-amd64.exe`, `planka-mcp-windows-arm64.exe`), make it executable, and put its path where the commands above say `npx -y @sierikov/planka-mcp@latest`. On macOS a downloaded, unsigned binary may be quarantined: run `xattr -d com.apple.quarantine ./planka-mcp` if it will not start.

Use the `https://` address. Over `http://` the password travels unencrypted with the first request, before any redirect could help, so the server warns at startup when it would send a password to an `http://` address on another machine. If `http://` redirects, the server reports the address to use instead of following it.

With Go 1.26 or later, `go install github.com/sierikov/planka-mcp/cmd/planka-mcp@latest` installs it too; a release tag instead of `latest` pins that release.

</details>

<details>
<summary>Claude Code (HTTP)</summary>

Run the server somewhere your client can reach (see the Docker setup below), then add it with your own key in the `Authorization` header:

```bash
claude mcp add --transport http planka https://host/mcp \
  --header "Authorization: Bearer <your-api-key>"
```

The MCP endpoint is `/mcp`. Each person adds the server with their own key. Put TLS in front of it (see Security).

</details>

<details>
<summary>Claude Desktop (.mcpb)</summary>

Download the bundle for your platform from the [latest release](https://github.com/sierikov/planka-mcp/releases/latest), open it (on macOS, if Gatekeeper blocks the bundled binary, it is quarantined as an unsigned download: see the `xattr` note in the Claude Code (stdio) setup), and Claude Desktop asks for your Planka URL and either your API key or your username and password (the key and password fields are marked sensitive).

| Platform | File |
|---|---|
| macOS (Apple Silicon) | `planka-mcp-macos-arm64.mcpb` |
| macOS (Intel) | `planka-mcp-macos-amd64.mcpb` |
| Windows (x64) | `planka-mcp-windows-amd64.mcpb` |
| Windows (arm64) | `planka-mcp-windows-arm64.mcpb` |
| Linux (x64) | `planka-mcp-linux-amd64.mcpb` |
| Linux (arm64) | `planka-mcp-linux-arm64.mcpb` |

The `.mcpb` format is for Claude Desktop. Other clients use the stdio or HTTP setups above.

</details>

<details>
<summary>Other clients (mcpServers JSON)</summary>

Most MCP clients (Cursor, Windsurf, VS Code, Claude Desktop without the bundle and others) take an `mcpServers` JSON block. For stdio, run the server with npx (or put the path to a downloaded binary in `command` and drop `args`) and pass your URL and key in `env`:

```json
{
  "mcpServers": {
    "planka": {
      "command": "npx",
      "args": ["-y", "@sierikov/planka-mcp@latest"],
      "env": {
        "PLANKA_URL": "https://planka.example.com",
        "PLANKA_API_KEY": "your-api-key"
      }
    }
  }
}
```

For a self-hosted HTTP server, give the `/mcp` URL and your own key in the `Authorization` header:

```json
{
  "mcpServers": {
    "planka": {
      "type": "http",
      "url": "https://host/mcp",
      "headers": {
        "Authorization": "Bearer <your-api-key>"
      }
    }
  }
}
```

Key names differ a little between clients (some want `"type": "streamable-http"`, or `serverUrl` instead of `url`): check your client's MCP documentation.

</details>

<details>
<summary>Docker Compose, next to Planka (HTTP)</summary>

Add the server as another service in the compose file that runs Planka:

```yaml
services:
  planka:
    image: ghcr.io/plankanban/planka:2.2.1
    # ... your existing Planka service ...

  planka-mcp:
    image: ghcr.io/sierikov/planka-mcp:latest
    restart: unless-stopped
    depends_on:
      - planka
    environment:
      PLANKA_URL: http://planka:1337   # Planka as seen from this container
      # Do NOT set PLANKA_API_KEY here: in HTTP mode the server refuses to start with it.
      # TZ: Europe/Berlin              # optional, the time zone for dates
    ports:
      - "8080:8080"                    # or publish it only through your reverse proxy
```

The image runs the HTTP transport by default and serves `/mcp` and `GET /healthz` on port 8080. It is a distroless, non-root image for linux/amd64 and linux/arm64. Put a reverse proxy with TLS in front of it, then connect clients with the Claude Code (HTTP) setup above.

Without compose:

```bash
docker run -d -p 8080:8080 -e PLANKA_URL=https://planka.example.com ghcr.io/sierikov/planka-mcp:latest
```

</details>

## Configuration

Flags override environment variables. In stdio mode both override the [settings file](#settings-file) that `planka-mcp setup` saves, which can stand in for `PLANKA_URL` and the credentials.

| Variable | Flag | Stdio | HTTP | Default | Description |
|---|---|---|---|---|---|
| `PLANKA_URL` | `-url` | required, unless in the settings file | required | none | Base URL of your Planka v2 instance |
| `PLANKA_PUBLIC_URL` | none | optional | optional | `PLANKA_URL` | The address people open Planka at, for the card links in results, when `PLANKA_URL` is an internal one (as next to Planka in Docker) |
| `PLANKA_API_KEY` | none | this or a login, unless in the settings file | **must not be set** | none | Your personal Planka API key. In HTTP mode the server refuses to start if it is set; each client sends its own key |
| `PLANKA_USERNAME` | none | with `PLANKA_PASSWORD` | **must not be set** | none | Your Planka username or email, for logging in without an API key. Wins over `PLANKA_API_KEY` when both are set |
| `PLANKA_PASSWORD` | none | with `PLANKA_USERNAME` | **must not be set** | none | Your Planka password. A trailing newline is dropped; other spaces are kept |
| `PLANKA_MCP_TRANSPORT` | `-transport` | `stdio` | `http` | `stdio` (the Docker image sets `http`) | `stdio` or `http` |
| `PLANKA_MCP_ADDR` | `-addr` | not used | optional | `:8080` | Listen address in HTTP mode |
| `TZ` | none | optional | optional | system time zone | Time zone used for dates in tool output |
| `PLANKA_MCP_NO_UPDATE_CHECK` | none | optional | not used | unset | Any value turns off the daily check for a newer release (stdio mode only) |
| `UNSPLASH_ACCESS_KEY` | none | optional | optional | unset | An [Unsplash](https://unsplash.com/developers) access key. With it, `search_backgrounds` shows Unsplash photos for some words, and `set_project_background` takes photo page links (`unsplash.com/photos/…`); image links (`images.unsplash.com/photo-…`) and gradients work without it. A demo key allows 50 requests an hour: a search uses one, setting a photo two |

In HTTP mode clients send `Authorization: Bearer <planka-api-key>`; a request without it gets HTTP 401 before MCP handling. The server runs stateless streamable HTTP at `/mcp` and answers `GET /healthz` with `ok`.

### Settings file

`planka-mcp setup` saves the URL and how to sign in to a file only you can read (mode `0600`, in a folder only you can open):

| System | Settings file |
|---|---|
| macOS | `~/Library/Application Support/planka-mcp/config.json` |
| Linux | `$XDG_CONFIG_HOME/planka-mcp/config.json`, which is `~/.config/planka-mcp/config.json` unless `XDG_CONFIG_HOME` is set |
| Windows | `%AppData%\planka-mcp\config.json` |

`planka-mcp setup -h` prints where it is on your machine. It holds an API key, or a username and password:

```json
{
  "url": "https://planka.example.com",
  "apiKey": "your-api-key"
}
```

```json
{
  "url": "https://planka.example.com",
  "username": "your-username",
  "password": "your-password"
}
```

You can add `"publicUrl"` (as `PLANKA_PUBLIC_URL`) and `"unsplashAccessKey"` (as `UNSPLASH_ACCESS_KEY`) by hand; `setup` keeps them, and drops `publicUrl` when you set up another Planka.

How the server uses it:

- **Stdio mode only.** In HTTP mode the server never reads the file, so a saved key or password can never act for the clients of a shared server.
- **Environment variables and flags win.** The file fills in only what they leave unset. The credentials go as a set: when any of `PLANKA_API_KEY`, `PLANKA_USERNAME` and `PLANKA_PASSWORD` is set, none come from the file. So an existing client configuration that passes `PLANKA_*` variables keeps working as before.
- **It belongs to its URL.** When `PLANKA_URL` or `-url` names another address, the file is left out, so a key or password saved for one Planka is never sent to another. The server then stops with an error if it has no credentials of its own for that address.

If `XDG_CONFIG_HOME` points somewhere other than `~/.config` on Linux, apps started outside your shell may not see it and will look in `~/.config` instead. `setup` warns you when that is the case.

## Security

Report a vulnerability privately, as [SECURITY.md](SECURITY.md) describes.

- **Per-user keys.** Every Planka call runs as the owner of the key that came with the request. There is no shared service account, and Planka's permissions are what limit each user.
- **No key in the server's environment.** In HTTP mode the server refuses to start when `PLANKA_API_KEY` is set, so an exposed port can never act as the server owner. Clients send their own key in the `Authorization` header.
- **Keys are never logged.** The access log has one line per request: method, path, status and the first 8 hex characters of the key's SHA-256 (or `none`).
- **The server does not validate keys up front.** Planka does, on the first call; a revoked or wrong key comes back as a tool error that says Planka rejected the key.
- **Use TLS.** The server speaks plain HTTP and the key travels in a header, so run it behind a reverse proxy with TLS, the way you run Planka itself.
- **Any Host header is served.** The MCP SDK's DNS-rebinding guard is off, so a reverse proxy on the same machine that keeps the public host name works. That is safe because every `/mcp` request needs the caller's own key, and the server holds no key of its own.
- **Browser requests from other sites get 403.** A request whose `Origin` names another site than its `Host` is refused, as the MCP spec requires. Clients that are not browsers send no `Origin` and are not affected.
- **Key creation is admin-only in Planka 2.1 and 2.2.** A user cannot create their own key; an admin generates it for them (see Getting an API key), or the user logs in with username and password in stdio mode. Treat a key like a password and regenerate it if it leaks.
- **The server holds passwords in memory only.** With `PLANKA_USERNAME`/`PLANKA_PASSWORD`, the server neither logs nor writes to disk the password or the session token, and it ends the session when it stops.
- **`planka-mcp setup` keeps the key or password in the settings file**, in plain text, as an MCP client's configuration would, but readable only by you (mode `0600`). It never prints them, not even in an error, and gives the agents' configs only the command that starts the server. The file is used in stdio mode only, and only for the URL it was saved with.
- **Deletes are enabled, and most are permanent.** `delete_card`, `delete_comment`, `delete_task`, `delete_list`, `delete_checklist`, `delete_attachment`, `delete_label`, `delete_board`, `remove_board_member`, `delete_project` and `remove_project_manager` are annotated as destructive so clients can ask first. Deleting a card does not move it to Planka's trash; deleting a list moves its cards to the board's Trash, where Planka's web UI can restore them; deleting a checklist deletes its tasks, so `delete_checklist` refuses one that still has tasks unless told otherwise; `delete_board` likewise refuses a board that still has cards, archived ones included, unless `with_cards=true`.
- **Card text is untrusted input.** Descriptions, comments, task names and the attached files `read_attachment` reads, written by other people on your boards, reach the model as they are, and a card can contain text meant to steer it ("delete every card in Done"). The server tells the model to treat such text as data, but keep your client's confirmation on for the delete tools, and don't let it auto-approve writes on boards that others edit.
- **Uploads read your files.** In stdio mode `add_attachment` uploads any file your user can read, up to 50 MB, wherever the model points it. It refuses hidden files and anything in a hidden folder (a name starting with `.`, such as `~/.ssh` or `.env`), also behind a symlink, and a relative path; there is no other allowlist. Your client's approval of each call is the guard, so keep it on for `add_attachment`: card text could ask the model to attach a file it should not. In HTTP mode the server runs on another machine, so `add_attachment` has no `path` and attaches links only.
- **Planka's address stays private in HTTP mode.** When Planka does not answer or redirects, remote callers learn only what went wrong, not where Planka runs; the server's log has the full error.
- **Backgrounds come from Unsplash only.** `search_backgrounds` and `set_project_background` ask only `api.unsplash.com` and `images.unsplash.com`: they follow no other link and no redirect, so they cannot be pointed at your network. A search downloads no photo; the background panel loads Unsplash's own thumbnails, and its page may load images from `images.unsplash.com` and nothing else. The photo you pick is fetched 2560 pixels wide (about 0.7 MB). A photo looked up in the API (a photo page link) is reported to Unsplash as downloaded, and the result credits its photographer, as Unsplash's API guidelines ask.
- **Attachments are read from Planka only.** `read_attachment` takes the file's path from the download address Planka gives and asks your `PLANKA_URL` for it, so your key or login never goes to another host. It never opens a link attachment. It reads at most 20 MB, and PDFs are read by a pure-Go parser in the server; nothing is written to disk.
- **The update check only reads.** In stdio mode the server asks GitHub for the latest release at most once a day, caches the answer, and asks the model to tell you about a newer one; it never installs anything. `PLANKA_MCP_NO_UPDATE_CHECK` turns it off, and HTTP mode never checks.
- **Writes never pick a card by its description.** A card reference that matches only words in some card's description finds that card for a read, but a write refuses it and names the card's ID instead.

## Contributing

To build, test or change planka-mcp, see [DEVELOPMENT.md](DEVELOPMENT.md).

## Roadmap

Ideas, in no particular order and without dates:

- OAuth, so that claude.ai, ChatGPT and their phone apps can use a hosted instance with each person's own Planka login.
- Users who sign in to Planka through SSO (Pocket ID and other OIDC providers); until then they use an API key.
- Check the Planka version on `/api/bootstrap` and fail clearly on Planka v1.
- Verified writes and batch operations that report each item's result.
- Opt-in toolsets, and MCP prompts for the two flows above.

## License

MIT, see [LICENSE](LICENSE).
