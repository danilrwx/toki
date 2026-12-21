<!--
Copyright 2026 Daniil Antoshin
SPDX-License-Identifier: Apache-2.0
-->

<h1 align="center">Toki</h1>
<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/mascot-dark.svg">
    <img src="docs/assets/mascot.svg" width="152" alt="Toki the pixel-art ibis">
  </picture>
</p>
<p align="center"><strong>A terminal coding agent in one Go binary.</strong></p>
<p align="center">Use ChatGPT, an API key or a local model.</p>

<p align="center">
  <a href="#quick-start"><strong>Get started</strong></a> ·
  <a href="#benchmarks">Compare with Pi and Codex</a> ·
  <a href="docs/README.md">Documentation</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/terminal-demo.gif">
    <img src="docs/screenshots/terminal-demo-light.gif" width="720" alt="Toki fixes a Python retry bug, runs the test and shows the diff">
  </picture>
</p>

## Quick start

Install `tk` on Linux, macOS or OpenBSD. The [installer](scripts/install.sh) uses `~/.local/bin` and needs no `sudo`. Toki runs commands with Bash.

```sh
curl -fsSL https://raw.githubusercontent.com/danilrwx/toki/master/scripts/install.sh | sh
```

In your project directory, sign in with ChatGPT and start Toki:

```sh
tk login openai
tk
```

Press **Ctrl+P** to pick a model. Try: `Reproduce the failing test, fix the bug, and show me the diff.`

[API keys and local models](docs/providers.md#built-in-connections) · [Download a binary](https://github.com/danilrwx/toki/releases/latest) · [Automatic updates](docs/guide.md#updates)

> [!WARNING]
> Toki runs commands without confirmation or a sandbox. Use an isolated workspace. Your model provider receives prompts, project instructions, skill metadata and tool results. Toki stores chat history locally.

## How Toki saves tokens

Toki can send a diff when it rereads a file, shorten repetitive logs and summarize passing tests. It starts with one tool, Bash. If you connect MCP servers, Toki looks up tool definitions as needed.

Use `/status savings` to check how much output Toki removed. Use `/cache` to see how much input your provider reused.

[Examples and limits](docs/tokens.md) · [Skills](docs/guide.md#skills) · [MCP setup](docs/guide.md#plugins-and-mcp)

## Benchmarks

On Linux ARM64, Toki reached the first prompt in **24 ms** and used **23 MiB** of idle memory. The binary was **18 MiB**. [Startup measurements](docs/benchmarks.md#startup-and-memory)

Across 16 scripted tasks, Toki used **41% fewer estimated tokens than Pi** and **70% fewer than Codex CLI**. Excluding simulated cache reads, the reductions were **27% and 60%**.

<a href="docs/benchmarks.md#results">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/benchmark-pixel-dark.svg">
    <img src="docs/assets/benchmark-pixel-light.svg" width="900" alt="Estimated total tokens and tokens excluding simulated cache reads: Toki 696,534 / 106,326; Pi 1,183,645 / 145,437; Codex CLI 2,299,353 / 266,073.">
  </picture>
</a>

A local mock gave each agent the same 131 shell commands. This measures context size, not coding quality or response time. Repetitive logs explain much of the gap with Pi.

[Results by task](docs/benchmarks.md#results) · [Reproduce the comparison](docs/benchmarks.md#reproduce-the-comparison) · [CSV](benchmarks/results.csv)

---

[Keyboard shortcuts](docs/guide.md#terminal) · [Configuration](docs/guide.md#models) · [Development](docs/guide.md#development) · [Apache 2.0](LICENSE)
