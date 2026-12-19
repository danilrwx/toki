# Toki (Токи)

**`tk` is a terminal coding agent written in Go.** One model, Bash for local work, and optional MCP servers. Use it interactively to work through a change, or pipe a diff into `tk -p` and get plain text back.

```text
┃ Find the failing test and fix it without changing the public API.

↳ Bash ×3 · go test · cat quota.go

  Fixed the boundary check. All 18 tests pass.

  4s (↑324/2.3K ↓156)

┃

example-coder · reasoning default · ctx 1.8%
```

> **Bash and MCP tools run without confirmation or a sandbox.** Commands have your filesystem and network access. The configured provider receives prompts, selected skills and command results. Use an isolated environment without sensitive files or credentials. Read-only wording is not an access restriction.

[Quick start](#quick-start) · [Login](#login) · [Terminal](#terminal) · [Sessions](#sessions) · [Models](#models) · [Usage and cache](#usage-and-cache) · [Plugins and MCP](#plugins-and-mcp) · [Skills](#skills) · [Providers](docs/providers.md)

## Quick start

Build with Go 1.27.3 and Make. The resulting `tk` binary needs Bash at runtime. Git is required for installing and updating skills and plugins.

```sh
make build
./tk --version
./tk
```

When no config exists, first chat or print use writes `~/.config/toki/config.yaml` with mode `0600` and stops **before making a request**. On subsequent launches, interactive `tk` can show the login or model picker even before you replace the placeholder. The generated template uses a placeholder endpoint; replace it if you use another service. Here is a generic configuration:

```yaml
default: work
providers:
  team:
    base_url: https://api.example.com/v1
    key_env: WORK_API_KEY
    discovery: true
aliases:
  work: team/YOUR_MODEL_ID
```

Set `base_url` to the API prefix **without** `/chat/completions`. Export the variable named by `key_env` in your shell. Try `./tk models team` (`./tk models team` for the generated template) if the server supports discovery. Replace `YOUR_MODEL_ID` with a model that supports function calls. Keep the key itself out of YAML. Run Toki from the directory you want it to work in.

```sh
./tk                                     # interactive chat
./tk 'Find the source of the test failure' # start with a task
./tk -r                                  # continue the latest saved session here
./tk -p 'Explain the package layout'      # answer once and exit
git diff | ./tk -p 'Review this diff'     # stdin is data, not a second prompt
```

In print mode, stdout contains the answer; commands and diagnostics go to stderr. Input from a pipe is limited to 1 MiB of UTF-8. **Print mode still runs Bash and saves a session.**

## Login

Type `/login` in chat, choose a [built-in or configured provider](docs/providers.md#built-in-connections) and press Enter. Use `/logout` to remove its **local** credential. Neither command sends a prompt. Never type a key or a callback URL into the chat editor.

**ChatGPT subscription:** `openai` is built in unless the name is already in use. No API key is required. If the selected model is available to your account, you can start like this:

```sh
./tk login openai
./tk models openai                # local suggestions, not a subscription check
./tk --model openai/gpt-6.3-astra   # example; use an ID available to your account
./tk logout openai                 # optional: forget the local login
```

Open the printed URL in a browser on the same machine and complete sign-in within five minutes. Toki listens on `127.0.0.1:1455` and requires the ChatGPT direct-access grant. It uses OpenAI Responses, not another CLI's login. Signing in does not change the active model or send the previous chat. Toki opens the model picker after login in an empty chat. For an existing conversation use `/new` first, then Ctrl+P and type `openai/`. **`openai-api/` is separate and uses paid API credentials.**

**API keys:** for named Bearer providers, use `/login` or `./tk login team` and enter the key at the hidden terminal prompt. When discovery is enabled, saving a key requests that provider’s model list once, not a generation. The key stays saved even if the catalog is unavailable. An exported `key_env` takes precedence; unset it before saving a key. `./tk login` lists available sign-in options. `./tk logout team` does not unset shell variables or revoke credentials at the provider.

Toki stores credentials in private files, **not an encrypted keychain**. Bash runs as your user and can read them. See [authentication details](docs/providers.md#authentication) for profile isolation, manual setup and limitations.

## Terminal

Type `/` for the command menu or `/help` for shortcuts. Use ↑/↓ to select, Tab to complete and Enter to run. The interface inherits your terminal palette. Markdown styling is display-only; saved responses and `-p` output keep the original Markdown.

| Action | Key or command |
|---|---|
| Send a prompt / insert a newline | Enter / Ctrl+J or Alt+Enter |
| Search project files / saved conversations | `@` / `@@` at the end of the draft |
| Recall a prompt / search prompt history | ↑/↓ on empty input / Ctrl+R |
| Edit the draft externally while idle | Ctrl+G, using `$VISUAL` or `$EDITOR` |
| Edit an earlier request in a new branch | Tab on empty input → ↑/↓ → `e` → edit → Enter |
| Inspect MCP servers, tools and OAuth logins | `/mcp` |
| Sign in / forget a local login | `/login` / `/logout` |
| Choose a model / reasoning level | Ctrl+P or `/model` / `/effort` |
| Show exact Bash commands instead of summaries | Ctrl+O or `/bash` |
| Clear the display but keep the conversation | Ctrl+L or `/clear`; Ctrl+O reveals hidden history |
| Scroll / jump to the beginning or end | Wheel or PgUp/PgDn / Ctrl+Home or Ctrl+End |
| Copy text to clipboard | Left drag (with wheel scrolling enabled) |
| Select text for native copy | Shift+drag, or `/mouse` then drag |
| Cancel the active turn / quit while idle | Esc / Ctrl+D on empty input or `/exit` |

**While Toki works**, choose when your next message should take effect:

- **Enter steers the current task.** The running command finishes. Toki skips unstarted commands in the batch and sends your correction at the next step. If a final answer was already in flight, it follows up automatically.
- **Ctrl+Q or `/queue TEXT` schedules a separate task.** Up to 16 tasks wait in order. Each starts after the previous answer is saved. Ctrl+Enter also works when the terminal distinguishes it from Enter.
- **Alt+↑** returns pending messages to the draft for editing. A failure or cancellation restores unsent text instead of running the queue. Esc cannot undo commands that already ran.

In `@` and `@@` menus, Ctrl+P selects the previous match and Ctrl+N the next. Tab or Enter inserts the selection. `@` inserts a path, not file contents. The picker scans up to 20,000 files, skipping `.git`, `node_modules`, `.venv`, `target` and `vendor`. Large pastes over 1,000 characters appear as a short marker. The full paste is sent and saved on submission: this saves screen space, not tokens.

## Sessions

Sessions belong to the current directory. On interactive exit, Toki prints a command to reopen the **exact** saved session, including a custom `--config` if used. Run it from the same directory.

```sh
./tk --session chat-1234567890      # example ID; use the one printed on exit
./tk -c -p 'Which tests are left?'  # latest session, one more turn
```

| Goal | Action | What carries over |
|---|---|---|
| Continue | `/resume` to pick, `-r` or `-c` for latest | Saved conversation, model alias and skill instructions |
| Start over | `/new` | Current model, effort and startup skills, no conversation |
| Try another approach | `/fork` | Full history and independent copies of output logs; no model call |
| Focus on a new goal | `/handoff GOAL` | One tool-free request extracts a brief. Review the draft, then press Enter to send it. |
| Refer to another chat | `@@` | A path to a local JSONL snapshot; Bash can read it on demand |

`/session` shows the full ID, model and message count. `/resume` supports fuzzy search and marks branches with `↳ #parent`. Editing an earlier request branches just before that message. Neither branching nor resuming restores project files, changes the working tree or replays old commands.

Handoff sends the current history to the selected provider and can cost as much as another full-context request. The extraction counts toward the new chat. The original remains intact. A draft does not replace the latest saved conversation until its first turn completes.

`@@` exports only user and assistant text, not system instructions, tool calls or tool results. The source must have the same endpoint. Snapshots can still contain secrets.

## Models

Toki supports **OpenAI-compatible Chat Completions** and **OpenAI Responses**. Configure each connection once, then use an alias or the provider name and a full model ID. Only the first slash separates them: `team/vendor/coder` sends `vendor/coder` upstream.

```sh
./tk providers                    # configured connections and auth types
./tk models                       # local list: aliases, declared and cached IDs
./tk models team                  # discover IDs if enabled and cache is missing or stale
./tk models team --refresh        # explicitly refresh this connection
./tk --model team/vendor/coder    # direct ID; discovery is not required
./tk --model work                 # shortcut defined under aliases
```

`tk providers` lists 23 built-in connections plus your own. `saved` means a credential file exists, `env` means the key variable is set, and `local` needs no login. These are local checks only. `tk models` and Ctrl+P show configured models, offline suggestions for connected providers and cached IDs. Use `tk models PROVIDER` to populate a local server or refresh an expired API catalog. The catalog is cached privately for 24 hours and never added to model requests. Discovery returns IDs, not proof of Bash support, prices or context limits.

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

Switch models on the same connection with Ctrl+P. To change to another named provider, use an empty chat with no draft or startup skills, or start `./tk --model fast` without resume flags. `--config PATH` selects a different file. Existing top-level `models:` entries with full `url`, `key_env` and `id` remain supported. Keep those entries for old sessions. Toki also reads legacy `config.json` when the default YAML file is absent.

See [provider configuration and migration](docs/providers.md) for details. Responses events are buffered until completion. Live token display is not implemented yet.

## Usage and cache

`4s (↑324/2.3K ↓156)` reports elapsed time and summed input and output across the turn, including tool round trips. `↑324/2.3K` means 324 uncached input tokens out of 2.3K total input tokens. Missing cache data shows `↑—/2.3K`. If input or output counts are incomplete, only time is shown. `ctx` is different: it shows the **last saved request's input**, as a percentage of `context_window` if configured, otherwise as tokens. `—` means unknown.

- `/usage` shows the last turn and recorded session totals. **Fresh input** = input − cache read. **Without cache read** = fresh input + output. Session totals cover completed turns, not failed turns or history saved before tracking began.
- `prices` are optional USD per million tokens. Cost estimates require the relevant prices and counters. They do not measure subscription quota.
- `/cache` shows the last measured hit rate and alert counts. Toki reads `prompt_tokens_details.cached_tokens` or `input_tokens_details.cached_tokens` from usage; missing data is not a miss.

OpenAI Responses uses the same opaque session identifier for `prompt_cache_key`, `session-id` and `x-client-request-id`. Resuming a session keeps it; a new chat or fork gets its own. Matching identifiers do not guarantee reuse: the prompt prefix (including tool definitions) must also match, and the provider controls routing and expiration.

For inputs of at least 4,000 tokens, Toki warns if reuse goes from nonzero to zero, or drops by at least 35 percentage points to below 50%. Comparisons use consecutive requests, not turn averages. After five idle minutes following a large cache hit, Toki warns that reuse **may** have expired. This is a local reminder, not a provider TTL. No keepalive request is made. Set `cache_warn_after: 0s` to disable the reminder.

## Plugins and MCP

A plugin is a trusted Git snapshot of **skills and MCP server definitions**. For example, a shared `ai-common` repository can supply both `skills/kaiten-helper/SKILL.md` and a root `.mcp.json` with `loop`, `outline` and `kaiten`. No Pi installation or plugin runtime is required.

```sh
./tk plugins install git@example.org:team/ai-common.git  # replace with your Git URL
./tk plugins list
./tk skills list
./tk mcp list                 # local only; shows transport and source
./tk mcp login loop           # explicit browser login, if required
./tk mcp tools loop           # connect and list the server's tools
./tk --skill kaiten-helper
```

`plugins install REPO [NAME]` uses the repository basename by default. Local clones, HTTPS and SSH are supported. Toki imports `skills/` and **one** root manifest: `mcp.yaml` if present, otherwise `.mcp.json`. A plugin may contain just one of these resources. Toki does not run npm hooks, Pi extensions or unrelated repository scripts. Only the selected skill text enters the prompt. Use `--skill ai-common:kaiten-helper` to disambiguate names. Standalone skills win short-name conflicts.

```sh
./tk plugins update ai-common   # replace skills and MCP definitions together
./tk plugins update             # update each installed plugin
./tk mcp logout loop            # optional: forget this local grant before removing
./tk plugins remove ai-common   # standalone skills and personal mcp.yaml are untouched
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
  outline:
    disabled: true
```

Personal entries **replace** a plugin entry of the same name. `disabled: true` suppresses it. Two plugins defining the same server require a personal override. HTTP uses Streamable HTTP over HTTPS (HTTP only on `127.0.0.1`). Stdio runs `command` directly in the working directory with `PATH`, `HOME`, `LANG` and explicit `env` entries. Values in `headers` and `env` expand environment variables at connection time, not during install. Arguments are literal.

For HTTPS servers with OAuth discovery and dynamic client registration, omit static headers and run `/mcp login NAME` or `tk mcp login NAME`. Open the URL in a browser that can reach the loopback callback. Choose permissions on the provider's consent screen. Grants and refresh tokens are private to Toki, scoped to the server name and URL. `/mcp logout NAME` removes the local grant, not the upstream authorization. Model `/login` is separate.

**What the model sees:** with no enabled servers, only Bash. With MCP, `tool_search` adds server names and short descriptions, not URLs, headers or a full schema catalog. Searching a server loads up to five matching tool schemas at a time (20 per turn). The server starts only on demand. Calls appear as `MCP mcp__SERVER__TOOL`; results go to the model and saved session. Connections close at the end of the turn. Use `/mcp tools NAME` to inspect a server without a model request.

## Skills

Install once, activate explicitly. Only selected `SKILL.md` files enter the prompt. Inspect them before use: their instructions can cause the model to run commands.

```sh
./tk skills install git@example.org:team/skills.git review docs
./tk skills list
./tk skills info review
./tk --skill review -p 'Review the documentation'
./tk skills update review
./tk skills remove docs
```

Use a trusted SSH, HTTPS or local Git repository with `skills/<name>/SKILL.md`. Omit names to install all skills. Repeat `--skill` or use `/skills` in chat. Toki copies committed files without running package scripts. `skills update` refreshes installed skills only; local changes block updates and removal. Local sources follow local HEAD. No background sync.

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

Toki shortens selected **complete, successful** outputs, including repeated log lines, passing Go and TAP tests, and exact sequential patterns in some diffs and resource listings. A shortened result points to its original file. Read that file for literal JSON, YAML or patches. A trailing ` # raw` bypasses folding, not hard limits.

Commands run in separate Bash processes. The default limits are 60 seconds and 48,000 bytes of combined output per command, 12 calls per model response and 128 model requests per turn in the interactive TUI (24 in print mode and plain text fallback). The last request is reserved for a text answer or progress report. Exceeding the output limit stops the command; a complete original is not available in that case.

## Development

```sh
make fmt     # format using golangci-lint
make lint    # golangci-lint v2.15.0
make check   # offline tests with -race, then go vet
make build   # replace ./tk after a successful build
```
