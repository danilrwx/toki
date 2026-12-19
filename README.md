<!--
Copyright 2026 Daniil Antoshin
SPDX-License-Identifier: Apache-2.0
-->

<h1 align="center">Toki</h1>

<p align="center"><strong>A coding agent that respects your tokens.</strong></p>
<p align="center">Find the bug, patch the code, and run the tests from your terminal.<br>Use your ChatGPT account, an API key, or a local model.</p>

<p align="center">
  <a href="#quick-start"><strong>Get started</strong></a> ·
  <a href="docs/providers.md#built-in-connections">Choose a model</a> ·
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

Pick a model with **Ctrl+P**. No OpenAI API key needed. The [installer](scripts/install.sh) puts `tk` in `~/.local/bin`; add it to your `PATH` if needed.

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

## Give it a bug

Try this on a branch with a failing test:

```text
Reproduce the failure. Make the smallest fix you can, then rerun the test.
Show me the diff and tell me what you couldn't verify.
```

Press **Ctrl+O** to see every command behind the fix.

![Toki inspecting a retry loop, fixing an off-by-one error and rerunning the test](docs/screenshots/terminal-chat.png)

### Catch a mistake mid-run? Just type.

Send `Keep the public API unchanged` with **Enter** to redirect the work. Paste a screenshot with **Ctrl+V** to show what broke. Use **Ctrl+Q** for a follow-up that should wait its turn.

![Toki working through a fix with two tasks queued and a correction in the editor](docs/screenshots/terminal-queue.png)

Close the terminal and come back tomorrow. **`tk -r`** picks up the last conversation in this project. Want to try another approach? **`/fork`** branches the conversation without another model request. Both chats share your working tree.

## Keep the failure. Skip the noise.

When a worker prints the same line 500 times, this is what the model sees:

```text
waiting for worker
[498 identical lines omitted]
waiting for worker
worker ready
```

Toki also gives the model a path to the original output. In this [reproducible example](docs/benchmarks.md#tool-output-size), **9,520 bytes became 131**, including that path. A file with 500 distinct rows went through unchanged.

Across [16 scripted tasks](docs/benchmarks.md#agent-comparison), Toki used **41% fewer estimated tokens than Pi and 70% fewer than Codex CLI**. All three ran the same commands against a local mock. That measures context overhead, not coding quality or your bill. [See the results with and without simulated cache reads →](docs/benchmarks.md#results)

<details>
<summary><strong>See where your tokens go</strong></summary>

Every turn shows uncached input, total input and output, including tool round trips. Open `/usage` for session totals or `/cache` to investigate a miss.

![Cache reuse and session totals](docs/screenshots/terminal-cache.png)

Use `/settings` to adjust caching, reasoning effort and the Bash environment. Automatic cache refreshes can use quota or incur charges.

![Quick settings in the terminal](docs/screenshots/terminal-settings.png)

</details>

<sub>Terminal screenshots use a [local demo](docs/guide.md#readme-screenshots) with real shell commands and simulated model responses, usage and prices.</sub>

---

[Keyboard shortcuts](docs/guide.md#terminal) · [Sessions](docs/guide.md#sessions) · [Skills](docs/guide.md#skills) · [Plugins and MCP](docs/guide.md#plugins-and-mcp) · [Benchmarks](docs/benchmarks.md) · [Development](docs/guide.md#development)

## License

Copyright 2026 Daniil Antoshin. Licensed under the [Apache License 2.0](LICENSE).
