<!--
Copyright 2026 Daniil Antoshin
SPDX-License-Identifier: Apache-2.0
-->

<h1 align="center">Toki</h1>

<p align="center"><strong>A coding agent that respects your tokens.</strong></p>
<p align="center">Run <code>tk</code> in your repo. Give it a failing test, a bug report, or a screenshot.<br>Use your ChatGPT subscription, an API key, or a local model.</p>

<p align="center">
  <a href="#quick-start"><strong>Get started</strong></a> ·
  <a href="#features">Features</a> ·
  <a href="#how-toki-saves-tokens">Token savings</a> ·
  <a href="docs/benchmarks.md#agent-comparison">Compare with Pi and Codex</a> ·
  <a href="docs/guide.md">Docs</a>
</p>

<p align="center">
  <img src="docs/toki-readme.gif" width="900" alt="Toki, a coding agent for your terminal">
</p>

## Quick start

The [installer](scripts/install.sh) puts one binary in `~/.local/bin`. It works on Linux, macOS and OpenBSD. You’ll need Bash, but not `sudo`.

```sh
curl -fsSL https://raw.githubusercontent.com/danilrwx/toki/master/scripts/install.sh | sh
```

If you use ChatGPT, open your project directory and sign in. You won’t need an API key.

```sh
tk login openai
tk
```

Pick a model with **Ctrl+P**. If your shell can’t find `tk`, add `~/.local/bin` to your `PATH`.

Stable builds [check for updates](docs/guide.md#updates). Only builds with a pinned signing key install updates automatically. Run `tk update` to check now or set `TOKI_AUTO_UPDATE=0` to opt out.

<details>
<summary>Use an API key, a local model, or a different install method</summary>

```sh
tk login openai-api   # separately billed OpenAI API
tk login openrouter   # enter your key at the hidden prompt
tk models ollama      # list models on your local server
tk providers          # list available connections
```

Pick a model that supports tool calls. See [all providers](docs/providers.md#built-in-connections) and [configuration examples](docs/guide.md#models).

[Download a binary](https://github.com/danilrwx/toki/releases/latest) or install with Go 1.27.3+:

```sh
go install github.com/danilrwx/toki/cmd/tk@latest
```

</details>

> [!WARNING]
> Toki runs commands without confirmation or a sandbox. Use an isolated workspace. Your model provider receives prompts, applicable `AGENTS.md` instructions, skill metadata, selected skills and tool results. Session history stays on disk.

## Features

- **See what ran.** Toki can trace a bug through your repo, edit files and run tests. Press **Ctrl+O** to see the exact commands.
- **Change course mid-task.** Type a correction and hit **Enter**, or paste a screenshot with **Ctrl+V**. If it can wait, press **Ctrl+Q** to queue it.
- **Pick up where you left off.** Run `tk -r` in the same directory tomorrow. Your chat and saved command output are still there. No Toki account needed.
- **Try another approach.** Use `/fork` to branch the conversation or `/handoff` to start fresh with a brief you can edit. Both chats use the same working tree.
- **Stay in the terminal.** Search old prompts with **Ctrl+R**, open a draft in your editor with **Ctrl+G**, and read the Markdown response right in your shell.
- **Use your team’s tools.** Install skills and MCP connections from a single Git repo. Bring your own [model endpoint](docs/guide.md#models).
- **Pipe a review into a file.** With a default model set, run `git diff --staged | tk -p 'What could break?' > review.md`. Commands go to stderr, so the file contains just the answer.
- **Know what each turn used.** Toki counts every trip to the model, including the ones between commands. `/status` shows totals with and without cache reads, plus an estimated cost if you’ve set prices.

## How Toki saves tokens

A coding agent might read the same file three times while fixing a bug. You want it to check the file each time. You probably don’t want three copies of it in the conversation.

**What goes into a request**

- Toki starts with a short prompt and Bash. It discovers [instructions and skills](docs/guide.md#skills) at startup, reads skill bodies on demand and looks up MCP tools as it needs them.
- `@` points to a file and `@@` to a previous chat. The model can search either one without you pasting the whole thing.
- Toki shortens repetitive command output and saves the original locally. If the details matter, the agent can read them back.
- If the same command succeeds again and its large output matches byte for byte, Toki sends a short note in place of the second copy.

For long chats, `/compact` shortens old tool calls, replaces large results with local references and sets aside earlier images and reasoning. `/context restore` brings them back. Both work locally. Toki [manages the context budget automatically](docs/guide.md#context-checkpoints) unless you turn it off.

**What the provider can reuse**

Toki leaves the first copy in place and appends new instructions at the end. That keeps the start of the conversation stable, which helps the provider match it against the cache.

While you’re away, Toki can make periodic requests to keep the cache warm. It stops when the next request would bring the total refresh cost to half the estimated savings or more. These requests use tokens and may cost money. Turn off **Cache keepalive** in `/settings` if you’d rather wait for your next message.

## Benchmarks

We gave Toki, Pi and Codex CLI the same 131 shell commands across 16 tasks, from a single file lookup to a migration across eight modules. A local mock picked the commands so we could measure how much context each agent sent along the way.

[![Estimated total tokens and tokens excluding simulated cache reads: Toki 696,534 / 106,326; Pi 1,183,645 / 145,437; Codex CLI 2,299,353 / 266,073.](docs/benchmark.svg)](docs/benchmarks.md#results)

Toki used **41% fewer estimated tokens than Pi** and **70% fewer than Codex CLI**. After subtracting simulated cache reads, the gaps narrowed to **27% and 60%**. Repetitive logs accounted for much of the difference with Pi.

[See the results for each task](docs/benchmarks.md#results) · [Run the comparison yourself](docs/benchmarks.md#reproduce-the-comparison) · [Download the CSV](benchmarks/results.csv)

## Gallery

<p align="center">
  <a href="docs/screenshots/terminal-chat.png"><img src="docs/screenshots/terminal-chat.png" width="720" alt="Toki fixes a retry limit and shows the Python code and diff in color"></a>
</p>

**Watch the terminal demo:** [download the Asciinema recording](docs/screenshots/terminal-demo.cast), then play it from the repository root:

```sh
asciinema play docs/screenshots/terminal-demo.cast
```

The [demo](docs/guide.md#readme-screenshots) runs real shell commands. A local mock supplies the replies, token counts and prices.

<details>
<summary>More screenshots: queue, cache, settings and usage</summary>

<p align="center">
  <a href="docs/screenshots/terminal-queue.png"><img src="docs/screenshots/terminal-queue.png" width="720" alt="Queue picker with one steering message and two follow-up tasks"></a>
</p>

<p align="center">
  <a href="docs/screenshots/terminal-cache.png"><img src="docs/screenshots/terminal-cache.png" width="720" alt="Cache reuse and session totals"></a>
</p>

<p align="center">
  <a href="docs/screenshots/terminal-settings.png"><img src="docs/screenshots/terminal-settings.png" width="720" alt="Quick settings in the terminal"></a>
</p>

<p align="center">
  <a href="docs/screenshots/terminal-status.png"><img src="docs/screenshots/terminal-status.png" width="720" alt="Session usage and last-turn token counts"></a>
</p>

</details>

---

[Shell completion](docs/guide.md#shell-completion) · [Keyboard shortcuts](docs/guide.md#terminal) · [Sessions](docs/guide.md#sessions) · [Skills](docs/guide.md#skills) · [Plugins and MCP](docs/guide.md#plugins-and-mcp) · [Benchmarks](docs/benchmarks.md) · [Development](docs/guide.md#development)

## License

Copyright 2026 Daniil Antoshin. Licensed under the [Apache License 2.0](LICENSE).
