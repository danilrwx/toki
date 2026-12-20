<!--
Copyright 2026 Daniil Antoshin
SPDX-License-Identifier: Apache-2.0
-->

<h1 align="center">Toki</h1>
<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/mascot-dark.svg">
    <img src="docs/mascot.svg" width="152" alt="Toki the pixel-art ibis">
  </picture>
</p>
<p align="center"><em>Toki, a shinobi from the Village Hidden in the Terminal.</em></p>

<p align="center"><strong>A fast, lightweight terminal coding agent that saves tokens.</strong></p>
<p align="center">One Go binary. Use your ChatGPT subscription, an API key, or a local model.</p>
<p align="center">
  <a href="docs/benchmarks.md#startup-and-memory"><strong>24 ms</strong> to the first prompt · <strong>23 MiB</strong> idle memory · <strong>18 MiB</strong> binary</a><br>
  <sub>Linux ARM64 · median of 20 warm starts · no model requests</sub>
</p>

<p align="center">
  <a href="#quick-start"><strong>Get started</strong></a> ·
  <a href="#benchmarks">Compare with Pi and Codex</a> ·
  <a href="docs/guide.md">User guide</a>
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

## Why Toki?

- **Fast and lightweight.** One 18 MiB binary. [24 ms to the first prompt and 23 MiB of RAM at idle](docs/benchmarks.md#startup-and-memory) on Linux ARM64.
- **Token-efficient by design.** Toki can send just the changes when it rereads a file and fold repetitive logs. It used 70% fewer estimated tokens than Codex CLI in [our benchmarks](#benchmarks).
- **Bash first.** One shell tool lets Toki search code, filter results and run tests in a single call. Fewer tool descriptions leave more context for your code. Add [Skills](docs/guide.md#skills) and [MCP](docs/guide.md#plugins-and-mcp) when you need them.
- **Transparent usage.** Track token usage, cache hits, context savings and estimated costs. See remaining subscription limits right in the terminal when your provider reports them.

Microsoft’s [Freehand study](https://arxiv.org/abs/2612.02442) illustrates the difference: its Bash-only agent used about **350 tokens** for instructions and tool definitions, compared with **5,200–15,100** in the other agents studied (Table 1).

## Benchmarks

Across 16 scripted tasks, Toki used **41% fewer estimated tokens than Pi** and **70% fewer than Codex CLI**. Excluding simulated cache reads, the reductions were **27% and 60%**.

<a href="docs/benchmarks.md#results">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/benchmark-pixel-dark.svg">
    <img src="docs/benchmark-pixel-light.svg" width="900" alt="Estimated total tokens and tokens excluding simulated cache reads: Toki 696,534 / 106,326; Pi 1,183,645 / 145,437; Codex CLI 2,299,353 / 266,073.">
  </picture>
</a>

A local mock gave each agent the same 131 shell commands. This measures context size, not coding quality or response time. Repetitive logs explain much of the gap with Pi.

[Results by task](docs/benchmarks.md#results) · [Reproduce the comparison](docs/benchmarks.md#reproduce-the-comparison) · [CSV](benchmarks/results.csv)

---

[Keyboard shortcuts](docs/guide.md#terminal) · [Configuration](docs/guide.md#models) · [Development](docs/guide.md#development) · [Apache 2.0](LICENSE)
