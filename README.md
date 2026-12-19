<h1 align="center">Toki</h1>

<p align="center"><strong>A coding agent that fits in a shell pipeline.</strong></p>
<p align="center">One Go binary · Bash by default · 23 provider presets · Local sessions</p>

<p align="center">
  <img src="docs/toki-readme.gif" width="900" alt="Toki running in the terminal, showing Bash activity and token usage">
</p>

<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#take-the-wheel">Controls</a> ·
  <a href="#count-what-you-send">Token usage</a> ·
  <a href="docs/providers.md#built-in-connections">Providers</a> ·
  <a href="docs/guide.md">Field guide</a>
</p>

```sh
git diff --staged | tk -p 'What could break in production?'
```

Found something worth fixing? Run **`tk -r`** in the same directory. The review is already in the chat. Ask Toki to write a failing test, watch it run, then steer the fix without pasting the diff again.

In print mode, the answer goes to **stdout** and commands go to **stderr**. Pipe the answer into another tool or save it as Markdown.

> [!WARNING]
> Toki runs Bash and MCP tools **without confirmation or a sandbox**, even with `-p`. Use an isolated workspace. Your model provider receives prompts, selected skills and tool results. Sessions are saved locally, including piped input.

## Quick start

With Go 1.27.3 or later and Bash:

```sh
go install github.com/danilrwx/toki/cmd/tk@latest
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

```text
4s (↑324/2.3K ↓156)
```

**324 uncached input tokens** out of 2.3K total input, plus **156 output tokens**. That includes every model request in the turn. A dash means the provider didn't report a number. `/usage` shows totals. `/cache` helps investigate a sudden miss.

In one [Astra low](docs/guide.md#cache-example) test, Toki read a 750-line log, deleted it, then recovered two requested values from the conversation. The last request used **47 uncached input tokens out of 8,219**.

### A small prompt, even with a big toolbox

- **`@`** inserts a file path. **`@@`** links another chat through a local snapshot. Neither pastes the contents into your prompt.
- **Bash** folds repetitive output and keeps the original of shortened results on disk. Hard output limits still apply.
- **Skills** load when you select them. **MCP** starts with a tool search and fetches matching schemas on demand. No MCP servers configured? The model gets just Bash.

[Skills](docs/guide.md#skills) · [Git plugins and MCP](docs/guide.md#plugins-and-mcp) · [Data and limits](docs/guide.md#local-data-and-limits) · [Development](docs/guide.md#development)
