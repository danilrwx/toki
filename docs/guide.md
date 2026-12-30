<!--
Copyright 2026 Daniil Antoshin
SPDX-License-Identifier: Apache-2.0
-->

# Toki user guide

[Quick start](README.md) · [Login](#login) · [Models](#models) · [Updates](#updates)

[Keyboard shortcuts](#terminal) · [Settings](#settings) · [Sessions](#sessions) · [Status line](#status-line)

[Token savings](tokens.md) · [Context](#context-checkpoints) · [Usage and cache](#usage-and-cache)

[Plugins and MCP](#plugins-and-mcp) · [Skills](#skills) · [Bash environment](#bash-environment) · [Local data](#local-data-and-limits) · [Development](#development)

> **Toki runs Bash and MCP tools without confirmation or a sandbox.** Work in an isolated environment. The selected provider receives your prompts, active skills and tool results. Local session files and saved credentials may contain sensitive data.

## Updates

Run `tk update` to check now. Stable builds also check GitHub Releases when you open a chat. They check once a day, or after an hour if the last check failed. Print mode and development builds skip automatic checks.

Network errors stay silent. Toki reports verification and installation errors in the chat.

**Installation.** If the build has a pinned Ed25519 key, Toki verifies the signed version, archive name and SHA-256 digest. It checks the download against that digest before replacing `tk`. The directory must be writable. The new binary keeps the old permissions and takes effect on the next launch.

Builds without a pinned key, including tagged `go install` builds, only notify you. Update them the same way you installed them. The shell installer checks release checksums, not a pinned signature.

### Startup preferences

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

Open the URL on the same machine and sign in within five minutes. Toki listens on `127.0.0.1:1455` and needs ChatGPT direct access. It uses OpenAI Responses, not another CLI's login.

Signing in does not switch models or share chat history. In an empty chat, the model picker opens automatically. Otherwise, press Ctrl+P and search for `openai/`. Toki refreshes expiring ChatGPT credentials automatically. If OpenAI rejects an ordinary model request because the token expired, Toki refreshes it and retries the request once; it does not rerun tools. Background cache refresh requests are not retried. If refresh fails, sign in again with `/login`.

**`openai-api/` uses separate, paid API credentials.** To use the Codex backend, sign in with `tk login openai-codex` and choose an `openai-codex/MODEL_ID` model. [OpenAI Codex uses a separate login](providers.md#openai-codex).

### API keys

Run `tk login` to list options. For a Bearer key, use `/login` or `tk login team`. Enter the key at the hidden prompt. Unset the variable named by `key_env` first. An exported key takes priority.

If discovery is on, Toki requests the model list once. It keeps the key even when the lookup fails. `tk logout team` neither unsets shell variables nor revokes the key at the provider.

Toki stores credentials in private files, **not an encrypted keychain**. Bash runs as your user and can read them. See [authentication details](providers.md#authentication) for profile isolation, manual setup and limitations.

## Terminal

Set `TOKI_WELCOME=0` to skip the animated ibis in new chats. Typing dismisses it immediately.

Type `/` to browse commands or `/help` to see shortcuts. Select with ↑/↓, complete with Tab and run with Enter. In lists, Ctrl+P and Ctrl+N also move up and down. After a panel opens, Tab can have a panel-specific function; see its on-screen shortcuts.

Toki uses your terminal colors by default. It highlights code blocks tagged with a language such as `go`, `python` or `diff`. Copy gives you plain code. Saved replies and `-p` output keep the original Markdown.

| Action | Key or command |
|---|---|
| Run Bash without a model request | `!command` adds the command and output to context; `!!command` displays output only |
| Move a running Bash command to the background | Ctrl+B (except private `!!` commands) |
| Inspect or stop background work | `/jobs` or Ctrl+B when no Bash command is in the foreground |
| Send a prompt / insert a newline | Enter / Ctrl+J, Alt+Enter or Shift+Enter (defaults) |
| Customize or test message shortcuts | `/settings keyboard` |
| Search project files / saved conversations | `@` / `@@` at the end of the draft |
| Recall a prompt / search prompt history | ↑/↓ on empty input / Ctrl+R |
| Edit the draft externally while idle | Ctrl+G, using `$VISUAL` or `$EDITOR` |
| Edit an earlier request in a new branch | Double Esc (within 600 ms) or Tab on empty input → ↑/↓ → Enter → edit → Enter |
| Inspect MCP servers, tools and OAuth logins | `/mcp` |
| Sign in / forget a local login | `/login` / `/logout` |
| Open quick settings | `/settings` |
| Preview appearance and keyboard profiles | `/profile` or `/settings profile` |
| Customize the chat layout and icons | `/appearance` |
| Preview and save a theme | `/theme` |
| Customize the status line | `/statusline` |
| Choose a model / reasoning level | Ctrl+P or `/model` / `/reasoning` |
| Cycle tool call detail | Ctrl+O or `/bash` |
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

### UI and keyboard profiles

Open `/profile` to [preview profiles](screenshots/terminal-profile.png) without sending a request. Use ↑/↓ to select **Profile**, **Appearance** or **Keymap** and ←/→ to change it. **R** resets the selected row. **P** switches between the demo and the current chat, **V** expands the preview. Enter saves all three choices. Esc leaves the preview or cancels the changes.

These are Toki presets inspired by familiar terminal workflows, not exact emulations. They do not change the provider, model, tools, agent instructions or permissions. Enter sends when idle in every preset. During a reply:

| Profile | Appearance | Redirect | Queue | Models | Tool detail |
|---|---|---|---|---|---|
| `toki` (default) | Standard chat, turn statistics | Enter | Ctrl+Enter or Ctrl+Q | Ctrl+P | Ctrl+O |
| `pi` | Ruled input, compact replies, usage in status line | Enter | Alt+Enter or Ctrl+Enter | Ctrl+L | Ctrl+O |
| `codex` | Padded input, compact context indicator | Enter | Tab or Ctrl+Enter | Alt+M | Ctrl+T or Ctrl+O |
| `claude` | Ruled input, detailed tool calls | Ctrl+Enter | Enter | Alt+M | Ctrl+O |

Codex and Claude also use Ctrl+P/N for prompt history. Menus and completions keep their own keys. In Pi, Shift+Tab cycles reasoning effort, Ctrl+X copies the last answer, and Ctrl+Shift+↑/↓ jumps between prompts. Use `/clear` to clear the screen. Use `/help` to see current shortcuts. The rest of this guide assumes Toki defaults.

`/profile pi` switches the base profile. `/appearance codex` and `/keymap claude` set independent overrides. Use `/appearance default` or `/keymap default` to follow the base again. `/appearance` without an argument still opens the detailed editor. Explicit settings such as individual keys, appearance fields and status line sides take priority. For example:

```yaml
ui:
  profile: pi
  keymap: claude
  keybindings:
    shift_enter: newline
```

### Message shortcuts

Open `/settings keyboard`, select a key, then select an action. Changes take effect immediately and persist in the config. **Reset to defaults** restores the active keymap’s six message shortcuts. Enter still confirms menus, slash commands and local `!` or `!!` commands, regardless of its message binding.

| Action | Idle | During a reply | Default keys |
|---|---|---|---|
| `send_or_steer` | Send | Redirect the current task | Enter |
| `send_or_queue` | Send | Queue a separate task | Ctrl+Enter |
| `newline` | New line | New line | Ctrl+J, Alt+Enter, Shift+Enter |
| `queue` | No action | Queue a separate task | Ctrl+Q |
| `disabled` | No action | No action | — |

Use **Test keyboard** before changing your only send shortcut. It shows the key Toki receives and its assigned action without running it. Esc returns to the list. Some terminals send plain Enter for modified Enter or intercept Ctrl+Q. If two combinations produce the same input, Toki cannot distinguish them. Keep at least one key assigned to `send_or_steer` or `send_or_queue`.

For example, to make Ctrl+Enter insert a newline instead of sending or queuing, set only this binding and run `/reload`:

```yaml
ui:
  keybindings:
    ctrl_enter: newline
```

The other key names are `enter`, `alt_enter`, `shift_enter`, `ctrl_j` and `ctrl_q`. Existing `ui.queue_ctrl_q`, `ui.queue_ctrl_enter` and `ui.queue_alt_enter` settings still apply unless the corresponding key has an explicit binding. `/help` shows your current shortcuts. The examples below use the defaults.

### Commands during a reply

Use `/help`, `/status`, `/search`, `/prompts`, `/statusline`, `/bash`, `/clear` and `/mouse` at any time.

Toki applies `/model`, `/reasoning` and `/rename` after the reply, before queued messages. Other commands that read or change the live conversation must wait.

The activity star pulses during replies, retry waits, cancellation, `/handoff`, `/compact`, standalone `/btw` questions, cache refreshes and local Bash commands (`!` and `!!`). During a reply, the activity line rotates playful phrases every eight seconds, and shows elapsed time and reported request tokens. The phrases do not describe the current operation.

**Chat search.** `/search TEXT` labels matches by source. Tab and Shift+Tab cycle through sources. Enter jumps to a result, F3 advances through that result set, and Alt+F3 goes back.

**Tool inspector.** While idle, `/tools` lists completed calls, newest first. Each row shows the outcome and duration when available. In chat, a group shows the total duration. `✓` means all calls succeeded. A neutral `○` means at least one call returned a non-success status, such as a search with no matches. Enter opens one recorded result, not a new invocation. Ctrl+D and Ctrl+U move down and up by half a page in both the list and the result. C copies the command and O copies the recorded output. Results may be shortened. Older sessions may lack timing and outcome data. Esc goes back.

**MCP calls.** In the live chat, Toki groups consecutive calls to the same tool. For example, `Loop  read_post ×6` means six calls to `mcp__loop__read_post`. Press Ctrl+O to see each call, then press it again to see full Bash commands and MCP arguments. Press Ctrl+O a third time to return to the grouped view. This works while a call is running. Detailed commands show each call separately, with syntax highlighting and visual wrapping. A `layout` label means Toki reformatted the Bash command for display. It uses the shfmt parser and printer to separate commands and indent branches and loops. Unsupported syntax and commands over 16 KiB fall back to the original layout. Execution and the journal are unchanged. Mouse selection copies displayed text; use `/tools` → Enter → C to copy the recorded command. Arguments with possible secrets are hidden; this check is heuristic.

The input hint distinguishes shared and private Bash output. During a response, the hint explains how to redirect the current task or queue a new one.

**Local Bash.** At an idle prompt, enter `!git status` to share a result with the next model request, or `!!git status` to keep it out of the journal and model context. Both run immediately in the project with the configured Bash environment and output limit. From an empty prompt, press ↑ to recall shared `!` commands in the current chat (not after reopening it). Private `!!` commands stay out of history. Pasted, recalled and multiline commands require a second Enter. In either Bash mode, Tab extends an unquoted path at the end of the line to the common prefix of matching names. Esc cancels the process but cannot undo its effects. `!!` is not a sandbox: files and changes remain accessible to later commands.

**Secret warning.** Toki checks outgoing prompt text locally, including expanded pastes, queue entries and steering. For a likely key, token or password, edit the text or repeat the same send shortcut to confirm. Noninteractive requests fail instead. `!` runs locally but withholds a suspected secret from the conversation. These checks are heuristic. They don't inspect images or automatically screen agent tool calls and results.

**Draft recovery.** Ctrl+D saves unsent text and images locally before quitting. Reopen the session with `tk -r` or `/resume` to review the draft. Nothing is sent automatically. A new chat with only a draft appears as `Draft` in `/resume` and does not replace the last active chat. Existing conversations also save changes on the 15-second idle check and on chat switches. Drafts are stored unencrypted in a private `draft.json` next to the journal. Bash and slash commands, edits of earlier turns and suspected secrets are not saved as drafts.

**Temporary provider errors.** During automatic backoff, the activity line shows the HTTP status or connection error, countdown and next attempt. Esc cancels the wait. On HTTP 429, 502, 503 or 504, Toki retries the same model request up to twice after 1 and 2 seconds. It also retries a model request after an EOF, connection reset, refused connection or broken pipe. The provider may have processed the failed request, so a retry can incur extra usage. A longer `Retry-After` takes precedence; over 30 seconds, Toki stops instead. Esc cancels the wait. If a streamed response disconnects before its terminal event, Toki retries the model request up to twice for OpenAI Responses, Chat Completions, and Anthropic Messages. It clears partial preview text and never executes an incomplete tool batch or replays tools. Each stream attempt is counted; unreported usage remains unknown. Explicit provider failures, malformed streams and cache refreshes are not retried this way. Reported usage disables HTTP status retries.

### Toki: jump over bugs

While the agent is answering, press **↓** at an empty prompt when **↓ Toki** appears, or enter `/ibis`. The game appears just above the input, so you can still read and scroll the chat. Press **Space** to jump. Each bug you pass earns one point. The track gradually speeds up, but your jump keeps the same timing. Your best score is saved locally between runs.

When the answer is ready, no more bugs appear. Clear the track to return to the chat. A collision ends the run immediately and shows **Game over** and your score in the chat. Press **Esc** at any time to end the run and return to your draft without stopping the agent. The game makes no model requests.

To hide the hint and turn off the shortcut, switch **Toki game shortcut** off under `/settings` → **Interface** (`ui.ibis_shortcut: false`). `/ibis` still works.

### Settings

The `/model` list groups models by provider. ● marks the active model and ★ marks the default. When the input and output rates are known, each row shows them as USD per 1M tokens; subscription profiles label them as API equivalents. Models with unknown rates show no amount. Type `/skills` and press Enter to browse skills by source. Filter by name or description, then press Enter to attach a skill or Esc to go back. During a response you can browse, but attaching a skill requires an idle chat. `/resume` and `@@` group chats by last activity. Pinned chats appear first in `/resume`. The selected chat’s full ID appears below the list. Search matches titles, model aliases, dates and IDs separately and ranks exact matches first. Filtering keeps the headings and updates the match count for each group, including in `/settings`. The chat tree stays ungrouped.

Open `/settings` to browse Model, Interface, Cache, Context, and General. Type to search across groups, use ↑/↓ to select and Enter to save. Space toggles a checkbox in the full list. Esc goes back. Changes go to the active config, including a custom `--config` file.

| To change | Use | Effect |
| --- | --- | --- |
| Default model | Model | Saves the choice in `<config>.default-model` for future launches. |
| Reasoning effort | `/settings effort low` | Sets the default for this model only. |
| Autonomy mode | `/settings autonomy persistent` | Review work against your goal before stopping. |
| Input limit | `/settings extended off` | Sets `context.extended: false` now and on future launches. |
| Scroll lines | `/settings scroll_lines 1` | Saves `ui.scroll_lines` (1–10, default 3). Each terminal wheel event moves this many rows. Try 1 if a single notch sends several events. |
| Mouse and Bash display | Mouse or Bash | Saves `ui.mouse` or `ui.show_bash`. |
| Footer | Status line | Opens the [status line editor](#status-line). |

Use `/model`, `/effort` (or `/reasoning`), `/mouse` and `/bash` for temporary changes. Resumed chats keep their effort override only if the saved default hasn't changed.

Toki uses `persistent` mode by default. After a tool runs, Toki asks the same model to check its proposed answer against the request and tool results. It can accept the answer, continue unfinished work, or report a blocker. Toki skips this check for replies without prior tool use in the turn and when fewer than three requests remain (review, tool batch, final answer). Toki keeps your current goal through context compaction. Extra requests count toward the same turn limit and can increase costs. Use `/settings autonomy normal` to stop at the model’s final answer without a review.

Set the maximum number of continuations in YAML (default: 3; 0 skips reviews):

```yaml
autonomy:
  mode: persistent
  max_continuations: 3
```

**Before you enable these settings:** `keepalive` can cost money. `environment all` can expose credentials. Existing `allow` and `deny` rules still apply.

### Themes

Open `/appearance` or `/settings appearance` to preview changes without sending a request. Choose Toki, Compact, Comfort, Developer or Zen as a starting point. Under **General → Icons**, choose Emoji or Symbols.

Use Tab or Shift+Tab to switch sections, ↑/↓ to select a setting and ←/→ to change it. Click a value to cycle it. Press `/` to search, R to reset one setting, P to switch between the demo and recent messages, or V for a full-screen preview. Scroll the preview with PgUp/PgDn. **Ctrl+S** saves the changes together. Esc backs out of a field, search or preview; Esc in the main editor discards changes.

Input, sent messages, replies and code have separate controls for backgrounds, text colors, horizontal rules, left markers, padding and bold text. **Input → Horizontal padding** also sets the margins for activity, queued messages, attachment hints and status widgets. Choose **Input → Full-width lines → top** to put a divider above the input and attachments. Press Enter on a color to enter `#RRGGBB`. Under **Agent replies**, turn **Clickable links (OSC 8)** off to display links as text only. Links are enabled by default. **Blue link text** controls the link color, and **Show link addresses** controls whether clickable links show their destinations in parentheses. Both settings are under **Agent replies**. When OSC 8 is enabled, links are blue and addresses are hidden by default. Turn the setting off if your terminal does not support OSC 8; Toki then shows the addresses. You can also set `ui.appearance.disable_hyperlinks: true`, `ui.appearance.plain_links: true` or `ui.appearance.show_link_url: true` in the config and run `/reload`. `--no-color` and `NO_COLOR` also disable OSC 8. Code blocks default to one space between the left marker and the code. Code also has switches for syntax highlighting, the language label and Copy. Under **Tools**, choose the default tool display (grouped, brief or detailed) and switch syntax highlighting for detailed Bash and MCP arguments on or off. Choose **Format commands → smart** (default) or **original**. Adjust Bash indentation, maximum width and the left marker. Here-document bodies use a single string color, even when they contain quotes or backticks. Bash highlighting resumes after the closing delimiter. In all three modes, **Group margin** defaults to two spaces and **Name width** defaults to Compact in grouped mode, with one space between a tool name and its operation. Choose Auto to align operation labels within each block, or choose a fixed name width. Turn off **Show ×1** to hide singleton counts in blocks with repeated calls without shifting tool names. **Group divider** puts the line in the middle, on the left or nowhere. **Time before status** swaps the first two columns. **Group totals** adds the call count and sum of execution times after two or more calls finish. Narrow terminals hide the divider and then the time. From grouped mode, press Ctrl+O once to see each MCP call by its full name and again to see the JSON arguments under each call. A third press returns to grouped mode. Other sections control turn statistics, activity, notifications and the status line. Enter applies the widget layout to the preview; Ctrl+S saves it. Hiding counters does not change usage or billing.

![Appearance editor and live preview](screenshots/terminal-appearance.png)

Use `/theme` to preview built-in and valid custom themes in the chat. Type to filter, move with ↑/↓, press Space to toggle the code background, Tab to shade sent messages, or Shift+Tab to shade the input field. Enter saves the theme and any switches you changed. Esc cancels the preview. You can also toggle **Code background**, **Prompt background** and **Input background** independently in `/settings`. Choose `ansi` to restore terminal colors. `--no-color` and `NO_COLOR` disable the color preview.

The default `ui.theme: ansi` keeps the terminal palette. Toki requests the background color at startup and when the terminal regains focus (OSC 11) and uses `COLORFGBG` as a fallback. It lightens dark backgrounds and darkens light ones for shaded blocks. If neither source is available, set **Fill color** to a hex color in `/appearance`. Select a built-in Base16 palette in the config:

```yaml
ui:
  theme: github-dark
  code_background: true
  prompt_background: true
  input_background: true
  transparent_background: false
```

Built-in themes are `ansi`, `github-dark`, `github-light`, `gruvbox-dark`, `gruvbox-light`, `solarized-dark`, `solarized-light`, `dracula`, `nord`, `catppuccin-mocha` and `catppuccin-latte`. Named themes set foreground and background colors in the chat. They require a terminal that supports RGB colors. `ui.code_background` defaults to `false`. With a named theme, it fills the entire block, including the footer, with `base01`. By default, only shaded blocks have a blank row above the code and below the footer. `ui.prompt_background` also defaults to `false`. It uses `base01` for sent messages, with a `›` marker, horizontal padding and one blank row above and below. `ui.input_background` defaults to `false` and shades the input field. The same switches control shading in `ansi`. `--no-color` and `NO_COLOR` disable all colors. Run `/reload` after editing the config or a theme file.

Enable **Transparent background** in `/settings` (`ui.transparent_background: true`) to keep the terminal background instead of the theme’s `base00`. Set opacity in your terminal. Explicit backgrounds for code, sent messages and input remain independent.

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

Widget colors follow the active theme. Separators stay muted. Context use and subscription quotas turn blue at 50% used, gold at 80% and red at 95%. Below 50% they are green. Quota labels show the percentage **remaining**.

Open `/statusline` to [preview and edit the status line](screenshots/terminal-statusline.png). **Left** and **Right** show the two sides in display order. On narrow screens the groups stack vertically. **Disabled** lists hidden widgets.

- **↑/↓** selects a widget. **Tab** jumps to the next group. **Shift+Tab** goes back.
- **Space** toggles the selected widget without moving the cursor. The preview updates immediately. When you select another widget, the disabled item moves to **Disabled**, or a newly enabled item moves from **Disabled** to **Left**.
- **←/→** enables the widget on the left or right. Moving it to another side places it at the end of that side. **Shift+↑/↓** changes the order within a group.
- **R** previews the default layout. **Enter** saves the layout to the active config. **Esc** discards your changes.

The preview reads usage and cost from the current session without sending a model request. It shows zero before the first request in a new chat, `…` while checking Git or subscription limits, and `—` when a value is unavailable. If the provider omits cache counts, **Usage** shows total input and output without splitting the input. If the line is too narrow, select an enabled widget to see its value above the shortcuts.

You can also edit `ui.statusline` in `config.yaml` and run `/reload`. The default Toki layout is:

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
| `cwd` | Project path (home abbreviated) |
| `session` | Chat title, shortened to fit up to 32 columns. Falls back to the short ID unless `session_id` is also enabled. |
| `session_id` | Short session ID, for example `#a83f2`. Use this instead of `session` to keep the old ID-only display. |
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

**Mermaid diagrams.** In chat, Toki draws simple `mermaid` fences starting with `flowchart` or `graph` as terminal diagrams. It supports `LR`, `RL`, `TD`, `TB`, `BT`, labeled arrows, and one level of `subgraph`. Branches can repeat a shared node. Links between groups appear below the groups using node IDs. `Copy` copies the original Mermaid text. Unsupported diagrams or paths that cannot fit the terminal appear as source code. Rendering is local and requires no external tools.

**Code copy and quotes.** Click `⧉ Copy` at the bottom left of a code block to copy the original code. Left drag copies the selection. Right drag appends it to the draft as a Markdown quote without sending it. A double-click copies (left) or quotes (right) the whole line and briefly highlights it. Hold either button and drag to the top or bottom row of the transcript to scroll automatically. Move back inside to stop scrolling, or use the wheel. The selection stays anchored until you release the button.

**Mouse copy.** Release the left button to copy the selection. In chat prose, copying and quoting omit the gutter and undo visual wrapping while preserving explicit line breaks and paragraphs. Toki tries a local clipboard writer first, using `xclip` or `xsel` first on Xorg and `wl-copy` first on Wayland or headless Box, then sends OSC 52 to the terminal. The terminal or SSH bridge must allow clipboard writes. In Box, enable `clipboard_write: true` only for trusted targets; inside tmux, `set-clipboard` must allow applications to copy. If the terminal takes over mouse selection (for example with Shift held), its own copy behavior applies instead.

### Attach a screenshot

1. Select a model that accepts images. Press Ctrl+V or type `/paste`.
2. Wait for `[Image]` and add a question. Without one, Toki asks the model to describe the image.
3. Press Enter to send. During a turn, Enter corrects the current task and Ctrl+Q queues the image for later.

Esc removes the last attachment before it cancels a turn. Ctrl+C cancels directly.

- **Limits:** four PNG or JPEG files per message, each up to 8 MiB and 40 megapixels. Toki keeps PNG and JPEG clipboard images unchanged. On Linux, it also converts WebP, BMP and TIFF to PNG. On macOS, it converts TIFF to PNG. The 8 MiB limit applies to both the source and converted image on Linux.
- **Clipboard:** Linux and OpenBSD need `wl-paste` (Wayland) or `xclip` (X11). On Linux, Toki checks the available formats and prefers PNG, JPEG, WebP, BMP, then TIFF. Remote shells need a clipboard bridge. If it cannot list formats, Toki still tries PNG and JPEG. macOS uses the system pasteboard.
- **Privacy:** sent images go to the provider and stay in the local chat for replay. `@@` includes only text.

### Diagnostics in development builds

Diagnostic events are a JSONL contract. Each line is one complete JSON object with fixed lowercase fields: `at`, `event`, `session`, `turn`, `request`, `item`, `mode`, `outcome`, `reason`, `tool`, `point`, `protocol`, `tools`, `count`, `attempt`, `status`, `input`, `output`, `cached`, `elapsed_ms`. Zero fields are omitted.

Events never contain prompts, model answers, Bash commands or output, HTTP bodies, headers, credentials, server error text, or arbitrary message strings. Errors are recorded as bounded `reason` values such as `cancelled`, `timeout`, `rate_limited`, `checkpoint`, `tool_failed`, or `transport`.

Development builds include the `tokidebug` tag and append events to `$XDG_CACHE_HOME/toki/diag.jsonl` (or `~/.cache/toki/diag.jsonl`). The file rotates at 4 MiB, keeping one previous file as `diag.jsonl.1`. Logging drops records on writer failure and never changes a request, tool result, journal, or interface state. Release builds and plain `go build` / `go install` binaries compile diagnostics out: they create no file, write no records, and ignore diagnostic observers.

In an interactive development build, press `F12` or run `/diag` to inspect the same JSONL records. `Esc` closes, arrows and `PageUp`/`PageDown` scroll, and the draft stays intact. In print mode, read the file after the run.

Example jq checks:

```sh
jq -c 'select(.event == "request.done" and .outcome != "ok")' ~/.cache/toki/diag.jsonl
jq -c 'select(.event == "tool.done" and .outcome == "failed")' ~/.cache/toki/diag.jsonl
jq -c 'select(.outcome == "cancelled" or .reason == "checkpoint")' ~/.cache/toki/diag.jsonl
jq -c 'select(.event == "turn.done" and .outcome != "ok")' ~/.cache/toki/diag.jsonl
```

A successful tool has `tool.start` followed by `tool.done` with `"outcome":"ok"`. A checkpoint failure has `checkpoint.failed` and `tool.skipped` with `"reason":"checkpoint"` and no `tool.start`. A cancellation has `outcome: "cancelled"` on the affected request, tool, and turn, without an `ok` outcome for the same operation.

### Steer or queue a message

Use `/btw QUESTION` while Toki is answering to ask one side question at a time. It uses the conversation as of the latest model request, not the unfinished reply. Esc or Ctrl+C cancels the side question first. You can still steer or queue messages for the main task. If the main answer finishes first, queued work waits for the side question.

The `/btw` panel opens above the input without interrupting typing. Press F4 to expand it or reopen it. Use ↑/↓ or the mouse wheel to scroll, and ←/→ to browse earlier questions in this chat. In the expanded panel, F4 returns to the preview and Esc hides it.

During shared `!` Bash, **Send / Steer** (Enter by default) sends a normal prompt and moves the command to `/jobs` if backgrounding is enabled and a slot is available. Otherwise the draft stays in the editor. Queue shortcuts keep the draft.

During private `!!` Bash, a standalone `/btw`, `/compact` and `/handoff`, you can edit and paste into the draft. Send and queue shortcuts do not submit it. New line shortcuts still work. Esc or Ctrl+C cancels the operation without clearing the draft. After a successful handoff, review the generated brief first. Text and images entered while waiting return as a separate draft after you send or skip the brief.

**While Toki answers**, choose when your next message should take effect:

- **Enter or `/steer TEXT` steers the current task.** Up to 16 corrections can wait independently of the follow-up queue. Toki skips unstarted commands in the batch and sends your correction at the next step. If a final answer was already in flight, it follows up automatically.
- **Ctrl+Q, Ctrl+Enter or `/queue TEXT` schedules a separate task.** If the answer finishes before you press Ctrl+Enter, the shortcut sends your message immediately. Alt+Enter inserts a newline by default. To queue with it instead, choose **Alt+Enter → Queue** in `/settings keyboard`. Up to 16 tasks wait in order. Each starts after the previous answer is saved. Ctrl+Enter also works when the terminal distinguishes it from Enter.

By default, sending a correction with Enter or `/steer` moves running Bash commands to `/jobs` and synchronous subagents to `/agents` without restarting them. To wait instead, turn off **Background on steering** in `/settings` or set `ui.background_on_steer: false` and run `/reload`. For Bash, Toki sends the model the job ID, elapsed time and up to 4 KiB of recent output with your correction. **This does not stop the command**, even if your message says “stop”. Use Esc before steering, or Ctrl+S in `/jobs` to stop a background job. Queuing a message does not move Bash to the background. Steering still waits for MCP calls, for subagents if `agents.background` is off, or for Bash if background jobs are disabled or full.

Press **Alt+↑** to edit the only pending message directly. If two or more messages are pending across steering and the queue, choose one from the list. Once Toki accepts a message, you can no longer edit it here.

| Key | Action |
| --- | --- |
| ↑/↓ | Select a message |
| Ctrl+↑/↓ | Reorder it within the list |
| Enter | Edit text and images. Your draft returns after you submit the edit. |
| Delete or Ctrl+D | Remove the message |
| Tab | Move it to the end of the other list |
| Esc | Close both lists |

After an error or cancellation, Toki restores unsent text and screenshots instead of running the queue. With more than four images, you get separate drafts. Submit one to see the next, or clear the editor and press Esc to skip it.

Ctrl+R and ↑/↓ recall screenshots from this chat only. Other chats contribute text only. Esc cannot undo commands that already ran.

In `@` and `@@` menus, Ctrl+P selects the previous match and Ctrl+N the next. Tab or Enter inserts the selection. `@` inserts a path, not file contents. Type `@~/` or `@ ~/` to browse your home directory one level at a time (up to 20,000 entries per directory). Tab or Enter opens a directory or inserts a file. The project picker scans up to 20,000 files, skipping `.git`, `node_modules`, `.venv`, `target` and `vendor`. Large pastes over 1,000 characters appear as a short marker. The full paste is sent and saved on submission: this saves screen space, not tokens.

## Sessions

Import all local conversations from one agent. No model, configuration or sign-in is required.

| Command | Session directory |
|---|---|
| `tk import pi` | `~/.pi/agent/sessions/` |
| `tk import claude` | `~/.claude/projects/` |
| `tk import codex` | `~/.codex/sessions/` |

`PI_CODING_AGENT_DIR`, `CLAUDE_CONFIG_DIR` and `CODEX_HOME` override the respective agent directories. Toki reads the working directory from the Pi session header, the first available Claude message `cwd` (or the matching `projectPath` in `sessions-index.json`), or the Codex `session_meta` record (or first `turn_context`). It resolves symlinks but keeps nested directories and worktrees separate. It never guesses a path from an encoded directory name.

Toki leaves the source files untouched. Run `/resume` in the original working directory to choose an imported chat and its model. A repeat run skips previously imported session IDs (filenames if no ID is available) for that source and directory, even if the conversation has changed. Missing projects, unreadable files, invalid records, suspected secrets and empty conversations count as skipped.

Each import creates a separate chat without changing `--continue`. Review it with `tk export ID`, then choose a model in `/resume` or run `tk --session ID --model MODEL` to continue. Import is offline. Continuing sends history to the selected model, so check the text for secrets and untrusted instructions first.

Toki reads Codex `event_msg` user and agent messages or Pi and Claude user and assistant text in file order. It skips tool calls, tool results, images and reasoning. It does not replay commands, reconstruct branches, copy project files or sync with desktop apps. Limits: 16 MiB per JSONL line, 8 MiB of text and 50,000 messages.

`/export` creates a private, timestamped Markdown or standalone HTML file in the project. `tk export [ID]` writes Markdown to stdout (latest by default); use `tk export --format html --output chat.html` for a new file. The default omits commands, tool results and images. `--mode commands` includes recorded commands; `--mode full` also includes saved tool results and local Bash entries. Review any export for secrets before sharing.

On resume, the transcript shows saved turn errors and warnings about commands that may have run. These local diagnostics are not sent to the model. Toki stores recognized error codes or a generic failure category, not raw server errors.

Sessions normally belong to the exact working directory. Subdirectories have separate histories; symlinks to the same directory share one. Linked Git worktrees share the primary checkout’s session list. Each chat remembers its own working directory, including subdirectories in a linked worktree. If the linked worktree is removed, Toki warns you and opens the chat in the primary checkout.

Use `/cd PATH` to change the current chat’s working directory permanently, without a fork or a model call. Use an absolute path, a relative path, or `~/...`. Spaces are literal; do not add shell quotes. `/cd` alone shows the directory. Finish running jobs and agents first. The chat keeps its ID and history and moves to the destination project’s list. Toki reloads project instructions and skills. `!cd` only affects a single Bash command.

In `/resume` or `tk -r`, press **Tab** to see all projects, even if the current folder has no chats. Enter opens the chat in its saved directory, not the directory where you started Toki. Older versions only stored a hash of the directory. You can preview these chats under “Unknown folder”. Start Toki once in the original directory to register its path before resuming the chat. For an older linked worktree, select the chat in All projects before removing the worktree. Toki moves the selected chat into the primary checkout’s session list.

- `tk -r` (`--resume`) opens the session picker. Esc exits without creating a chat. Use `--session ID` to open a specific chat. With `--print` or without an interactive terminal, `-r` still resumes the latest saved chat for compatibility.
- `tk -c` (`--continue`) opens the last active chat or starts a new one. If the chat is locked, Toki opens the picker. With a prompt or `--print`, it reports the lock instead.
- To restore the old behavior, enable **Resume last viewed** in `/settings` (`ui.resume_last_viewed: true`). Both flags then reopen the last selected chat, including a chat with conversation history opened via `/resume` or `--session` without sending a message. Both require an existing chat.

### Which chat opens next?

Windows in the same directory share the last active chat. Toki updates that choice at the first saved checkpoint, when you include local Bash output or when you save a fork. The later request wins even if an earlier one finishes last.

Opening, previewing or closing a chat does not change the default selection. Neither does an empty chat or a request that rolls back before the first checkpoint. A failed first request becomes resumable once Toki saves the error.

If the `latest` file is lost, Toki uses numbered activity markers to recover your selection. Background saves and clock differences don't affect the order.

On exit, Toki prints the exact command to reopen the chat, including any custom `--config`. The command includes `cd` when needed.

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
| `/ibis` | Play Toki while the agent is answering. |
| `/btw QUESTION` | Ask a tool-free question, even while Toki is answering. Read the answers in a separate panel (F4) until the chat closes. They do not enter future model requests. The session total includes the request. |
| `/reload` | Read configuration, skills, project instructions and MCP definitions again. Changed instructions apply to future turns, not past messages. If the active alias now points to another model or connection, Toki keeps the previous configuration. |
| `/rename` | Put the current title in the editor. Edit it and press Enter to save. |
| `/rename TITLE` | Set a manual title. Recap updates do not replace it. |
| `/rename --reset` | Remove the manual title and show the latest automatic title. |

The rewind picker shows local prompt times and relative ages for today, dates for older prompts, and no time for legacy entries.

After 30 minutes away, resuming a session or returning to an idle chat shows a short local recap of the last completed exchange. It appears at most once per reply while the chat stays open. It does not interrupt editing or scrollback, call a model, or change the saved conversation.

Run `/recap` to refresh and display the recap immediately, even after one completed turn. It uses the same model and budget as automatic updates. If an update is running, the command shows its result without a second request.

Manual and background recaps are enabled by default in interactive chats. Each recap generates a short title in the same request, without replacing a manual title. These requests use quota and can cost money. Use `/settings recap off` to disable both, or `/settings recap on` to re-enable them. To adjust the defaults:

```yaml
recap:
  enabled: true
  # model: mini  # optional same-connection alias for API chats
  interval: 5
  max_input_tokens: 1000
  max_output_tokens: 150
```

By default, ChatGPT and Codex subscriptions use `gpt-6-luna` on the active account. Other connections use the active chat model unless you specify `recap.model` on the same connection. Set `recap.allow_other_connection: true` to send recap excerpts from all chats, including subscription chats, to the provider selected by `recap.model`. That provider can charge for these requests. Toki does not switch providers on failure. A new operation cancels a pending recap.

After at least five completed turns and 2,000 characters of new text, Toki sends the previous recap and excerpts from the latest five prompts and final answers. The interval is configurable. The request excludes tool calls, tool results, images and the main system prompt. The input budget uses an estimate of four characters per token. On Codex the output budget is a prompt instruction, not a hard API limit. The recap stays in local session metadata, outside the conversation. On return Toki shows the saved recap and, if newer, the last answer. Without a saved recap it shows the local exchange.

### Session picker

`/session` shows the title, its source, working directory, full ID, model, message count and recap status. If you renamed the chat, it also shows the automatic title.

The status line, `/session` and `/resume` use the manual title first, then the saved recap title (the first sentence for older recaps), then a local title from the first prompt, and finally the session ID. Renaming and resetting do not change the ID or send a model request. A new recap updates the automatic title even while a manual title is in use.

`/resume` searches the project and working directory paths, displayed title, original prompt title, recap title and text, model name and ID. Browsing makes no model requests. To generate a new recap and title, open the chat and run `/recap`.

| Key | Action |
| --- | --- |
| Ctrl+F | Pin or unpin |
| Ctrl+T | Edit the displayed title. Ctrl+U clears it, Enter saves and Esc cancels. |
| Space | Preview a chat in the unfiltered list |
| Ctrl+R | Preview the saved recap, last prompt, reply, recent tool calls and usage. Times out after 15 seconds |
| Tab | Switch between this project and all projects |
| Shift+Tab | Switch between recent chats and the branch tree |
| Esc | Return to the same selection |

In the tree, `├─` and `└─` connect branches to their parent. `↳` means the parent is outside the visible tree. Roots have no marker. `●` marks the current chat and `★` marks pinned chats. The footer names the parent. Wide terminals also show the model and local update time.

Editing a previous request starts a branch just before that message. Neither branching nor resuming changes files or reruns commands.

Handoff sends the current history to the selected provider and can cost as much as another full-context request. The extraction counts toward the source chat. The original remains intact. Preparing the draft alone does not make the new chat the latest saved conversation.

`@@` exports only user and assistant text, not system instructions, tool calls or tool results. Selecting one with Tab or Enter copies the text into the current session immediately, even before you send the draft. The current model can read the snapshot through Bash. It may contain secrets. Canceling the draft does not remove the file.

## Models

Interactive chats show text as it arrives from **OpenAI-compatible Chat Completions**, **OpenAI Responses**, and **Anthropic Messages**. Code blocks and supported Mermaid diagrams render as the reply streams. `Copy` copies the source received so far. Only completed replies enter the conversation. Toki waits for the complete tool batch before running commands. Providers that return a single JSON response show the answer all at once.

Toki supports all three protocols. Configure each connection once, then use an alias or the provider name and a full model ID. Only the first slash separates them: `team/vendor/coder` sends `vendor/coder` upstream.

```sh
tk providers                    # configured connections and auth types
tk models                       # local list: aliases, declared and cached IDs
tk models team                  # discover IDs if enabled and cache is missing or stale
tk models team --refresh        # explicitly refresh this connection
tk --model team/vendor/coder    # direct ID; discovery is not required
tk --model work                 # shortcut defined under aliases
```

`tk providers` lists built-in and custom connections. It checks your machine only: `saved` means a credential file exists, `env` means the key variable is set and `local` means no login is needed.

`tk models` and Ctrl+P show configured models, offline suggestions and cached IDs. Run `tk models PROVIDER` to query a local server or refresh an expired catalog. Toki stores the catalog privately for 24 hours and never sends it to the model.

A listing can include a context limit. It does not confirm access, prices or tool support.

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

### Delegate work

Delegation is on by default. Set `agents.enabled: false` to omit the tool, or `agents.background: false` to omit the background option. In an interactive chat, ask Toki to delegate a self-contained task. Noninteractive sessions support synchronous delegation only. Child agents cannot delegate or use the background tool. Toki runs independent calls in parallel. It returns results in tool-call order. Bash and MCP remain sequential. Cancelling the parent turn cancels its synchronous children. Set `background: true` to let a child continue between turns. Toki delivers its result once at a safe chat boundary. Ctrl+B detaches a running synchronous child without restarting it. `/agents` opens a single child directly (Esc returns to chat), or lists multiple children. Enter opens the selected agent’s read-only chat. Keyboard shortcuts appear in place of the input. Scroll with the mouse wheel or use Ctrl+N/P for one line, Ctrl+D/U for half a page, or Ctrl+F/B for a full page. Use Alt+Left/Right to cycle through the main chat and its running subagents. Finished agents remain available in `/agents`. In the main chat, these keys switch only when the input is empty; otherwise they move the cursor by a word. Ctrl+O cycles tool detail. Esc returns to the agent list if you opened the agent from that list. If you switched from the main chat with Alt+Left/Right, Esc returns directly to the main chat. Child sessions stay under the parent session and do not appear in `/resume` or update `latest`.

`/settings` controls agents, context mode, concurrency, request, result and timeout limits. `/settings agent_max_cost_usd 0.5` stops a child before another request when recorded cost reaches $0.50. A request already in progress can exceed this threshold. The default threshold is zero (off). Cost limits require known rates; unknown usage stops the next request. `/model` → Ctrl+A edits Light, Medium and Heavy model assignments. Space toggles an assignment, ←/→ changes reasoning, Ctrl+S saves, and Esc cancels. L, M and H mark assignments. Unconfigured levels inherit the active model and reasoning.

To use a different provider connection, set `agents.allow_other_connection: true`. This permission is separate from recap consent. This permits sending the task, instructions, tool data and any current recap to the routed connection. It can incur API charges. Forking always requires the active model and connection. It copies the projected conversation, checks known context limits, and does not guarantee a provider cache hit. Child agents inherit project instructions, skills, MCP configuration and Bash environment. They have independent histories, MCP sessions, counters and cancellation. Parent and children share the working directory. Coordinate edits to avoid conflicts. Toki blocks task text it recognizes as a credential.

`compact` uses an existing up-to-date recap without an extra request. Without one it behaves like `fresh`, which includes the task and instructions but no history. `fork` copies the projected conversation before the current batch. `fork: false` overrides a configured fork with fresh context. Child results are limited to about four characters per configured token. `/status` shows child and combined estimates separately from the parent context. Ctrl+O cycles through the task title, usage and full arguments.

```yaml
agents:
  enabled: true
  background: true
  allow_other_connection: false
  context: compact
  max_parallel: 3
  max_per_turn: 6
  max_requests: 32
  max_fork_tokens: 32000
  max_result_tokens: 4000
  timeout: 15m
  max_cost_usd: 0
  light: {model: inherit, reasoning: inherit}
  medium: {model: inherit, reasoning: inherit}
  heavy: {model: inherit, reasoning: inherit}
```

### Switch models

1. Press **Ctrl+P** or type `/model` or `/models`. Recent choices appear first.
2. Type to filter. Move with ↑/↓ or Ctrl+P/Ctrl+N. Use ←/→ to preview reasoning effort.
3. Press Enter to apply or Esc to cancel. Tab completes the selected model without switching; a click switches it.

Within one connection, Toki saves the selection with the chat. During a turn, the switch takes effect before the next queued prompt.

**Ctrl+D** marks the highlighted model as the default for new launches. It changes neither this chat nor `tk -r`. Remove `<config>.default-model` to use the YAML `default` again.

**Ctrl+R** selects the highlighted model for recaps. Press **Ctrl+R** again to confirm. This enables recaps and permits sending excerpts from all chats to that model, including across providers. The `Recap` label marks the saved choice. The active chat model and default model do not change.

### Switch providers

Choosing a model with `/model` and pressing Enter authorizes the next request to include the conversation, even on a different connection. There is no separate confirmation. Press Esc to cancel, or use `/new` to start without sharing history.

Toki only sends Responses replay items to the original model and connection. Keep legacy `models:` entries with `url`, `key_env` and `id` for older sessions. Toki also reads `config.json` if the default YAML file is missing.

Use `--config PATH` to select another [provider configuration](providers.md).

## Context checkpoints

Use `/context` to inspect the working set. A checkpoint changes what the **next** model request includes, without deleting or rewriting any messages in the local journal. Changing the prefix can cause a cache miss.

- `/compact [focus]` (or `/context compact`) asks the current model to summarize older messages. For example, `/compact preserve the migration plan and failing tests`. This costs one model request without tools. Esc cancels it. The summary replaces the older prefix only if it reduces the estimated size. System instructions and recent messages stay in context.
- `/context summary` shows the saved summary locally. Another `/compact` updates it instead of rereading the entire journal.
- `/archive` removes older tool arguments, results, reasoning and images from the next request. It runs locally.
- `/context restore` reverses checkpoint changes and pauses automatic compaction for this chat. Normal output filtering and exact-repeat folding still apply.
- `/context auto` resumes the configured policy. Select `auto` or a positive budget to enable it.

Manual summaries aim to keep about a third of recent conversation tokens, up to 20K. Toki prefers whole turns and can split a long turn between complete tool batches. It skips very short prefixes. If the older part exceeds the summary request budget, Toki processes one prefix per invocation. Run `/compact` again to continue. A summary can miss details; `/context restore` also removes the summary.

### Screenshots

By default, Toki fits large PNG and JPEG user attachments within 1920×1080 (1080×1920 for portrait images). It preserves the aspect ratio and never enlarges small images. Auto mode limits each encoded image to 4.5 MiB of Base64. Toki keeps transparency and prefers PNG for text. For dense, opaque PNGs it uses JPEG if this saves at least 25% or brings the image under the limit. If the image still exceeds the limit, Toki stops before sending the request. Only the model request changes. The local journal keeps the originals. For small text, choose `/settings image_resolution original`. Use `auto` to enable resizing again. Changing this setting can invalidate the cached prefix.

`/context` estimates 1,200 tokens per active image, including tool images. Actual usage depends on the provider. `/context images` lists user screenshots by ID, archive status and dimensions. `/context image 3` adds screenshot #3 to your draft without sending it.

After an archive or summary, the model can use `recall_image` to request one archived user screenshot by ID from this chat. The image counts toward context again. Other archived items stay archived, and automatic compaction stays enabled if it was enabled before.

### Automatic checkpoints

Use `/settings action` to choose what happens when the context fills. Use `/settings budget` to set the threshold. Set it to `off` for manual commands only.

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

### Extended context

By default, Toki limits input on supported OpenAI models to 272,000 tokens minus a 5% safety margin. After compaction, it blocks estimates above 258,400 tokens. This includes handoffs and keepalives, even if you disable automatic compaction.

Use `/compact` or `/new` to reduce input. To allow longer requests at the long-input rate, run `/settings extended on` or set `context: {extended: true}`. This changes a local check, not a server setting. Other providers are unaffected.

`/context` shows the last input tier. `/status` splits new requests with tiered rates into Standard and Extended. The provider’s full input count (including cache reads) determines the rate for that request, never the session sum. The estimates are API equivalents, not ChatGPT subscription quota multipliers. Older totals without a tier breakdown are not reclassified.

### When Toki archives data

Toki estimates input before each request, including tool round trips. With an automatic budget, local archiving uses these thresholds:

| Window used | Action |
| --- | --- |
| 70% | Compare the savings with the cost of losing the cached prefix. The default `compact` mode skips this check. |
| 85% | Prioritize fitting the request. |
| 95% | Also shorten older tool calls and archive successful results in recent turns. Keep the latest batch and recent images. |

A fixed budget uses 80% and 100% of the budget for the first two checks. The emergency rule still applies near a known model limit.

Toki skips a planned local archive unless it can reclaim at least 50% of the estimated input, even near the window limit. This prevents small changes from repeatedly invalidating the cached prefix. A manual checkpoint or a confirmed overflow bypasses this minimum.

### If the request is too large

If the provider rejects the input as too long, Toki tries to shrink it. After a successful checkpoint, it can retry once per turn within the request limit. This works even if the window size is unknown. Previous commands never run again.

This recovery does not apply to timeouts, authentication errors, quota errors or generic failures. Toki skips the retry if it cannot shrink the input. `/context restore` pauses automatic changes. `budget: off` disables them, including overflow recovery.

### What stays in context

Local archiving keeps instructions, user text, assistant text and the last `keep_turns` turns. For older successful Bash and MCP calls, it replaces arguments of at least 256 bytes with a marker. Call IDs, names and results stay paired. Toki also omits old Responses reasoning from replay. The estimate excludes savings from opaque reasoning: its byte length is not a token count.

Toki can replace an older successful Bash or MCP result with a path under `$TOKI_OUTPUT`. The minimum size is 2 KiB, or 256 bytes for manual, forced and emergency checkpoints.

For `cat relative/path`, Toki checks regular files under the project root without running the command. It flags stale results of at least 256 bytes.

Failed commands, partial Bash output and ` # raw` reads stay visible. Older images drop out of context, but their text stays. Originals remain on disk.

The projection survives resume and fork. An edited branch keeps only checkpoint entries before the edit. The original conversation still appears in the UI and can be restored. `ctx` is an estimate until the next measured reply.

## Usage and cache

| Command | What to look for |
| --- | --- |
| `/context` | Window size, last input and largest entries. History bars show bytes, not tokens. |
| `/context usage` | Input and output totals |
| `/context cache` | Prompt cache reuse |
| `/context turns` | Completed replies, including inherited history. Press Enter for individual requests. Older turns may show only the last request. |
| `/status` | Session, project and period totals |
| `/status savings` | [How much tool output Toki removed](tokens.md#check-the-numbers) |

Use Tab or the arrow keys to switch panels.

### Read the counters

| Where | Example | Meaning |
| --- | --- | --- |
| Below a reply | `4s (↑324/2.3K ↓156)` | The turn took 4 seconds. The last request used 324 fresh input tokens out of 2.3K input tokens and produced 156 tokens. |
| Session footer | `Σ ↑5.7K/17.2K ↓260` | 5.7K fresh input, 17.2K cache reads and 260 output tokens across measured requests. |
| Context bar | `~52.1%/872K` | Estimated share of the window in use, followed by its size. |

The slash means different things: **fresh / total input** below a reply, **fresh / cached input** in the footer. Missing cache data gives `↑—/2.3K` below a reply and hides the footer split. With incomplete input or output counts, the reply shows only elapsed time.

The working indicator uses the last completed request. Saved replies keep their counts on resume. Session totals include tool calls, handoffs and keepalives.

The context bar counts the last input, including cached tokens once, plus output. Between replies, Toki estimates one token per four characters and 1,200 per image. `~` marks an estimate or reference window. If the window is unknown, only the count appears.

### Subscription limits

For ChatGPT, `5h 76% · 7d 38% left` shows the **remaining** subscription allowance when supplied in response headers or stream events. The footer shows remaining percentages on the right. `/status` also shows observation and reset times when available. Toki never infers subscription limits from token counts. These samples stay in memory only. They disappear at reset, or after 15 minutes without a known reset time.

With direct ChatGPT login (`openai`), Toki uses only the limits returned with your model requests. If neither window is available, `/status` reports that the profile has not supplied current limits.

With `openai-codex`, Toki can also read limits from `https://chatgpt.com/backend-api/wham/usage` using that profile’s own Toki login. The check sends no chat content and runs no model. Toki checks at startup and every five minutes if the model response omitted limits. After a successful turn it can check sooner, at most once per minute. Toki does not launch Codex CLI or use its credentials.

Turn off **Subscription refresh** in `/settings` or set `ui: {subscription_refresh: false}`. `/status` still checks on demand.

### Usage reports

`/context` runs locally. Its history breakdown includes the latest reply, unlike the last input count. `/clear` only scrolls the view. `/handoff` spends one request to prepare a brief for a new chat.
`/status savings` compares captured Bash and MCP text with what remains in context. It counts bytes once per measured result, excluding skipped calls and older results without a size. Restoring context changes these totals but keeps the compaction history. **Cache hit** shows the share of input read from cache. A dash means unknown.

Two rows appear only when they have something to report, because they measure whether a hint changed anything rather than how many bytes it removed. **Ignored hints** counts identical-result markers that the same command followed with the same output. **Accepted corrections** counts rejected tool batches out of all corrections sent since the process started.
Open `/status` even during a reply. Reopen it to refresh the [report](screenshots/terminal-status.png). Savings appears when the operation finishes.

- **Session** compares the last turn with the full chat. Totals include measured requests from interrupted turns, but not history from before tracking began.
- **←/→ or Tab** switches between Today, 7 days, 30 days, All time and Savings. `/status week` opens the weekly view directly.
- **P** switches between all projects and the current directory. Esc closes the panel.

For exact counts, run `tk usage --period week --json`. Choose `today`, `week`, `month` or `all`. Add `--all-projects` to include other directories. Periods include today in local time. Only saved sessions count. Undated requests appear only in All time.

**Fresh input** = input − cache reads. **Without cache reads** = fresh input + output.
`prices` are USD per million tokens. Estimates need reported usage and [known rates](providers.md#token-prices). The price beside a reply covers the whole turn. The footer shows the session estimate if it fits. These estimates include cached input at its own rate, not subscription charges.

### Prompt cache
`/cache` shows the last measured hit rate, alerts and changes to the start of the request. Missing data is not a cache miss. The provider does not explain misses. `/btw`, `/handoff`, completion reviews, recaps and summaries count toward usage but do not reset the comparison.

OpenAI Responses uses a stable `prompt_cache_key` across resume, forks and edits on the same connection. New chats get a new key. Each branch has separate `session-id` and `x-client-request-id` headers. Matching identifiers do not guarantee reuse: the prompt prefix (including tool definitions) must also match, and the provider controls routing and expiration.

For inputs of at least 4,000 tokens, Toki records a miss when reuse goes from nonzero to zero. A partial drop must lose at least 2,048 cached tokens **and** fall by at least 35 percentage points to below 50%. Adding a large tool result alone does not count. Toki compares consecutive main requests and refreshes, not turn averages. Missing counters break the comparison.

`/cache` shows the last loss, cached counts before and after, and the gap from the previous response to the next request when available. Local changes take precedence. With a stable prefix, Toki shows `cache likely expired` if the gap reached the idle threshold at the time of the request, or `likely provider-side` otherwise. Neither is a confirmed cause. Setting the threshold to `0s` disables the expiration guess as well as the idle indicator. After reopening a chat, Toki may have counts but no previous prefix to compare. Known changes to instructions, model or effort, context compaction and `/cd` suppress chat alerts. Switching models or connections resets the comparison.

The global `cache` section in `~/.config/toki/config.yaml` controls retention and idle refreshes:

```yaml
limits:
  requests: 128        # model requests per interactive turn; 0 disables the limit
  print_requests: 24   # model requests per print-mode turn; 0 disables the limit

cache:
  retention: auto      # default: omit the field; optional: in-memory or 24h
  keepalive: true      # default: smart refresh; false disables background cache refreshes
  # after: 4m          # override refresh delay (1m to <24h)
  # max_idle: 30m      # stop refreshing this long after the last user turn
  # warn_after: 0s     # disable the idle indicator
```

OpenAI Responses (including ChatGPT) omits `prompt_cache_retention` unless `24h` or `in-memory` is selected. This is a request, not a confirmed TTL. Extended retention may affect data handling. If a model rejects it, use `auto`; Toki does not silently retry. After a hit on at least 4,000 input tokens, the default status line marks the last hit rate as `idle` after 24h for extended retention or 5m otherwise. On custom layouts, enable the `cache` widget. The indicator does not mean the cache has expired and does not add a chat message. A model's `cache_warn_after` overrides `warn_after`.

### Keepalive

**Refreshes can cost money or use quota.** With `keepalive: true`, an idle interactive chat can resend context after a successful turn with tools enabled. The refresh disables tools and caps output at 16 tokens. Toki discards the reply but counts its usage in `/cache`.

- Interval: 23 hours for `24h` retention, otherwise 4 minutes.
- Idle limit: 30 minutes or one interval plus a minute, whichever is longer. Maximum: 24 hours. Refreshes do not reset the timer.
- Active work and drafts block refreshes. If the one-minute window passes, Toki waits for another turn. Resuming a chat alone never triggers a request.
- Esc cancels a refresh. A miss, error, cancellation or missing usage stops further refreshes. Successful refreshes without a significant drop appear only in statistics.

Toki considers a refresh only after a cache hit on at least 4,000 input tokens. It compares one future uncached request with reuse of the last cached portion. Estimated savings must exceed twice the cost of all refreshes since the last user turn, including the proposed refresh.

API models need input, cached and output prices. For ChatGPT without prices, Toki counts tokens excluding cache reads. `/cache` shows the plan and the age of observed hits. A refresh always adds tokens and may not extend the cache.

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

### Tool discovery

Without MCP, the model sees Bash only. With MCP, it also sees `tool_search` and `tool_call`. Search loads all matching tools and keeps them available for the chat. A response includes as many schemas as fit in 40,000 bytes. Other names are listed under `omitted`; search again by exact name to get one schema in full. Failed schemas are reported under `failed`.

Toki validates the entire batch before running any tool. Servers start on demand and disconnect after the turn. Use `/mcp tools NAME` to inspect a server without calling the model.

PNG, JPEG, GIF and WebP images in an MCP result reach the model as images, not as Base64 text: up to eight per result and 3 MiB each. Other images, images from failed calls and anything over the limits become a short placeholder in the text, and the bytes stay out of the conversation. When a server returns the same JSON as both text and structured data, Toki sends it once.

## Prompt gallery

Use `/prompts` to filter reusable drafts. Space previews, Ctrl+F marks a favorite, Enter inserts text without sending it. Replace placeholders such as `{{target}}` in the editor. Ctrl+S in Ctrl+R history or the rewind picker saves a personal text-only prompt.

Toki reads `.md` files (up to 64 KiB each, 256 prompts including built-ins) from `~/.config/toki/prompts/` and `.toki/prompts/` in the current project. Optional YAML front matter accepts `name` and `description`. Check project prompts before sending them.

## Skills

Toki reads `~/AGENTS.md` first, then `AGENTS.md` files from the nearest Git root down to the working directory. Outside Git it reads only the home and working directories. More specific rules apply within their directory. For deeper folders, Toki asks the model to read nested instructions before editing there. Each instruction file must be a regular file of at most 128 KiB.

In those same directories Toki discovers `.skills/<name>/SKILL.md` and `.agents/skills/<name>/SKILL.md` without installation. Installed `~/.config/toki/skills/` entries win name conflicts, followed by the nearest discovered skill (`.skills` before `.agents/skills`), then plugins. `tk skills info NAME` shows the source. Update and removal only manage installed copies.

Personal `~/AGENTS.md`, individual skill directories and `SKILL.md` files can be symlinks. Project links must resolve inside the project or a trusted shared directory. To opt in to an external collection, link `~/.config/toki/shared` to that directory. Only share a directory whose contents may be sent to the model. Relative skill paths use the resolved file directory. Broken links are skipped. Toki does not update or remove linked skills.

Set `skills.discovery` in YAML or choose `/settings discovery` for new chats. `compact` (default) lists names and up to 120 characters from the optional YAML `summary` or, if absent, `description`. `names` lists names only. `full` includes paths and descriptions (up to 512 characters). `/skills` keeps the original descriptions. These settings do not shorten instructions or explicitly selected skills.

In `/skills`, select a plugin skill and press **Ctrl+T** while the chat is idle. Disabled entries stay in the picker as `[disabled] plugin:name`. Press **Ctrl+T** again to enable one. Enter attaches enabled skills only. Toki saves each choice under `~/.config/toki/disabled-skills/<plugin>/<skill>` across projects and plugin updates. Plugin files and MCP servers stay intact.

Disabling removes both the qualified name and its short alias from new chat prompts and new Bash catalogs. Another enabled skill may take over the short name. Use `/new` for a fresh prompt; existing chat history and already loaded instructions stay intact.

By default, the model runs `skill review` or `skill review ports` as a standalone Bash call. Toki handles it internally. Set `skills.command: false` to use `cat` instead. To use the separate `skill` tool, set `skills.tool: true` and omit `skills.command`. Both loaders accept qualified plugin names and reject the entire batch if any name is unavailable.

`/skills` shows successful loads, distinct chats and the last load time. Toki stores these counts locally in `skill-usage.json` in its cache. Direct `cat` reads do not count.


Bash can read a skill with `cat "$TOKI_SKILLS/<name>/SKILL.md"`. The private directory contains links, not copies. `/reload` creates a new directory. Running commands retain their old links until exit. Changes to the linked files are still visible.

**Use trusted workspaces.** The provider receives applicable instructions and the selected catalog metadata. The model can read relevant skill bodies with Bash. Use `--skill` or `/skills` to explicitly load a full skill. These instructions can cause the model to run commands.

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

## Background jobs

Background Bash jobs are on by default. Turn off **Background jobs** in `/settings` or set `ui.background_tasks: false` and run `/reload`. This stops active jobs and monitors, clears their output, disables Bash detaching and removes the background tool from model requests. Foreground Bash still works.

In an interactive chat, ask Toki to run a command in the background or to monitor a stream. For example, “Run the tests in the background and investigate any failures” or “Watch the logs for lines containing ERROR and stop after the first match.” Ctrl+B detaches a running Bash command without restarting it. Detaching a shared `!` command lets completion trigger a model request. Private `!!` commands cannot detach.

The right side of the activity line shows running subagents, background commands and monitors separately: `Agents 2 · Jobs 1 · Monitors 1`. On narrow terminals the labels shorten to `A:2 J:1 M:1`. Counts stay visible between replies and disappear at zero. Click **Agents** to open `/agents`, or **Jobs** or **Monitors** to open `/jobs` with a running item of that type selected.

Open `/jobs` even while a response is running. A single job opens directly in live output (Esc returns to chat, Enter shows the list). With multiple jobs, the list opens first. Select a background command or monitor with the arrow keys. Enter shows live output. Use Ctrl+D/U to move half a page and Ctrl+F/B to move a full page. Ctrl+S stops the job. Esc returns to the jobs list, and Esc from the list returns to the main chat. Viewing output is local. Toki keeps up to 24 tasks, including four running tasks. The panel shows the last 32 KiB of combined stdout and stderr. Toki keeps the most recent 1 MiB per job in memory and up to 100 MiB of older output in a private temporary file. The oldest bytes roll off first. If disk storage fails, only the memory buffer remains. Toki releases the file when it drops the job or closes the session.

Ask Toki to list jobs, check a job's status or inspect its output. The `background` tool's `list` and `status` actions report IDs, commands, elapsed time, retained bytes and state or exit code without sending logs. `output` returns 4 KiB by default. `limit` sets the maximum bytes returned (1–32768). `offset` skips bytes backwards from the current end before filtering. With `match`, Toki selects lines containing the literal text in the preceding 1 MiB. For example, `{"action":"output","id":1,"offset":4096,"limit":4096}` reads the page before the latest 4 KiB. Keeping a larger local log does not add it to model requests.

Job completions, monitor exits, matches and subagent results can trigger a model turn. Toki waits one second after a notification to group available results into one request. Quiet monitors make no polling requests. A monitor matches a case-sensitive literal substring on lines up to 8 KiB. It can stop on the first match or keep watching. Toki groups matches for at least one second and sends the count and up to 512 bytes of the latest matching line. This can send log data to the current provider and consume tokens. Tasks stop on session close or connection change and are not restarted on resume. Use foreground programs, not daemons that leave the process group.

## Bash environment

Configure inheritance from the process that launched `tk` in `~/.config/toki/config.yaml`. This applies only to agent Bash commands, not MCP, Git plugin management or provider authentication. Restart `tk` after editing.

```yaml
bash:
  inherit: minimal
  allow: [USER, TMPDIR, GOPATH, GOCACHE, 'LC_*']
  deny: [LC_ALL]
```

- `minimal`: `PATH`, `HOME`, nonempty `SSH_AUTH_SOCK` and `LANG=C.UTF-8`. Allow `LANG` to inherit the parent locale instead. Deny `SSH_AUTH_SOCK` to omit the agent socket.
- `none`: inherit proxy variables and variables matched by `allow`. For example, `bash: {inherit: none, allow: [PATH, HOME]}`.
- `all` (default): inherit the parent environment except variables matched by `deny` and model keys. Toki excludes configured `key_env` names for all providers and models in every mode, even if `allow` matches. This can expose credentials and enable startup code such as `BASH_ENV`. Prefer explicit allowlists.

Rules are case-sensitive names, prefixes (`'GO*'`) or suffixes (`'*_TOKEN'`); quote wildcards in YAML. `deny` wins over `allow`. No values are configured here. Toki supplies `TOKI_OUTPUT` and, when skills are available, `TOKI_SKILLS` itself. It never inherits either value. Bash itself may initialize variables such as `PWD` and `PATH`. This is not a sandbox: commands can still read files, access the network and use inherited agent sockets.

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

### Shortened output

Toki applies content-aware folding only to complete, successful output. See [How Toki saves tokens](tokens.md) for Go test summaries, repeated commands and file diffs.

- Passing TAP tests and some repetitive diffs and resource lists get shorter previews.
- Consecutive `rg` or `grep` matches that differ only by sequential numbers can appear as a range.
- For five or more identical `INFO` or `DEBUG` messages with increasing UTC timestamps, Toki keeps both ends and reports how many lines it skipped.

Read the original file linked from the preview for exact JSON, YAML or patches. A trailing ` # raw` bypasses folding, not hard limits. If compaction removes the original file read, Toki rebuilds the preview from visible results. `/status savings` separates file diffs from exact repeats.

Commands run in separate Bash processes. Toki sets no time limit on Bash commands. Press Esc to stop a running command in the TUI. Toki allows any number of calls per model response. The interactive TUI allows 128 model requests per turn; print mode and plain text fallback allow 24. Configure `limits.requests` and `limits.print_requests`; `0` removes the limit and the last request is then reserved only when a limit is set.

If Bash arguments or an MCP call fail validation, Toki rejects the entire batch before execution. It asks the model to correct the batch up to three times in a row within the turn’s request limit. A valid batch resets the counter. If the corrections fail, the error says how many were tried. Toki does not automatically rerun commands that exit with an error.

Large output does not stop a command. Above 48,000 bytes of combined stdout and stderr, Toki shows the first and last 24,000 bytes and the number of bytes omitted. MCP results use the same rule and save the full result to `$TOKI_OUTPUT`. It saves the first 16 MiB in a private session file and reports truncation or a save failure. Use the quoted `$TOKI_OUTPUT` path from the result with `grep` or `sed` to inspect the log without rerunning the command. Logs may contain secrets and persist until you delete the session. Toki does not save output files for `!!` commands.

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

Run `make screenshots` from the repository root to regenerate the five PNGs, both themes of the README animation and the Asciinema recording in `docs/screenshots/`. The same command draws both pixel charts from `benchmarks/results.csv` and derives the dark ibis from `docs/assets/mascot.svg`. Run `make screenshots-check` to compare fresh captures with the saved files. Both commands build a temporary `tk` and leave your installed binary alone.

The animation plays in the README. To replay the same repair in your terminal, run `asciinema play docs/screenshots/terminal-demo.cast`. Only terminal playback requires Asciinema.

The [gallery harness](../scripts/gallery/gallery_test.go) uses a private tmux socket, a temporary HOME and a local mock API. It checks that the repair passes the test before it saves the demo. The PNGs, animation and recording use real terminal frames. The harness hides the blinking cursor and normalizes elapsed times. The recording uses fixed playback delays. When the UI changes, update the scripted keys and expected text, then regenerate the gallery.

Reference environment: Linux, tmux, Bash, GNU sed, Python 3 and DejaVu Sans Mono (regular and bold). Set `DEJAVU_DIR` if the TTF files are outside `/usr/share/fonts/truetype/dejavu`. Font versions affect pixel comparisons. Rendering dependencies live in a separate Go module; the first build needs the modules cached or available for download. No provider credentials or model calls are needed.

### Release signing

For signed releases the maintainer configures the GitHub Actions variable `TOKI_RELEASE_PUBLIC_KEY` (raw 32-byte Ed25519 public key as 64 lowercase hex characters) and the Actions secret `TOKI_RELEASE_SIGNING_KEY` (matching Ed25519 PEM private key). Keep the private key out of the repository. The build jobs receive only the public key. The publish job signs each archive’s tag, filename and SHA-256 digest and publishes a detached `.sig`. If the configured keys do not match, publication fails. Without a configured public key, the workflow produces notification-only builds. Changing the pinned key requires a trusted manual reinstall.

### Social preview

`make social-preview` regenerates [the ibis cover](assets/social-ibis.png) and [the terminal cover](assets/social-terminal.png). Both are 1280 × 640 PNGs under 1 MiB. Upload one under **Settings → General → Social preview** on GitHub. Committing the PNG alone does not update the repository's Open Graph image.
