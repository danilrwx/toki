<!--
Copyright 2026 Daniil Antoshin
SPDX-License-Identifier: Apache-2.0
-->

# Toki field guide

[Quick start](../README.md#quick-start) · [Login](#login) · [Terminal](#terminal) · [Sessions](#sessions) · [Models](#models) · [Usage and cache](#usage-and-cache) · [Plugins and MCP](#plugins-and-mcp) · [Skills](#skills) · [Local data and limits](#local-data-and-limits)

> **Toki runs Bash and MCP tools without confirmation or a sandbox.** Work in an isolated environment. The selected provider receives your prompts, active skills and tool results. Local session files and saved credentials may contain sensitive data.

## Updates

Stable builds check GitHub Releases in the background when an interactive chat opens. After a successful check Toki waits a day; after an error it can try again on the next launch at least an hour later. Network failures are quiet. Verification and installation errors appear in the chat. Print mode and development builds never check automatically.

`tk update` checks immediately. A release build with a pinned Ed25519 key verifies the signature over the version, platform archive name and SHA-256 digest, checks the downloaded archive against that digest, then atomically replaces `tk` for the next launch. It preserves ordinary permission bits. The installation directory must be writable. **Without a pinned key, stable builds only notify**, including tagged `go install` builds. Use the original installation method to update them. The initial shell installer checks release checksums, not a pinned signature.

The welcome screen shows the animated Midnight ibis over a dim ASCII wave. The bird scales with the terminal, up to 78 columns by 38 rows. In wide terminals, dim ASCII ripples expand from one point below the bird and continue past the edges. If the pane is too small for the ibis, Toki shows only the editor. The input stays at the bottom, below the ibis. The ibis stays visible while you type. Send the prompt or insert a newline to dismiss it.

To disable automatic checks or the animated welcome screen, use `~/.config/toki/config.yaml`:

```yaml
update:
  automatic: false
ui:
  welcome: false
```

Both default to `true`. `/settings` saves changes to the active configuration file. `TOKI_AUTO_UPDATE=0` and `TOKI_WELCOME=0` take precedence. Disabling checks cancels an outstanding check, not an already completed installation.

## First run

When no config exists, first chat or print use writes `~/.config/toki/config.yaml` with mode `0600` and stops **before making a request**. On subsequent launches, interactive `tk` can show the login or model picker even before you replace the placeholder. The generated template uses a reserved, non-routable placeholder domain. Replace `base_url` with your provider’s API prefix before configuring credentials:

```yaml
default: work
providers:
  team:
    base_url: https://api.example.invalid/v1
    key_env: WORK_API_KEY
    discovery: true
aliases:
  work: team/YOUR_MODEL_ID
```

Set `base_url` to the API prefix **without** `/chat/completions`. Export the variable named by `key_env` in your shell. Try `tk models team` if the server supports discovery. Replace `YOUR_MODEL_ID` with a model that supports function calls. Keep the key itself out of YAML. Run Toki from the directory you want it to work in.

```sh
tk                                     # interactive chat
tk 'Find the source of the test failure' # start with a task
tk -r                                  # pick a saved session here
tk -c                                  # continue the last active session here
tk -p 'Explain the package layout'      # answer once and exit
git diff | tk -p 'Review this diff'     # stdin is data, not a second prompt
```

In print mode, stdout contains the final answer; intermediate assistant messages, commands and diagnostics go to stderr. Input from a pipe is limited to 1 MiB of UTF-8. **Print mode still runs Bash and saves a session.**

## Shell completion

For the current Bash session:

```bash
source <(tk completion bash)
```

To load it automatically, add that line to `~/.bashrc`. If you already use `bash-completion`, you can instead install a local copy:

```bash
mkdir -p ~/.local/share/bash-completion/completions
tk completion bash > ~/.local/share/bash-completion/completions/tk
```

Try `tk --mo<Tab>`, `tk --model openai/gpt-6<Tab>`, `tk --session <Tab>`, `tk --skill <Tab>` or `tk mcp login <Tab>`. Tab reads built-in names, local config and cached catalogs; a suggestion is not proof of access. It never refreshes a catalog, starts an MCP server, creates a config or sends a prompt. Session suggestions are IDs only, scoped to the current directory. Bash completes paths for `--config` and local `install` sources.

For Zsh (with `compinit` loaded): `source <(tk completion zsh)`. For Fish: `tk completion fish | source`.

## Local command-line tools

`tk` opens the chat; `tk "prompt"` opens it with a first message. Use `tk -p` for scripts and pipes. If a prompt is also a command name, `tk -- login` opens the chat with that prompt and `tk -p login` prints the model answer; `tk login` alone starts authorization. `tk COMMAND --help` takes you to the relevant syntax.


- `tk doctor` checks paths, dependencies and authorization presence without reaching any provider. `tk whoami` reports local credential sources, not verified account identities.
- `tk config show` prints a fixed allowlist of effective settings, not the raw YAML. `tk config validate` checks the config and MCP manifests. `tk config edit` opens the file with `VISUAL` or `EDITOR`. Use `tk config --config FILE validate` for a custom file.
- `tk sessions list` and `tk usage` scope their results to the current directory. Use `tk sessions --json list` or `tk sessions list --json` for JSON output. `tk sessions --json export ID` emits JSONL; without the flag export is Markdown. Exports include conversation text, commands and local diagnostics, but not image payloads or tool results. Review before sharing.
- `tk sessions remove ID` removes an unlocked chat and its artifacts. `tk sessions prune --older-than 720h` previews old chats; pass `--apply` to delete them. Age refers to the last selection, not the conversation's token usage or an individual request time. For a draft-only chat, age starts at the last draft edit.
- `tk --no-color` or `NO_COLOR=1` turns off TUI styling. See the [man page](man/tk.1), available in release archives.

## Login

Type `/login` in chat, choose a [built-in or configured provider](providers.md#built-in-connections) and press Enter. Use `/logout` to remove its **local** credential. Neither command sends a prompt. Never type a key or a callback URL into the chat editor.

**ChatGPT subscription:** `openai` is built in unless the name is already in use. No API key is required. If the selected model is available to your account, you can start like this:

```sh
tk login openai
tk models openai                # local suggestions, not a subscription check
tk --model openai/gpt-6.3-astra   # example; use an ID available to your account
tk logout openai                 # optional: forget the local login
```

Open the printed URL in a browser on the same machine and complete sign-in within five minutes. Toki listens on `127.0.0.1:1455` and requires the ChatGPT direct-access grant. It uses OpenAI Responses, not another CLI's login. Signing in does not change the active model or send the previous chat. Toki opens the model picker after login in an empty chat. For an existing conversation press Ctrl+P and type `openai/`. To keep the conversation on a new connection, select **Switch & share chat** in the model picker. **`openai-api/` is separate and uses paid API credentials.**

**API keys:** for named Bearer providers, use `/login` or `tk login team` and enter the key at the hidden terminal prompt. When discovery is enabled, saving a key requests that provider’s model list once, not a generation. The key stays saved even if the catalog is unavailable. An exported `key_env` takes precedence; unset it before saving a key. `tk login` lists available sign-in options. `tk logout team` does not unset shell variables or revoke credentials at the provider.

Toki stores credentials in private files, **not an encrypted keychain**. Bash runs as your user and can read them. See [authentication details](providers.md#authentication) for profile isolation, manual setup and limitations.

## Terminal

Set `TOKI_WELCOME=0` to skip the animated ibis in new chats. Typing dismisses it immediately.

Type `/` for the command menu or `/help` for shortcuts. Use ↑/↓ to select, Tab to complete and Enter to run. In lists and scrollable panels, Ctrl+P and Ctrl+N work like ↑ and ↓. Outside menus, Ctrl+P opens the model picker. By default, the interface uses your terminal palette. Code fences with a recognized language tag (such as `go`, `python`, or `diff`) get syntax highlighting. Styling is display-only: the code block’s Copy button copies plain code, and saved responses and `-p` output keep the original Markdown.

| Action | Key or command |
|---|---|
| Run Bash without a model request | `!command` adds the command and output to context; `!!command` displays output only |
| Send a prompt / insert a newline | Enter / Ctrl+J or Alt+Enter |
| Search project files / saved conversations | `@` / `@@` at the end of the draft |
| Recall a prompt / search prompt history | ↑/↓ on empty input / Ctrl+R |
| Edit the draft externally while idle | Ctrl+G, using `$VISUAL` or `$EDITOR` |
| Edit an earlier request in a new branch | Double Esc (within 600 ms) or Tab on empty input → ↑/↓ → Enter → edit → Enter |
| Inspect MCP servers, tools and OAuth logins | `/mcp` |
| Sign in / forget a local login | `/login` / `/logout` |
| Open quick settings | `/settings` |
| Customize the status line | `/statusline` |
| Choose a model / reasoning level | Ctrl+P or `/model` / `/reasoning` |
| Show full MCP tool names and Bash commands | Ctrl+O or `/bash` |
| Clear the screen without deleting scrollback | Ctrl+L or `/clear`; scroll up or press PgUp to see earlier messages |
| Jump to your previous / next message | Alt+PgUp / Alt+PgDn |
| Scroll / jump to the beginning or end | Wheel or PgUp/PgDn / Ctrl+Home or Ctrl+End |
| Paste a screenshot or text | Ctrl+V or `/paste` |
| Copy text to clipboard | Left drag and release, or double-click to copy a whole line without surrounding whitespace |
| Copy the last answer as Markdown | `/copy` or Alt+C (`/clip` also works) |
| Quote text in the draft | Right drag and release, or double right-click to quote a whole line |
| Select text for native copy | Shift+drag, or `/mouse` then drag |
| Cancel the active turn / quit while idle | Esc / Ctrl+D to save a draft and exit, or `/exit` or `/q` (during a response, exits after it finishes; repeat to cancel) |
| Suspend Toki and resume from the shell | Ctrl+Z, then `fg` |

**Model and reasoning.** In the model panel, ←/→ previews a reasoning level and Enter applies the selection. Esc discards it. Recently selected models move up the unfiltered list during this run. During a response, `/model`, `/reasoning`, and `/rename` apply after the response, before queued messages. `/help`, `/status`, `/search`, `/prompts`, `/statusline`, `/bash`, `/clear`, and `/mouse` are available immediately. Commands that need to modify or inspect the live conversation remain unavailable until the response ends. Type `/` for `/model` and `/reasoning` at the top of the menu. The status line keeps the model and reasoning level ahead of token counts and limits when space is tight.

The activity line shows total elapsed time, the current action and its elapsed time. It distinguishes waiting for the model, running Bash, calling MCP and streaming a reply.

**Chat search.** `/search TEXT` labels matches by source. Tab and Shift+Tab cycle through sources. Enter jumps to a result, F3 advances through that result set, and Alt+F3 goes back.

**Tool inspector.** While idle, `/tools` lists completed calls, newest first. Enter opens one recorded result, not a new invocation. Ctrl+D and Ctrl+U move down and up by half a page in both the list and the result. C copies the command and O copies the recorded output. Results may be shortened. Older sessions may lack timing and outcome data. Esc goes back.

**MCP calls.** In the live chat, Toki groups consecutive calls to the same tool. For example, `Loop  read_post ×6` means six calls to `mcp__loop__read_post`. Press Ctrl+O to see each call with its full name. Press Ctrl+O again to return to the compact view.

The input hint distinguishes shared and private Bash output. During a response, the hint explains how to redirect the current task or queue a new one.

**Local Bash.** At an idle prompt, enter `!git status` to share a result with the next model request, or `!!git status` to keep it out of the journal and model context. Both run immediately in the project with the configured Bash environment, timeout and output limit. Pasted and multiline commands require a second Enter. Esc cancels the process but cannot undo its effects. `!!` is not a sandbox: files and changes remain accessible to later commands.

**Secret warning.** Toki checks outgoing prompt text locally, including expanded pastes, queue entries and steering. For a likely key, token or password, edit the text or repeat the same send shortcut to confirm. Noninteractive requests fail instead. `!` runs locally but withholds a suspected secret from the conversation. These checks are heuristic. They don't inspect images or automatically screen agent tool calls and results.

**Draft recovery.** Ctrl+D saves unsent text and images locally before quitting. Reopen the session with `tk -r` or `/resume` to review the draft. Nothing is sent automatically. A new chat with only a draft appears as `Draft` in `/resume` and does not replace the last active chat. Existing conversations also save changes on the 15-second idle check and on chat switches. Drafts are stored unencrypted in a private `draft.json` next to the journal. Bash and slash commands, edits of earlier turns and suspected secrets are not saved as drafts.

**Temporary provider errors.** During automatic backoff, the activity line shows the HTTP status, countdown and next attempt. Esc cancels the wait. On HTTP 429, 502, 503 or 504, Toki retries the same model request up to twice after 1 and 2 seconds. A longer `Retry-After` takes precedence; over 30 seconds, Toki stops instead. Esc cancels the wait. There is no automatic replay of tools or partial streams. Reported usage, explicit quota exhaustion and cache refreshes disable retries.

**Quick settings.** `/settings` shows categories, current values and an explanation of the selected setting. In the unfiltered list, Space toggles a checkbox. Choose Status line to open its editor. Type to filter, use ↑/↓ and Enter to choose, and Esc to go back. Enter saves the choice to the active configuration file, including a custom `--config` file. For example, `/settings extended off` sets `context.extended: false` immediately and on future launches. Mouse and Bash display use `ui.mouse` and `ui.show_bash`. `/settings effort low` saves `low` for the active model and applies it immediately. Other models keep their own defaults. `/reasoning` (also `/effort`) overrides it for the current chat. New chats use the saved default, and resumed chats keep their override only if that default has not changed. Model sets the launch default in `<config>.default-model` without switching the current chat. Use `/model`, `/effort`, `/mouse` or `/bash` for changes that leave these defaults alone. `keepalive` can incur charges; `environment all` may expose credentials. Existing `allow` and `deny` rules still apply.

### Themes

The default `ui.theme: ansi` keeps the terminal palette and does not query the terminal background. Select a built-in Base16 palette in the config:

```yaml
ui:
  theme: github-dark
  code_background: true
```

Built-in themes are `ansi`, `github-dark`, `github-light`, `gruvbox-dark`, `gruvbox-light`, `solarized-dark`, `solarized-light`, `dracula`, `nord`, `catppuccin-mocha` and `catppuccin-latte`. Named themes set foreground and background colors in the chat. They require a terminal that supports RGB colors. `ui.code_background` defaults to `false`. It shades code rows and the Copy header when a named theme is active. It has no effect with `ansi`. `--no-color` and `NO_COLOR` disable all colors. Run `/reload` after editing the config or a theme file.

To add a theme named `new`, create `$XDG_CONFIG_HOME/toki/themes/new.yaml`. If `XDG_CONFIG_HOME` is unset or not absolute, use `~/.config/toki/themes/new.yaml`. The filename must contain only lowercase letters, digits, underscores and hyphens, and must start with a letter or digit. It must not match a built-in theme. Use six-digit hexadecimal strings for all 16 colors:

```yaml
scheme: My theme
base00: '181818'
base01: '282828'
base02: '383838'
base03: '585858'
base04: 'b8b8b8'
base05: 'd8d8d8'
base06: 'e8e8e8'
base07: 'f8f8f8'
base08: 'ab4642'
base09: 'dc9656'
base0A: 'f7ca88'
base0B: 'a1b56c'
base0C: '86c1b9'
base0D: '7cafc2'
base0E: 'ba8baf'
base0F: 'a16946'
```

A `palette` mapping containing the same keys is also supported. Prefixing a color with `#` is optional. Invalid, missing or conflicting themes cause a configuration error. Theme selection changes display only, not saved text or copied code.

### Status line

Click model, effort or queue to open the corresponding picker. While idle, click context, cache, fresh input, usage, cost, limits or speed to inspect the corresponding report.

Open `/statusline` to [preview and edit the status line](screenshots/terminal-statusline.png). **Left** and **Right** show the two sides in display order. On narrow screens the groups stack vertically. **Disabled** lists hidden widgets.

- **↑/↓** selects a widget. **Tab** jumps to the next group. **Shift+Tab** goes back.
- **Space** toggles the selected widget without moving the cursor. The preview updates immediately. When you select another widget, the disabled item moves to **Disabled**, or a newly enabled item moves from **Disabled** to **Left**.
- **←/→** enables the widget on the left or right. Moving it to another side places it at the end of that side. **Shift+↑/↓** changes the order within a group.
- **R** previews the default layout. **Enter** saves the layout to the active config. **Esc** discards your changes.

The preview reads usage and cost from the current session without sending a model request. It shows zero before the first request in a new chat, `…` while checking Git or subscription limits, and `—` when a value is unavailable. If the provider omits cache counts, **Usage** shows total input and output without splitting the input. If the line is too narrow, select an enabled widget to see its value above the shortcuts.

You can also edit `ui.statusline` in `config.yaml` and run `/reload`. The default layout is:

```yaml
ui:
  statusline:
    left: [model, effort, git]
    right: [context, cost, limits]
```

| Widget | Shows |
|---|---|
| `model` | Active model |
| `effort` | Reasoning level |
| `context` | Context window usage |
| `usage` | Session token totals |
| `cost` | Estimated session cost, if known |
| `limits` | Subscription limits, if available |
| `cwd`, `session` | Project path (home abbreviated) and short session ID |
| `cache`, `fresh` | Hit percentage and uncached input tokens for the last measured cache sample |
| `duration`, `queue` | Active operation duration and pending steering plus queued messages |
| `turn_cost`, `speed` | Last reply cost and output tokens per second over the entire turn, including tools |
| `git_diff`, `git_dirty`, `git_sync` | Lines changed vs HEAD, changed paths including untracked files (renames count twice), and commits ahead/behind local upstream. No fetch. Zero changes are hidden. |
| `git` | Current branch and linked worktree, for example ` feature (my-worktree)`. The main worktree has no suffix. If HEAD is detached, the widget shows a short commit ID instead of the branch. |

Older layouts still load. Toki combines `git_branch` and `git_worktree` into one `git` widget at the first Git entry in display order.

An omitted side keeps its default widgets except those listed on the other side. Set a side to `[]` to clear it. Set both sides to `[]` to hide the status line. To move a widget to the other side, remove it from its original side.

Toki skips widgets with no data. It shortens or hides widgets when the terminal is narrow. The Git widget requires `git` and refreshes every 15 seconds without blocking the interface. Use a Nerd Font in your terminal to display the branch icon.

### Terminal interaction

After 15 seconds of work Toki notifies the terminal once per completed queue. Failures notify immediately; cancellation stays silent. Set `ui.notifications.enabled: false` to disable, `ui.notifications.after: 30s` to change the delay or `ui.notifications.only_unfocused: false` to include focused terminals. Without focus reports Toki cannot suppress focused notifications. Unsupported terminals get a bell. OSC notifications through tmux require passthrough.


**Code copy and quotes.** Click `[ Copy ]` in a code block header to copy the original code. Left drag copies the selection. Right drag appends it to the draft as a Markdown quote without sending it. A double-click copies (left) or quotes (right) the whole line and briefly highlights it. You can scroll with the wheel while holding either button; the selection stays anchored to the transcript.

**Mouse copy.** Release the left button to copy the selection. Toki tries a local clipboard writer first, using `xclip` or `xsel` first on Xorg and `wl-copy` first on Wayland or headless Box, then sends OSC 52 to the terminal. The terminal or SSH bridge must allow clipboard writes. In Box, enable `clipboard_write: true` only for trusted targets; inside tmux, `set-clipboard` must allow applications to copy. If the terminal takes over mouse selection (for example with Shift held), its own copy behavior applies instead.

**Screenshots.** With a vision model, press Ctrl+V even while Toki is working or use `/paste` if your terminal intercepts the shortcut. Wait for `[Image]`, add a question and press Enter. During a turn, Enter steers with the screenshot and Ctrl+Q queues it for the next turn. With no question Toki asks for a description. Esc removes the last draft attachment before cancelling a turn; Ctrl+C cancels directly. Up to four PNG or JPEG images per message (8 MiB and 40 megapixels each). Linux and OpenBSD need `wl-paste` or `xclip` with access to the image; a remote shell needs a clipboard bridge. macOS uses the system pasteboard. Images go to the provider when you send, stay in the local session and are replayed with its history. `@@` references only export text.

**While Toki works**, choose when your next message should take effect:

- **Enter or `/steer TEXT` steers the current task.** Up to 16 corrections can wait independently of the follow-up queue. The running command finishes. Toki skips unstarted commands in the batch and sends your correction at the next step. If a final answer was already in flight, it follows up automatically.
- **Ctrl+Q or `/queue TEXT` schedules a separate task.** Up to 16 tasks wait in order. Each starts after the previous answer is saved. Ctrl+Enter also works when the terminal distinguishes it from Enter.
- **Alt+↑** opens the Steering and Queue lists. Use ↑/↓ to select a message and Ctrl+↑/↓ to change its position within the list. Use Enter to edit it with its images, Delete (or Ctrl+D) to remove it, Tab to move it to the end of the other list, and Esc to close the lists. Messages already accepted by the agent cannot be changed here. If you had a draft, it returns after you submit the edit. A failure or cancellation restores unsent text and screenshots instead of running the queue. If the messages contain more than four images in total, Toki restores them as separate drafts. Submit one to review the next, or clear the editor and press Esc to skip it. Ctrl+R and ↑/↓ recall screenshots from the current chat; other chats contribute only text. Esc cannot undo commands that already ran.

In `@` and `@@` menus, Ctrl+P selects the previous match and Ctrl+N the next. Tab or Enter inserts the selection. `@` inserts a path, not file contents. Type `@~/` or `@ ~/` to browse your home directory one level at a time (up to 20,000 entries per directory). Tab or Enter opens a directory or inserts a file. The project picker scans up to 20,000 files, skipping `.git`, `node_modules`, `.venv`, `target` and `vendor`. Large pastes over 1,000 characters appear as a short marker. The full paste is sent and saved on submission: this saves screen space, not tokens.

## Sessions

`/export` creates a private, timestamped Markdown or standalone HTML file in the project. `tk export [ID]` writes Markdown to stdout (latest by default); use `tk export --format html --output chat.html` for a new file. The default omits commands, tool results and images. `--mode commands` includes recorded commands; `--mode full` also includes saved tool results and local Bash entries. Review any export for secrets before sharing.


On resume, the transcript shows saved turn errors and warnings about commands that may have run. These local diagnostics are not sent to the model. Toki stores recognized error codes or a generic failure category, not raw server errors.

Sessions belong to the exact working directory, not the Git root. Subdirectories have separate histories; symlinks to the same directory share one.

- `tk -r` (`--resume`) opens the session picker. Esc exits without creating a chat. Use `--session ID` to open a specific chat. With `--print` or without an interactive terminal, `-r` still resumes the latest saved chat for compatibility.
- `tk -c` (`--continue`) continues the last active chat or starts a new one if there is none. A turn makes a chat active at its first saved checkpoint. If a prompt in an existing chat rolls back before that point, the previous selection stays active. Across windows, the later request wins even if an earlier one finishes last. Including local Bash output or saving a fork also makes a chat active. Opening, previewing or closing a chat does not. Windows in the same directory share this choice. If another process holds the chat lock, interactive `tk -c` without a prompt opens the picker. With a prompt or `--print`, it reports the lock instead of redirecting input.
- To restore the old behavior, enable **Resume last viewed** in `/settings` (`ui.resume_last_viewed: true`). Both flags then reopen the last selected chat, including a chat with conversation history opened via `/resume` or `--session` without sending a message. Both require an existing chat.

An empty new chat does not replace it. A first failed request also becomes resumable once the diagnostic is saved. If the `latest` pointer is lost, Toki recovers the last selection from numbered activity markers. Ordering does not depend on clock precision or background cache writes. Older markers remain readable. On interactive exit, Toki prints the command to reopen the **exact** saved session on a separate line below the save confirmation, including a custom `--config` if used. Run it from the same directory.

```sh
tk --session chat-1234567890      # example ID; use the one printed on exit
tk -c -p 'Which tests are left?'  # latest session, one more turn
```

| Goal | Action | What carries over |
|---|---|---|
| Continue | `tk -r` or `/resume` to pick, `tk -c` for latest | Saved conversation, model alias and skill instructions |
| Start over | `/new` | Current model, effort and startup skills, no conversation |
| Try another approach | `/fork` | Full history and independent copies of output logs; no model call |
| Focus on a new goal | `/handoff GOAL` | One tool-free request extracts a brief. Review the draft, then press Enter to send it. |
| Refer to another chat | `@@` | A path to a local JSONL snapshot; Bash can read it on demand |

| Chat command | What it does |
| --- | --- |
| `/retry` | Retry a failed model request. If tools ran, Toki requests a text answer from the recorded results with tools disabled. A prompt rolled back before the first billable response is available only in the open chat. Toki does not retry cancelled turns or replay commands on resume. |
| `/search TEXT` | Search this chat, newest matches first. Type to filter, use ↑/↓ to select, Enter to jump or Esc to close. Search includes folded prompts and Bash commands. |
| `/btw QUESTION` | Ask one tool-free question about the current conversation. The question and answer stay on screen until the chat closes. They do not enter future model requests. The session total includes the request. |
| `/reload` | Read configuration, skills, project instructions and MCP definitions again. Changed instructions apply to future turns, not past messages. If the active alias now points to another model or connection, Toki keeps the previous configuration. |
| `/rename TITLE` | Change the title shown in `/resume` without changing the session ID or sending a model request. |

The rewind picker shows local prompt times and relative ages for today, dates for older prompts, and no time for legacy entries.

After 30 minutes away, resuming a session or returning to an idle chat shows a short local recap of the last completed exchange. It appears at most once per reply while the chat stays open. It does not interrupt editing or scrollback, call a model, or change the saved conversation.


`/session` shows the full ID, model and message count. In `/resume`, Ctrl+F pins or unpins a chat, Ctrl+T renames it, and Space previews a selection in the unfiltered list. Tab switches between recent sessions and a tree without moving the selection. Roots have no branch marker. ├─ and └─ connect branches to their parent, and ↳ marks a branch whose parent is outside the visible tree. ● marks the current session and ★ marks pinned sessions. Wide screens also show the model and local update time. The footer identifies the selected branch’s parent. Ctrl+R previews the selected chat’s last prompt, answer, recent tool calls and recorded usage without opening it. Esc returns to the same selection. The picker supports fuzzy search. Editing an earlier request branches just before that message. Neither branching nor resuming restores project files, changes the working tree or replays old commands.

Handoff sends the current history to the selected provider and can cost as much as another full-context request. The extraction counts toward the source chat. The original remains intact. Preparing the draft alone does not make the new chat the latest saved conversation.

`@@` exports only user and assistant text, not system instructions, tool calls or tool results. The source must have the same endpoint. Snapshots can still contain secrets.

## Models

Interactive chats show text as it arrives from **OpenAI-compatible Chat Completions**, **OpenAI Responses**, and **Anthropic Messages**. Only completed replies enter the conversation. Toki waits for the complete tool batch before running commands. Providers that return a single JSON response show the answer all at once.

Toki supports all three protocols. Configure each connection once, then use an alias or the provider name and a full model ID. Only the first slash separates them: `team/vendor/coder` sends `vendor/coder` upstream.

```sh
tk providers                    # configured connections and auth types
tk models                       # local list: aliases, declared and cached IDs
tk models team                  # discover IDs if enabled and cache is missing or stale
tk models team --refresh        # explicitly refresh this connection
tk --model team/vendor/coder    # direct ID; discovery is not required
tk --model work                 # shortcut defined under aliases
```

`tk providers` lists 23 built-in connections plus your own. `saved` means a credential file exists, `env` means the key variable is set, and `local` needs no login. These are local checks only. `tk models` and Ctrl+P show configured models, offline suggestions for connected providers and cached IDs. Use `tk models PROVIDER` to populate a local server or refresh an expired API catalog. The catalog is cached privately for 24 hours and never added to model requests. Discovery can supply IDs and optional context limits. It does not guarantee tool support, pricing or model access.

```yaml
default: work
providers:
  team:
    base_url: https://api.example.com/v1
    key_env: WORK_API_KEY
    discovery: true
    models:
      vendor/coder:
        context_window: 128000
        efforts: [low, medium, high]
        reasoning_effort: low
        cache_warn_after: 5m
        prices: {input: 1.0, cached: 0.1, output: 5.0}
  local:
    base_url: http://127.0.0.1:11434/v1
    auth: none
    discovery: true
aliases:
  work: team/vendor/coder
  fast: local/coder:7b
```

Hosts, IDs, limits and prices are examples. Use HTTPS except on `127.0.0.1`. Only `127.0.0.1` permits `auth: none`. Redirects are rejected. Set `efforts: []` for models without reasoning controls; `/effort default` omits `reasoning_effort`.

Open `/models`, `/model` or Ctrl+P, type to filter, and use ↑/↓ or Ctrl+P/Ctrl+N to move. Enter, Tab or a click selects a model. On the same connection, saved chats remember the selection immediately. **Ctrl+D** marks the highlighted model with `★ default` for future `tk` launches without an explicit model. It does not switch the open chat or change what `tk -r` resumes. The preference is stored in `<config>.default-model` next to the active config; remove that file to fall back to the YAML `default`. Switching connections keeps the chat. To use a new connection in an existing chat, select the model labeled **Switch & share chat**. Enter accepts the action without a separate prompt. Toki includes the chat history in the next request to that connection. Press Esc to close the picker without switching. `Ctrl+P` during a turn schedules the model change before the next queued prompt, without restarting the current turn. Use `/new` to start without sharing history. Responses replay items are kept locally and sent only to their original model and connection. `--config PATH` selects a different file. Existing top-level `models:` entries with full `url`, `key_env` and `id` remain supported. Keep those entries for old sessions. Toki also reads legacy `config.json` when the default YAML file is absent.

See [provider configuration and migration](providers.md) for details. Toki shows the answer when the response completes. During a task, token counts update after each model response.

## Context checkpoints

Use `/context` to inspect the working set. A checkpoint changes what the **next** model request includes, without deleting or rewriting any messages in the local journal. Changing the prefix can cause a cache miss.

- `/compact [focus]` (or `/context compact`) asks the current model to summarize older messages. For example, `/compact preserve the migration plan and failing tests`. This costs one model request without tools. Esc cancels it. The summary replaces the older prefix only if it reduces the estimated size. System instructions and recent messages stay in context.
- `/context summary` shows the saved summary locally. Another `/compact` updates it instead of rereading the entire journal.
- `/archive` (also `/context archive`) runs the previous local `/compact` operation. It archives eligible tool arguments, results, reasoning and images without calling a model.
- `/context restore` reverses checkpoint changes and pauses automatic compaction for this chat. Normal output filtering and exact-repeat folding still apply.
- `/context auto` resumes the configured policy. Select `auto` or a positive budget to enable it.

Manual summaries aim to keep about a third of recent conversation tokens, up to 20K. Toki prefers whole turns and can split a long turn between complete tool batches. It skips very short prefixes. If the older part exceeds the summary request budget, Toki processes one prefix per invocation. Run `/compact` again to continue. A summary can miss details; `/context restore` also removes the summary.

**When context fills** (`/settings action`) controls what happens. **Context budget** (`/settings budget`) controls when it happens. Set the budget to `off` for manual commands only.

- `archive`: local archiving only. No extra model requests.
- `compact` (default): ask the model for a summary at 85% of the window, at the configured token budget, or on overflow. Skip the earlier cache-economy check.
- `hybrid`: try local archiving first. Summarize if the estimate still exceeds the threshold. On a provider overflow, retry after a successful archive; otherwise try a summary.

Compact and hybrid use quota. Toki makes at most one automatic summary request per turn. Both manual commands work regardless of these settings.

```yaml
context:
  action: compact  # archive, compact or hybrid
  budget: auto  # auto, off (also 0), or a positive token count
  keep_turns: 2
```

**Extended context** is off by default. On supported OpenAI models, Toki uses a local 272K input ceiling with a 5% safety margin. After normal compaction, Toki blocks estimates above 258,400 tokens, including handoffs and keepalives. The guard still applies with auto-compaction disabled. Use `/compact` or `/new` if the prompt is too large. To allow longer inputs at the long-input rate, run `/settings extended on` or set `context: {extended: true}` in YAML. No server-side mode is changed: local counts are estimates, not a billing guarantee. Other providers are unaffected.

`/context` shows the last input tier. `/status` splits new requests with tiered rates into Standard and Extended. The provider’s full input count (including cache reads) determines the rate for that request, never the session sum. The estimates are API equivalents, not ChatGPT subscription quota multipliers. Older totals without a tier breakdown are not reclassified.

Before each normal model request, including tool round trips, Toki estimates the next input. In `auto` mode it compares the estimate to the model window displayed by `/context`. From 70% it weighs estimated savings against losing the previous cached prefix. At 85% it prioritizes fitting the request. At 95% it can also shorten older tool calls and archive their successful results inside the protected turns, preserving the latest tool batch and recent images. A fixed budget keeps its 80% cost check and 100% threshold, with the same emergency rule near a known model limit.

Toki skips a planned local archive unless it can reclaim at least 50% of the estimated input, even near the window limit. This prevents small changes from repeatedly invalidating the cached prefix. A manual checkpoint or a confirmed overflow bypasses this minimum.

If the provider explicitly rejects the input as too long, Toki can try one more model request per turn after a successful emergency checkpoint, within the turn request limit. This works even for unknown windows. The retry does not execute previous commands again. There is no automatic retry for a generic error, a timeout, an authentication error, a quota failure, or if there is nothing to shrink. `/context restore` pauses automatic changes; `budget: off` disables them, including overflow recovery. A soft budget cannot guarantee a fit. The full journal remains on disk.

Local archiving keeps instructions, user text, assistant text and the last `keep_turns` turns. For older successful Bash and MCP calls, it replaces arguments of at least 256 bytes with a marker. Call IDs, names and results stay paired. Toki also omits old Responses reasoning from replay. The estimate excludes savings from opaque reasoning: its byte length is not a token count.

Older successful Bash and MCP results of at least 2 KiB can be replaced with a path under `$TOKI_OUTPUT`. Manual, forced and emergency checkpoints lower this threshold to 256 bytes. For simple `cat relative/path` reads, Toki compares regular files under the project root and marks outdated results from 256 bytes. It never evaluates command text to check freshness. Failed commands, partial Bash output and ` # raw` reads stay visible. A checkpoint omits older image payloads, not the accompanying text. Originals remain in session storage. This saves context, **not disk space**.

The projection survives resume and fork. An edited branch keeps only checkpoint entries before the edit. The original conversation still appears in the UI and can be restored. `ctx` is an estimate until the next measured reply.

## Usage and cache

`/context` opens Context, Usage, Cache and Turns (Tab or arrows). The window bar shows token use when the limit is known. The history bars show the relative byte sizes of instructions, messages, tool data and attachments, not token costs. Context also lists the largest projected text entries. `/context turns` shows completed replies, including inherited history. Enter toggles per-request counters; older replies may only have the final request. Use `/context usage` or `/context cache` for direct access. `/status` retains the period and project views.


`4s (↑324/2.3K ↓156)` shows elapsed time for the turn and usage for the **last completed model request**. The working indicator uses the same counters; a pending request has no final measurements yet. Per-answer figures are saved with new replies and restored on resume. `Σ ↑5.7K/17.2K ↓260` in the footer covers the whole saved session: **uncached input / cache reads**, then total output. It includes all measured model requests, including tool round trips, handoff and keepalive. The split is hidden if any counted request lacks the required data. `/status` shows exact counters and last-turn totals. Under each reply, `↑324/2.3K` means 324 uncached input tokens out of 2.3K total input tokens. Missing cache data shows `↑—/2.3K`. If input or output counts are incomplete, only time is shown. The footer shows **percentage used / window size**, e.g. `~52.1%/872K`. It counts the last request’s input (including cached tokens once) plus its output, not the sum over the session. Between responses, Toki estimates new messages at roughly four characters per token and 1,200 tokens per image. `~` marks an estimated count or reference window. When no window is known, only the token count is shown. See `/context` for the source and counts.

For ChatGPT, `5h 76% · 7d 38% left` shows the **remaining** subscription allowance when supplied in response headers or stream events. The footer shows remaining percentages on the right. `/status` also shows observation and reset times when available. Toki does not poll a usage endpoint or infer subscription limits from tokens. These samples stay in memory only. They disappear at reset, or after 15 minutes without a known reset time.

If ChatGPT doesn't include limits, the interactive UI checks the installed Codex CLI at startup and every five minutes. After a successful turn it can refresh sooner, at most once per minute. This uses `account/rateLimits/read`, which may contact the Codex backend but does not generate a model response or pass Toki’s chat or credentials to Codex. The CLI must be signed in. Its account can differ from Toki’s, so `/status` identifies that source. The footer shows only the quota windows and percentages. Disable background checks in `/settings` → **Subscription refresh** or set `ui: {subscription_refresh: false}` in YAML. `/status` still requests a manual snapshot. Other providers never trigger these checks.

- `/context` shows the last input count, the source of the window size and a local breakdown of the current history. Text, tool results, argument strings, encoded images and Responses reasoning items are measured in bytes, not tokens. The breakdown includes the latest reply, unlike the last input count. No model request is made. `/clear` scrolls the prompt to the top without removing history; `/handoff` generates a brief for a fresh chat using one model request.
- `/status savings` compares captured Bash and MCP text before filtering with the same results in the current model context. It counts bytes once per measured result, not tokens or network traffic. Older results without a recorded size and skipped calls are excluded from both sizes. Filtering, repeat removal and archiving can affect the same result. Restoring context changes the current totals but does not erase recorded compactions. **Cache hit** is the share of session input tokens read from the prompt cache. A dash means the rate is unavailable.
- `/status` opens a full-screen panel, including while the agent is responding. The panel is a snapshot; reopen it for updated session counters. Savings becomes available after the current operation finishes. **Session** shows the model, project, context, subscription limits, last turn and session totals. Session compares session totals with the last turn. Period tabs show their own totals, activity and model breakdown, including estimated cost per model when available (a dash means unknown); on wide terminals the summary and models appear side by side. Token counts use K/M/B; `tk usage --json` preserves exact values. Use **←/→** or **Tab** for Today, 7 days, 30 days, All time and Savings. Press **P** to switch between all projects and the current directory, **Esc** to return. You can also open `/status week` directly. `tk usage --period today|week|month|all` uses the current directory by default; add `--all-projects` or `--json`. Periods include today in local time. Only saved sessions count. Older requests without dates contribute to All time only. `/usage` is still an alias. [See the terminal card](screenshots/terminal-status.png). **Fresh input** = input − cache read. **Without cache read** = fresh input + output. Session totals include measured requests from interrupted turns, but not history saved before tracking began.
- `prices` are optional USD per million tokens. Cost estimates require the relevant counters and [prices from config, a fresh catalog or bundled API reference rates](providers.md#token-prices). When known, the price beside an answer is for the whole turn, while the token figures stay per last request. The footer shows the session estimate only when it is known and fits. Estimates include cached input at its configured rate and are not subscription charges.
- `/cache` shows the last measured hit rate, alert counts and available request prefix diagnostics. Toki reads `prompt_tokens_details.cached_tokens` or `input_tokens_details.cached_tokens` from usage; missing data is not a miss. `/btw`, `/handoff` and summary requests count toward usage but do not replace the cache comparison baseline. An alert can flag history changes after compaction; the provider does not report the cause of a miss.

OpenAI Responses uses a stable `prompt_cache_key` across resume, forks and edits on the same connection. New chats get a new key. Each branch has separate `session-id` and `x-client-request-id` headers. Matching identifiers do not guarantee reuse: the prompt prefix (including tool definitions) must also match, and the provider controls routing and expiration.

For inputs of at least 4,000 tokens, Toki warns if reuse goes from nonzero to zero, or drops by at least 35 percentage points to below 50%. Comparisons use consecutive requests, not turn averages. The global `cache` section in `~/.config/toki/config.yaml` controls retention and idle refreshes:

```yaml
cache:
  retention: auto      # default: omit the field; optional: in-memory or 24h
  keepalive: true      # default: smart refresh; false disables background model requests
  # after: 4m          # override refresh delay (1m to <24h)
  # max_idle: 30m      # stop refreshing this long after the last user turn
  # warn_after: 0s     # disable local reminders
```

OpenAI Responses (including ChatGPT) omits `prompt_cache_retention` unless `24h` or `in-memory` is selected. This is a request, not a confirmed TTL. Extended retention may affect data handling. If a model rejects it, use `auto`; Toki does not silently retry. Local warnings default to 24h for extended retention and 5m otherwise. A model's `cache_warn_after` overrides `warn_after`.

**Keepalive may use quota or incur charges.** With `keepalive: true` in an open interactive chat, after a successful tool-enabled turn, Toki can periodically resend the context with tools disabled and output capped at 16 tokens. The interval is 23h for `24h`, 4m otherwise. The default idle limit is 30m or one interval plus a minute, whichever is longer (24h maximum). Refreshes do not restart this limit. Active work and drafts block refreshes. If the one-minute window passes, Toki waits for a new turn. It also stops on a miss, an error, cancellation or missing usage. Resuming alone never triggers a request. Esc cancels an active refresh. The answer is discarded, and reported usage is included in session totals, separately itemized in `/cache`.

The estimate assumes one future cold request and reuse of the last cached portion. Toki requires at least 4,000 input tokens, a previous hit and potential savings above twice the **combined** cost of all refreshes since the last user turn plus the next estimate. The reusable portion is capped at the original hit. API models require configured input, cached and output prices; ChatGPT without prices uses tokens excluding cache reads. This is a heuristic: a refresh always adds total tokens, may miss, and may not extend the cache. `/cache` shows the plan and the age of observed hits, not a guaranteed expiry.

### Cache example

One synthetic run with GPT-6.3 Astra, low reasoning, using the OpenAI Responses counters. We generated 750 numbered log entries with random eight-digit hex values. In one session we asked Toki to run `cat events.log` and count the records, then `rm events.log`, then return the values on lines 137 and 614. Both matched. The first two turns each used one Bash command and two model requests. The third needed no tools.

| Request | Input | Read from cache | Uncached input | Output |
|---|---:|---:|---:|---:|
| Ask for the log | 136 | 0 | 136 | 20 |
| Count the records | 8,108 | 0 | 8,108 | 5 |
| Ask for deletion | 8,140 | 8,105 | 35 | 20 |
| Confirm deletion | 8,175 | 8,137 | 38 | 5 |
| Recover both values | 8,219 | 8,172 | 47 | 13 |
| **Total** | **32,778** | **24,414** | **8,364** | **63** |

The first read still paid the full input cost. The log stayed in the conversation even after the file was removed. Cache reuse reduced the uncached input on later requests; it did not shrink the context or restore the file. This is a single observation, not a guaranteed hit rate or a measure of subscription usage.

## Plugins and MCP

A plugin is a trusted Git snapshot of **skills and MCP server definitions**. For example, a shared `team-tools` repository can supply both `skills/review/SKILL.md` and a root `.mcp.json` with `issues` and `docs`. No Pi installation or plugin runtime is required.

```sh
tk plugins install git@example.org:team/team-tools.git  # replace with your Git URL
tk plugins list
tk skills list
tk mcp list                 # local only; shows transport and source
tk mcp login issues           # explicit browser login, if required
tk mcp tools issues           # connect and list the server's tools
tk --skill review
```

`plugins install REPO [NAME]` uses the repository basename by default. Local clones, HTTPS and SSH are supported. Toki imports `skills/` and **one** root manifest: `mcp.yaml` if present, otherwise `.mcp.json`. A plugin may contain just one of these resources. Toki does not run npm hooks, Pi extensions or unrelated repository scripts. Skill metadata enters the prompt at startup; bodies load on demand. Use `--skill team-tools:review` to disambiguate names. Standalone skills win short-name conflicts.

```sh
tk plugins update team-tools   # replace skills and MCP definitions together
tk plugins update             # update each installed plugin
tk mcp logout issues            # optional: forget this local grant before removing
tk plugins remove team-tools   # standalone skills and personal mcp.yaml are untouched
```

Updates follow the source checkout and can add **or remove** skills and servers. Local changes block replacement and removal. Review the source before installation and updates: a plugin can declare executable stdio commands or forward configured environment variables to a server. Toki does not load plugins or MCP files from the current project automatically.

### Personal MCP configuration

`~/.config/toki/mcp.yaml` is optional. No need to copy plugin definitions into it. Restart Toki after changing manifests or installed plugins. The top-level key is `servers` or `mcpServers`.

```yaml
servers:
  docs:
    url: https://docs.example.org/mcp
    description: Search the documentation
    headers:
      Authorization: "Bearer ${DOCS_TOKEN}"
  local:
    command: /opt/bin/example-mcp
    args: [--stdio]
    env:
      DATA_DIR: "${HOME}/example-data"
  issues:
    disabled: true
```

Personal entries **replace** a plugin entry of the same name. `disabled: true` suppresses it. Two plugins defining the same server require a personal override. HTTP uses Streamable HTTP over HTTPS (HTTP only on `127.0.0.1`). Stdio runs `command` directly in the working directory with `PATH`, `HOME`, `LANG` and explicit `env` entries. Values in `headers` and `env` expand environment variables at connection time, not during install. Arguments are literal.

For HTTPS servers with OAuth discovery and dynamic client registration, omit static headers and run `/mcp login NAME` or `tk mcp login NAME`. Open the URL in a browser that can reach the loopback callback. Choose permissions on the provider's consent screen. Grants and refresh tokens are private to Toki, scoped to the server name and URL. `/mcp logout NAME` removes the local grant, not the upstream authorization. Model `/login` is separate.

`tk mcp login NAME` checks initialization **and** `tools/list` before saving the grant. It never invokes a tool. `tk mcp list` and `/mcp` mark a local grant as `OAuth saved`; this is not a live check. Verify access with `tk mcp tools NAME`.

Interactive sign-in passes the URL to `$BROWSER` (a single executable), `xdg-open` or macOS `open`. `BROWSER=0` disables this. With Box, enable `open: true` and `open_ports: true` on the trusted target. Box can open the URL on your laptop and forward the OAuth callback automatically. Toki follows up to four same-origin HTTPS redirects on OAuth discovery GETs only.

If automatic forwarding is unavailable and Toki runs on a VM, the callback must reach **the VM's loopback interface**. Toki prints the port before the authorization URL. For a fixed port, start the tunnel on the laptop and leave it open during login:

```sh
ssh -NT -o ExitOnForwardFailure=yes -L 127.0.0.1:18765:127.0.0.1:18765 HOST
```

Then run `TOKI_MCP_CALLBACK_PORT=18765 tk mcp login loop` on the VM. The default is a random local port. Do not share the sign-in or callback URL.

**What the model sees:** Bash alone without MCP. With MCP, `tool_search` and `tool_call` stay in the tool list throughout the chat. Search returns descriptions and input schemas in the conversation (up to five per search, 20 distinct tools per chat). Toki validates each call against the discovered schema before running any tool in its batch. Servers start on demand; connections close after the turn. Use `/mcp tools NAME` to inspect a server without a model request. `/cache` keeps the last miss or drop and the prefix changes observed at that time, even after later hits. A change does not prove why the provider missed.

## Prompt gallery

Use `/prompts` to filter reusable drafts. Space previews, Ctrl+F marks a favorite, Enter inserts text without sending it. Replace placeholders such as `{{target}}` in the editor. Ctrl+S in Ctrl+R history or the rewind picker saves a personal text-only prompt.

Toki reads `.md` files (up to 64 KiB each, 256 prompts including built-ins) from `~/.config/toki/prompts/` and `.toki/prompts/` in the current project. Optional YAML front matter accepts `name` and `description`. Check project prompts before sending them.

## Skills

Toki reads `~/AGENTS.md` first, then `AGENTS.md` files from the nearest Git root down to the working directory. Outside Git it reads only the home and working directories. More specific rules apply within their directory. For deeper folders, Toki asks the model to read nested instructions before editing there. Each instruction file must be a regular file of at most 128 KiB.

In those same directories Toki discovers `.skills/<name>/SKILL.md` and `.agents/skills/<name>/SKILL.md` without installation. Installed `~/.config/toki/skills/` entries win name conflicts, followed by the nearest discovered skill (`.skills` before `.agents/skills`), then plugins. `tk skills info NAME` shows the source. Update and removal only manage installed copies.

Personal `~/AGENTS.md`, individual skill directories and `SKILL.md` files can be symlinks. Project links must resolve inside the project or a trusted shared directory. To opt in to an external collection, link `~/.config/toki/shared` to that directory. Only share a directory whose contents may be sent to the model. Relative skill paths use the resolved file directory. Broken links are skipped. Toki does not update or remove linked skills.


**Use trusted workspaces.** Applicable instructions, skill names, paths and YAML front matter `description` values are sent to the model provider. The model can read relevant skill bodies with Bash. Use `--skill` or `/skills` to explicitly load a full skill. These instructions can cause the model to run commands.

```sh
tk skills install git@example.org:team/skills.git review docs
tk skills list
tk skills info review
tk --skill review -p 'Review the documentation'
tk skills update review
tk skills remove docs
```

Use a trusted SSH, HTTPS or local Git repository with `skills/<name>/SKILL.md`. Omit names to install all skills. Repeat `--skill` or use `/skills` in chat. Toki copies committed files without running package scripts. `skills update` refreshes installed skills only; local changes block updates and removal. Local sources follow local HEAD. No background sync.

## HTTP proxy

Set these top-level fields in `~/.config/toki/config.yaml`:

```yaml
http_proxy: "http://127.0.0.1:2080"
http_proxy_pass_to_bash: true
```

`http_proxy` overrides the environment for model requests, catalogs, authentication, HTTP MCP servers and updates. Use an `http`, `https`, `socks5` or `socks5h` URL. Go's `NO_PROXY` exclusions and loopback bypass still apply. Without this setting Toki uses the standard Go proxy environment.

By default, Toki sets `HTTP_PROXY`, `HTTPS_PROXY` and their lowercase forms to this URL for agent Bash commands, stdio MCP servers and the Codex subscription helper. It removes both forms of `ALL_PROXY` and keeps `NO_PROXY` and `no_proxy`. A stdio server's `env` can override individual variables. External tools decide whether to use these variables.

Set `http_proxy_pass_to_bash: false` to keep the parent shell's proxy variables for Bash only. This is also the default behavior for all child processes above when `http_proxy` is unset. Proxy URLs can contain credentials. To withhold proxy variables from Bash regardless of their source, use `bash.deny: ['*_PROXY', '*_proxy']`.

## Bash environment

Configure inheritance from the process that launched `tk` in `~/.config/toki/config.yaml`. This applies only to agent Bash commands, not MCP, Git plugin management or provider authentication. Restart `tk` after editing.

```yaml
bash:
  inherit: minimal
  allow: [USER, TMPDIR, GOPATH, GOCACHE, 'LC_*']
  deny: [LC_ALL]
```

- `minimal` (default): `PATH`, `HOME`, nonempty `SSH_AUTH_SOCK` and `LANG=C.UTF-8`. Allow `LANG` to inherit the parent locale instead. Deny `SSH_AUTH_SOCK` to omit the agent socket.
- `none`: inherit proxy variables and variables matched by `allow`. For example, `bash: {inherit: none, allow: [PATH, HOME]}`.
- `all`: inherit the entire parent environment except `deny`. This can expose credentials and enable startup code such as `BASH_ENV`. Prefer explicit allowlists.

Rules are case-sensitive names, prefixes (`'GO*'`) or suffixes (`'*_TOKEN'`); quote wildcards in YAML. `deny` wins over `allow`. No values are configured here. Toki always supplies its own session `TOKI_OUTPUT`, never the parent value. Bash itself may initialize variables such as `PWD` and `PATH`. This is not a sandbox: commands can still read files, access the network and use inherited agent sockets.

## Local data and limits

| Path | Contents |
|---|---|
| `~/.config/toki/config.yaml` | Model endpoints and environment variable names |
| `~/.config/toki/auth/` | Saved API keys, OAuth tokens and installation ID (private files) |
| `~/.config/toki/mcp.yaml` | Personal MCP connections and overrides |
| `~/.config/toki/plugins/` | Installed plugin snapshots and revision metadata |
| `~/.config/toki/skills/` | Installed instructions, supporting files and `.toki.json` metadata |
| `~/.local/share/toki/sessions/` | Directory-scoped chats, commands, piped input, selected skills, references and saved output |

Session directories are private and session files use mode `0600`. Data persists until you delete it. Treat it as sensitive. `$TOKI_OUTPUT` points to the current session's output directory inside Bash.

Toki shortens selected **complete, successful** outputs, including repeated log lines, passing Go and TAP tests, and exact sequential patterns in some diffs and resource listings. For `go test`, the summary counts packages without test files separately. Unexpected lines prevent this summary. For `rg` and `grep`, consecutive matches that differ only by a sequence of numbers can appear as a range. For runs of at least five identical `INFO` or `DEBUG` messages with increasing UTC timestamps (`2026-01-01T10:00:00Z INFO ...`), the preview keeps both ends and reports the omitted count. A shortened result points to its original file. Read that file for literal JSON, YAML or patches. A trailing ` # raw` bypasses folding, not hard limits.

When the same Bash command succeeds again with an identical result of at least 1 KiB, only the later copy is abbreviated in model requests. Commands still execute, the journal retains the result, and ` # raw` bypasses this optimization. For repeated `cat relative/path` or `cat -- relative/path` commands, Toki can send a line diff against the previous visible read. Both reads must be complete, unfiltered text with recorded sizes. The new result must be at least 1 KiB, and the diff must cut its size by at least half. After three successive diffs, the next changed read appears in full. If compaction removes the base, Toki rebuilds the preview from visible results. Use `cat relative/path # raw` to request the full current file within the Bash output limit. `/status savings` counts file diffs separately from exact repeats.

Commands run in separate Bash processes. The default limits are 60 seconds and 48,000 bytes of combined output per command, 12 calls per model response and 128 model requests per turn in the interactive TUI (24 in print mode and plain text fallback). The last request is reserved for a text answer or progress report. Exceeding the output limit stops the command; a complete original is not available in that case.

## Development

Build from the repository root with Go 1.27.3 and Make. The examples above assume `tk` is on your `PATH`; use `./tk` for a local build.

```sh
make fmt     # format using golangci-lint
make lint    # golangci-lint v2.15.0
make check   # package boundaries, offline tests with -race, then go vet
make fuzz    # short offline fuzz run for protocol and tool boundaries
make build   # replace ./tk after a successful build
make install # build and install ~/.local/bin/tk
```

### README screenshots

Run `make screenshots` from the repository root to regenerate the five PNGs, both themes of the README animation and the Asciinema recording in `docs/screenshots/`. The same command draws both pixel charts from `benchmarks/results.csv` and derives the dark ibis from `docs/mascot.svg`. Run `make screenshots-check` to compare fresh captures with the saved files. Both commands build a temporary `tk` and leave your installed binary alone.

The animation plays in the README. To replay the same repair in your terminal, run `asciinema play docs/screenshots/terminal-demo.cast`. Only terminal playback requires Asciinema.

The [gallery harness](../scripts/gallery/gallery_test.go) uses a private tmux socket, a temporary HOME and a local mock API. It checks that the repair passes the test before it saves the demo. The PNGs, animation and recording use real terminal frames. The harness hides the blinking cursor and normalizes elapsed times. The recording uses fixed playback delays. When the UI changes, update the scripted keys and expected text, then regenerate the gallery.

Reference environment: Linux, tmux, Bash, GNU sed, Python 3 and DejaVu Sans Mono (regular and bold). Set `DEJAVU_DIR` if the TTF files are outside `/usr/share/fonts/truetype/dejavu`. Font versions affect pixel comparisons. Rendering dependencies live in a separate Go module; the first build needs the modules cached or available for download. No provider credentials or model calls are needed.

### Release signing

For signed releases the maintainer configures the GitHub Actions variable `TOKI_RELEASE_PUBLIC_KEY` (raw 32-byte Ed25519 public key as 64 lowercase hex characters) and the Actions secret `TOKI_RELEASE_SIGNING_KEY` (matching Ed25519 PEM private key). Keep the private key out of the repository. The build jobs receive only the public key. The publish job signs each archive’s tag, filename and SHA-256 digest and publishes a detached `.sig`. If the configured keys do not match, publication fails. Without a configured public key, the workflow produces notification-only builds. Changing the pinned key requires a trusted manual reinstall.

### Social preview

`make social-preview` regenerates [the ibis cover](social-ibis.png) and [the terminal cover](social-terminal.png). Both are 1280 × 640 PNGs under 1 MiB. Upload one under **Settings → General → Social preview** on GitHub. Committing the PNG alone does not update the repository's Open Graph image.
