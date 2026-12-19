<!--
Copyright 2026 Daniil Antoshin
SPDX-License-Identifier: Apache-2.0
-->

<h1 align="center">Toki</h1>

<p align="center"><strong>A coding agent that respects your tokens.</strong></p>
<p align="center">Find the bug, patch the code, and run the tests from your terminal.<br>Use your ChatGPT account, an API key, or a local model.</p>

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

**Linux, macOS, OpenBSD** · One binary. No `sudo`. Requires Bash.

```sh
curl -fsSL https://raw.githubusercontent.com/danilrwx/toki/master/scripts/install.sh | sh
```

From your project directory, sign in with ChatGPT and start Toki:

```sh
tk login openai
tk
```

Pick a model with **Ctrl+P**. No OpenAI API key needed. The [installer](scripts/install.sh) puts `tk` in `~/.local/bin`; add it to your `PATH` if needed. Stable builds [update automatically](docs/guide.md#updates). Run `tk update` to check now or set `TOKI_AUTO_UPDATE=0` to opt out.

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
> Toki runs commands without confirmation or a sandbox. Use an isolated workspace. Your model provider receives prompts, selected skills and tool results. Session history stays on disk.

## Features

- **Token efficiency.** Keep long coding sessions lean while preserving the full conversation on disk. [How it works ↓](#how-toki-saves-tokens)
- **Model freedom.** Use your ChatGPT subscription, an API key, a local model or a custom endpoint.
- **Autonomous execution.** Let Toki inspect the code, make edits and run tests without stopping for approval at every step.
- **Live steering.** Send a correction or a screenshot mid-task. Queue the next job while the current one runs.
- **Persistent sessions.** Resume with `tk -r`, branch from an earlier message or hand off a focused brief to a new chat.
- **Local-first storage.** Keep conversations, settings and saved command output on your machine. No Toki account required.
- **Extensibility.** Install a team’s skills and MCP connections from a single Git repository.
- **Visible usage.** See total and uncached tokens per turn and session, plus estimated costs when prices are configured.
- **Terminal-native UI.** Read Markdown, inspect commands, search past prompts and open your editor without leaving the session.
- **Unix simplicity.** One Go binary. Pipe in a diff, send the review to stdout and keep diagnostics on stderr.

## How Toki saves tokens

**Send less on every request**

- **Small starting prompt.** One agent starts with Bash instead of a catalog of specialized tools.
- **On-demand context.** Skills load when selected. MCP tool schemas load on demand. `@` and `@@` point to files and past chats instead of pasting their contents.
- **Reversible filtering.** Toki condenses repetitive command output and keeps the original on disk so the model can check the details.
- **Exact deduplication.** Run the same command twice and it still executes twice. If a large successful result is identical, only the repeat is abbreviated.

**Reuse what’s already cached**

- **Stable prompt prefixes.** Toki appends new instructions and abbreviates later copies rather than rewriting earlier messages. This helps providers reuse previous input.
- **Cost-aware refresh.** When idle, Toki can refresh a prompt once if the estimated savings justify it. A refresh adds total tokens and can incur charges. Disable it in `/settings`.

## Benchmarks

Across **16 scripted tasks**, Toki used **41% fewer estimated tokens than Pi** and **70% fewer than Codex CLI**. Excluding simulated cache reads, the reductions were **27% and 60%**, respectively.

All three agents ran the same commands against a local mock. This measures context overhead, not coding quality or actual charges. [See the per-task results and reproduce the comparison →](docs/benchmarks.md#agent-comparison)

## Gallery

<p align="center">
  <a href="docs/screenshots/terminal-chat.png"><img src="docs/screenshots/terminal-chat.png" width="48%" alt="Toki inspecting a retry loop, fixing an off-by-one error and rerunning the test"></a>
  <a href="docs/screenshots/terminal-queue.png"><img src="docs/screenshots/terminal-queue.png" width="48%" alt="Toki working through a fix with two tasks queued and a correction in the editor"></a>
</p>

<p align="center">
  <a href="docs/screenshots/terminal-cache.png"><img src="docs/screenshots/terminal-cache.png" width="48%" alt="Cache reuse and session totals"></a>
  <a href="docs/screenshots/terminal-settings.png"><img src="docs/screenshots/terminal-settings.png" width="48%" alt="Quick settings in the terminal"></a>
</p>

<sub>Terminal screenshots use a [local demo](docs/guide.md#readme-screenshots) with real shell commands and simulated model responses, usage and prices.</sub>

---

[Keyboard shortcuts](docs/guide.md#terminal) · [Sessions](docs/guide.md#sessions) · [Skills](docs/guide.md#skills) · [Plugins and MCP](docs/guide.md#plugins-and-mcp) · [Benchmarks](docs/benchmarks.md) · [Development](docs/guide.md#development)

## License

Copyright 2026 Daniil Antoshin. Licensed under the [Apache License 2.0](LICENSE).
