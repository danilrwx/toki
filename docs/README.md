<!--
Copyright 2026 Daniil Antoshin
SPDX-License-Identifier: Apache-2.0
-->

# Quick start

Use an isolated checkout. Toki can edit files and run Bash commands without
asking for confirmation. It has no sandbox. Your provider receives project
instructions, prompts and tool results.

## Install and connect

On Linux, macOS or OpenBSD, the [installer](../scripts/install.sh) puts `tk`
in `~/.local/bin`. Make sure that directory is on your `PATH`.

```sh
curl -fsSL https://raw.githubusercontent.com/danilrwx/toki/master/scripts/install.sh | sh
```

For ChatGPT, run `tk login openai` and follow the sign-in instructions.
For an API key or a local model, use the [provider guide](providers.md#built-in-connections).

## Try one change

Run `tk` in your project directory. If Toki creates a config file and exits,
run `tk` again. Press **Ctrl+P** to choose a model, then press **Enter**.

Start with a question you can check against the code:

> Find the test for an empty input. Show me the file and test name. Don't edit anything.

If the case is missing, follow up in the same chat:

> Add one test for empty input. Run just that test and show me the diff.

Press **Esc** to stop a turn. Check `git diff` and `git status` in your shell.
Stopping a turn does not undo edits.

Type `/exit` to quit. Run `tk -r` in the same directory to reopen a chat.
Toki restores the conversation without rerunning commands or reverting files.

## Reference

- [Keyboard shortcuts](guide.md#terminal) · [Sessions](guide.md#sessions) · [Settings](guide.md#models)
- [How Toki saves tokens](tokens.md) · [Benchmark results](benchmarks.md#results)
- [Project instructions and skills](guide.md#skills) · [Plugins and MCP](guide.md#plugins-and-mcp)
- [Architecture](architecture.md) · [Build and test](guide.md#development)
