<h1 align="center">Toki</h1>

<p align="center"><strong>A coding agent that respects your tokens.</strong></p>
<p align="center">One agent. One binary. No unnecessary context.</p>

<p align="center">
  <img src="docs/toki-readme.gif" width="900" alt="Toki running in the terminal, showing Bash activity and token usage">
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#take-the-wheel">Controls</a> ·
  <a href="#gallery">Gallery</a> ·
  <a href="#benchmarks">Benchmarks</a> ·
  <a href="#count-what-you-send">Token usage</a> ·
  <a href="docs/providers.md#built-in-connections">Providers</a> ·
  <a href="docs/guide.md">Field guide</a>
</p>

## Why Toki?

You run a test suite, change one line, and run it again. The model needs to know **what changed**. It rarely needs another copy of the same thousand lines.

- **Send less, keep the evidence.** Toki folds repetitive Bash output and saves the original locally for inspection. Run the same command again and it still executes. If a large, successful result is byte-for-byte identical, the model gets a short note instead of another copy. Earlier messages stay in place so the provider can reuse the prompt prefix.
- **See what each turn costs in tokens.** `↑324/2.3K ↓156` means 324 uncached input tokens out of 2.3K input, plus 156 output. That’s about **2.5K total** and **480 without cache reads**, including intermediate tool requests. A cache hit reduces the second number, not the first.
- **Keep control of the work.** Inspect the exact commands, redirect a running task, or branch from an earlier message. Sessions stay on disk. Resume with `tk -r` instead of explaining the problem again.

> [!WARNING]
> Toki runs Bash and MCP tools **without confirmation or a sandbox**, even with `-p`. Use an isolated workspace. Your model provider receives prompts, selected skills and tool results. Sessions are saved locally, including piped input.

## Benchmarks

We replayed **16 tasks** through the real Toki, stock Pi and Codex CLIs. A local mock issued the same shell commands to each agent, including a migration across eight modules and a 4,160-record data merge. Each agent made 147 requests.

| Agent | Estimated total tokens | Excluding simulated cache reads |
|---|---:|---:|
| **Toki** | **696,534** | **106,326** |
| Pi | 1,183,645 | 145,437 |
| Codex CLI | 2,299,353 | 266,073 |

This measures **context overhead, not coding ability**. The second column of numbers models prefix reuse, not a provider bill. Repetitive logs account for much of the difference: excluding both log tasks, Toki used 5.4% fewer tokens than Pi after simulated reads. Pi used fewer on four individual tasks, including the migration.

[Per-task results and reproduction](docs/benchmarks.md#agent-comparison) · [Raw CSV](benchmarks/results.csv) · [Output filtering](docs/benchmarks.md#tool-output-size) · [FreeHand and related research](docs/benchmarks.md#research-and-limits)

## Install

**Shell installer** · Linux, macOS and OpenBSD

```sh
curl -fsSL https://raw.githubusercontent.com/danilrwx/toki/master/scripts/install.sh | sh
```

The [installer](scripts/install.sh) verifies the latest release archive against `SHA256SUMS` and installs `tk` in `~/.local/bin` without `sudo`. Set `TOKI_INSTALL_DIR` to change the destination. [Download an archive](https://github.com/danilrwx/toki/releases/latest) if you prefer to install manually.

**Go install** · Go 1.27.3 or later

```sh
go install github.com/danilrwx/toki/cmd/tk@latest
```

Make sure the install directory is on your `PATH` (`$GOBIN` or usually `~/go/bin` for Go). Both methods require Bash at runtime.

## Quick start

```sh
tk login openai
tk
```

Open the sign-in link on the same machine, then pick a model with **Ctrl+P**. `openai` uses your ChatGPT login. `openai-api` uses separately billed API credits. Toki never switches between them automatically.

<details>
<summary><strong>Prefer an API key, a local model or a source build?</strong></summary>

```sh
tk login openrouter   # hidden key prompt, or set OPENROUTER_API_KEY
tk models ollama      # list models from a running local server
tk providers          # inspect all connections without contacting them
```

Choose a model that supports function calls. Toki speaks OpenAI Chat Completions and Responses. See the [provider list](docs/providers.md#built-in-connections) for Gemini, Anthropic, DeepSeek, Groq, LM Studio and more.

```sh
git clone https://github.com/danilrwx/toki.git
cd toki
make build
./tk --version
```

</details>

For one-off commands, pass `--model provider/id` or set `default` in `~/.config/toki/config.yaml`. For example, if your account has access:

```yaml
default: openai/gpt-6.3-astra
```

### From a pipeline to a conversation

```sh
git diff --staged | tk -p 'What could break in production?'
```

Found something worth fixing? Run **`tk -r`** in the same directory. The review is already in the chat. Ask Toki to write a failing test, watch it run, then steer the fix without pasting the diff again.

In print mode, the answer goes to **stdout** and commands go to **stderr**. Pipe the answer into another tool or save it as Markdown.

## Gallery

These are `tk` sessions captured in tmux, rendered with a dark terminal palette. The [local demo](docs/guide.md#readme-screenshots) runs real shell commands. `gpt-5.4` is a demo label; responses, token counts and prices come from a local mock.

Press **Ctrl+O** to see what ran. The follow-up in the editor is ready to send with **Enter**.

![Toki inspecting retry.py, fixing the boundary condition and rerunning the test](docs/screenshots/terminal-chat.png)

**Steer and queue** · Ctrl+Q queues a follow-up. Enter redirects the current task.

![Two tasks queued while a correction is being typed](docs/screenshots/terminal-queue.png)

<details>
<summary><strong>Quick settings and cache diagnostics</strong></summary>

**`/settings`** · Filter the list, then press Enter to change a setting.

![Quick settings with cache retention selected](docs/screenshots/terminal-settings.png)

**`/cache`** · Check reuse, refresh estimates and prefix changes.

![The last request and session totals with and without cache reads](docs/screenshots/terminal-cache.png)

</details>

## Take the wheel

You ask Toki to fix a flaky test. Halfway through, you remember the public API is frozen.

| While Toki works | What happens |
|---|---|
| Type `Keep the public API unchanged` → **Enter** | The running command finishes. Toki skips the rest of the batch and takes the correction. |
| Type `Now check the race detector` → **Ctrl+Q** | The next task waits until the current answer is saved. |
| **Alt+↑** | Pull pending messages back into the editor. |
| **Ctrl+O** | Expand the Bash summary into the exact commands. |
| **Esc** | Stop the turn. Changes already made stay on disk. |

### Try the other idea

**`/fork`** copies the conversation without calling the model. **Tab** on an empty prompt lets you branch from an earlier message and edit it. Both branches share your working tree, so use a Git worktree if you need separate files.

Ready to move from debugging to shipping? Type `/handoff Write release notes for this fix`. Toki spends one model request drafting a focused brief. Edit it before you send it to the new chat.

[All shortcuts](docs/guide.md#terminal) · [Sessions and branches](docs/guide.md#sessions)

## Count what you send

`/usage` separates the last turn from the session total. `/cache` shows the last measured hit rate, changes to the prompt prefix and the overhead of automatic cache refreshes. Missing provider counters appear as `—`, not zero.

In one [750-line log experiment](docs/guide.md#cache-example), the model recovered two exact values after the file was deleted. Across all five requests it used **32,841 tokens total** and **8,427 without cache reads**. The first read still counted in full. These are token counts, not a billing estimate or a guaranteed hit rate.

### A small prompt, even with a big toolbox

- **`@`** inserts a file path. **`@@`** links another chat through a local snapshot. Neither pastes the contents into your prompt.
- **Bash** folds repetitive output and keeps the original of shortened results on disk. Hard output limits still apply.
- **Skills** load when you select them. **MCP** starts with a tool search and fetches matching schemas on demand. No MCP servers configured? The model gets just Bash.

[Skills](docs/guide.md#skills) · [Git plugins and MCP](docs/guide.md#plugins-and-mcp) · [Data and limits](docs/guide.md#local-data-and-limits) · [Development](docs/guide.md#development)
