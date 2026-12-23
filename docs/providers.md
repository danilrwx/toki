<!--
Copyright 2026 Daniil Antoshin
SPDX-License-Identifier: Apache-2.0
-->

# Providers

[Built-in connections](#built-in-connections) · [Configuration](#yaml) · [Sign in](#authentication) · [Prices](#token-prices)

## One connection, many models

Set the URL and credentials once per connection. Then choose a model by ID or give it a shorter name.

Choose the protocol your server accepts: Chat Completions, OpenAI Responses or Anthropic Messages.

| Concept | Example | What it means |
|---|---|---|
| Connection | `work` | Where requests go, which credentials may be used there, whether discovery is allowed |
| Protocol | `openai-chat-completions` | How the server expects messages and tool calls |
| Model ID | `zdr/gpt-6-luna` | Exact model name on the server, including slashes |
| Alias | `luna` | Optional local shortcut, never sent upstream |

Use separate connection names for two accounts on the same host.

## Built-in connections

Run `tk providers` to see effective profiles. No YAML is needed for these connections. A configured provider of the same name replaces the whole preset; a legacy `models` name with that prefix (for example `openai/old`) reserves the namespace. There is no implicit fallback between endpoints.

| Profile | Credential | Protocol |
|---|---|---|
| `openai` | ChatGPT browser login | Responses, offline model suggestions |
| `openai-api` | `OPENAI_API_KEY` | Responses, separately billed API |
| `openai-codex` | Separate ChatGPT browser login | Codex Responses (SSE), offline model suggestions |
| `anthropic-native` | `ANTHROPIC_API_KEY` | Native Anthropic Messages and Models API |
| `anthropic`, `gemini` | `ANTHROPIC_API_KEY`, `GEMINI_API_KEY` | OpenAI compatibility endpoints, not native Messages or GenerateContent |
| `openrouter`, `deepseek`, `xai` | `OPENROUTER_API_KEY`, `DEEPSEEK_API_KEY`, `XAI_API_KEY` | Chat Completions |
| `mistral`, `groq`, `cerebras`, `together` | `MISTRAL_API_KEY`, `GROQ_API_KEY`, `CEREBRAS_API_KEY`, `TOGETHER_API_KEY` | Chat Completions |
| `fireworks`, `moonshot`, `zai`, `minimax` | `FIREWORKS_API_KEY`, `MOONSHOT_API_KEY`, `ZAI_API_KEY`, `MINIMAX_API_KEY` | Chat Completions |
| `nvidia`, `huggingface`, `vercel` | `NVIDIA_API_KEY`, `HF_TOKEN`, `AI_GATEWAY_API_KEY` | Chat Completions |
| `ollama`, `lmstudio`, `llamacpp`, `vllm` | Loopback without a key, ports 11434, 1234, 8080, 8000 respectively | Chat Completions |

These are connection presets, not guarantees of provider compatibility. Model IDs, tool support and account access can change. `tk models openai` always shows the bundled ChatGPT suggestions offline. With a saved login, they also appear in Ctrl+P. The picker never asks for an OAuth token refresh. A saved credential may be expired or revoked. For local runtimes, run `tk models ollama` (or the matching profile) to cache installed models before starting chat.

## YAML

Start small. `api` defaults to `openai-chat-completions`; `key_env` means Bearer authentication. Discovery is off unless requested in the connection. `base_url` includes the API prefix, not the operation path.

```yaml
default: luna
providers:
  work:
    base_url: https://api.example.invalid/v1
    key_env: WORK_API_KEY
    discovery: true
aliases:
  luna: work/zdr/gpt-6-luna
  flash: work/deepseek-v4.1-flash-1214
```

For more connections, add entries under `providers`. This example also shows optional model metadata. IDs and limits are examples, not built-in defaults.

```yaml
default: local/coder
providers:
  local:
    base_url: http://127.0.0.1:8000/v1
    auth: none
    models:
      coder:
        context_window: 32768
        efforts: []
  router:
    base_url: https://openrouter.ai/api/v1
    key_env: OPENROUTER_API_KEY
    discovery: true
aliases:
  remote: router/vendor/model-name
```

`api` accepts `openai-chat-completions`, `openai-responses` or `anthropic-messages`. Supply `key_env` for Bearer authentication or `auth: none` with no `key_env` for a server on `127.0.0.1`. Toki only requires credentials when contacting that provider. A local server still needs a model and chat template that support function calls.

Provider and alias names start with an ASCII letter or digit and may also contain dots, underscores or hyphens. An alias must point directly to `provider/id`. Toki splits at the first slash and never guesses a provider based on model name. A model missing from discovery can still be selected directly.

## Authentication

`/login` opens a local picker. `tk login` lists providers from the command line. The selected authentication method is explicit: a missing subscription login does not fall back to paid API credits, and an API connection does not reuse ChatGPT credentials.

```yaml
default: assistant
providers:
  openai:
    auth: chatgpt
  paid:
    api: openai-responses
    base_url: https://api.openai.com/v1
    key_env: OPENAI_API_KEY
  team:
    base_url: https://gateway.example.org/v1
    key_env: TEAM_API_KEY
aliases:
  assistant: openai/gpt-6.3-astra
```

The model ID is an example, not a guarantee of access. `openai: {auth: chatgpt}` is implicit unless a configured provider or legacy `openai/...` model occupies that namespace. If `openai` already names your API-key service, add `subscription: {auth: chatgpt}` and use `/login subscription` and `subscription/MODEL_ID` instead.

### ChatGPT

1. Run `tk login openai` or choose **Sign in with ChatGPT** in `/login`.
2. Open the link printed by Toki. Use a browser that can reach the same machine's `127.0.0.1:1455`. If another CLI is signing in on that port, finish or stop its login first. There is no device-code or manual callback fallback.
3. Choose a model by ID or alias. No model is selected automatically, and OAuth catalog discovery is disabled. Login itself runs no generations. Subsequent requests can consume subscription quota.

### OpenAI Codex

Run `tk login openai-codex`, then choose an `openai-codex/MODEL_ID` model. In the TUI, `/login` and the model picker show **OpenAI Codex** separately from **OpenAI**. **OpenAI** still offers both the ChatGPT direct login (`openai`) and the paid API (`openai-api`).

Codex uses a separate OAuth grant and sends model requests only to `https://chatgpt.com/backend-api/codex/responses`. It uses a browser callback on `localhost:1455`. Toki does not import Pi or Codex CLI credentials, share tokens across OpenAI profiles, or fall back to another profile. On an HTTP 401 without reported usage, Toki can refresh the credential and retry the request once. Tools that already ran do not run again.

### ChatGPT direct credentials

Toki uses OAuth with PKCE (S256), a per-installation device ID and a public client. The callback provides the client ID. The grant must include `chatgpt.tokens.use.direct`.

- `auth.openai.com` handles sign-in and token refresh. Toki refreshes tokens on demand within three minutes of expiry, one refresh at a time.
- Only `https://api.openai.com/v1/responses` receives the access token for model requests.
- Toki does not read or overwrite Pi or Codex credentials.

Responses requests use `store: false` and ask for encrypted reasoning. Toki saves response items and call IDs locally for replay. The server must support Responses SSE. Tools wait for `response.completed`, even if arguments arrive earlier.

### Other providers

Run `tk login team` and enter the Bearer key at the hidden prompt. Toki does not accept keys on the command line. If discovery is on, it requests `/models` once. A failed lookup does not erase the key.

`key_env` overrides saved credentials. The login picker skips `auth: none` and legacy `models` entries. Legacy entries still use their configured environment variable.

Run `tk logout NAME` before removing a profile. This deletes the saved credential only. It does not revoke grants, unset variables or remove chats and cache files.

Changing the profile name, authentication method, endpoint or key variable does not transfer saved keys.

**Credential files are not encrypted.** Files in `~/.config/toki/auth/` have mode `0600`. Processes running as your user, including Bash tools, can read them.

### Keeping old sessions

Add `providers` and `aliases` **alongside** top-level `models` to migrate gradually. Keep the existing aliases and full endpoint URLs for old chats. Do not define the same shortcut twice. A name like `work/x` in legacy `models` conflicts with a provider named `work`.

```yaml
default: team/vendor/coder
models:
  old: {url: https://example.org/v1/chat/completions, key_env: TEAM_KEY, id: vendor/coder}
providers:
  team: {base_url: https://example.org/v1, key_env: TEAM_KEY}
```

Even with the same URL, `old` and `team` are separate connections. New sessions bind to the provider name, protocol, key variable name and endpoint, not the secret value. Rotating a key does not prove that the account is unchanged. Use separate provider names for separate accounts. If a saved alias points to a different ID, explicitly select a model on the original connection with `tk -r --model team/vendor/coder`.

## Commands and network behavior

| Command | Network behavior |
|---|---|
| `tk --model flash` or `tk --model work/zdr/gpt-6-luna` | Resolve locally. No catalog request before the first turn. |
| `tk providers` | List built-in and configured connections, protocol, auth kind and local credential status. |
| `tk models` | List declared models, aliases, connected starter IDs and cached IDs. No network fan-out. |
| `tk models work` | Fetch on cache miss or after 24 hours, only if discovery is enabled. |
| `tk models work --refresh` | Force one authorized catalog refresh for that connection. |
| `/model` | Search the local list. Show provider, model and alias. No network request per keystroke. |

Toki appends `/models`, `/responses` or `/chat/completions` to the API prefix, preserving paths such as `/api/v1`. It rejects embedded credentials, query strings, fragments and redirects. A catalog request is a GET without prompts, tools or session IDs. It expects `{"data":[{"id":"vendor/model"}]}` and is limited to 8 seconds and 4 MiB.

### Context window

Run `/context` to see where the limit came from. Toki checks these sources in order:

1. `context_window` in YAML.
2. A positive `context_window` or `context_length` in a fresh model catalog.
3. A reference size for known IDs from the bundled Pi 1.10.0 catalog.

Aliases use the same limit. `~` means an estimate, not a confirmed account limit. Unknown models without metadata show only the token count.

For supported ChatGPT models, the default input ceiling is 272,000 tokens even with a larger YAML window. With [extended context](guide.md#extended-context), the fallback for GPT-6.3 Astra is 872,000 tokens (Codex CLI 0.179 catalog). Neither CLI needs to be installed.

### Model list cache

Run `tk models NAME` to refresh an expired list. The picker and `tk models` can still show IDs older than 24 hours. A listed model may not be available to your account.

- On network errors, HTTP 429 or server failures, Toki can show cached IDs with a warning.
- HTTP 401 or 403 invalidates the entry.
- Toki stores unique IDs, optional limits and known prices in private files, one per key. On Linux the default directory is `~/.cache/toki/models/`.

### Anthropic Messages and compatible gateways

Use `tk login anthropic-native` and `tk models anthropic-native` for the official API. The old `anthropic` compatibility profile is unchanged, so existing sessions do not switch wire protocols silently. To select a gateway that exposes Messages:

```yaml
providers:
  my-gateway:
    api: anthropic-messages
    base_url: https://gateway.example/v1
    key_env: GATEWAY_API_KEY
    models:
      my-model:
        max_output_tokens: 8192
```

Toki appends `/messages`. For this protocol the default authentication header is `x-api-key`; set `auth: bearer` if the gateway requires `Authorization: Bearer`. The optional catalog uses `/models` with the same authentication and `anthropic-version` header. Set `discovery: true` only if the gateway supports it.

The adapter accepts text, inline images and tool calls with results. `max_output_tokens` defaults to 4,096. Toki does not enable extended thinking or automatic cache writes.

Toki counts reported cache reads and writes separately. Set `prices.cache_write` in USD per million tokens to include writes in cost estimates.

### Token prices

Toki checks `prices` in YAML first, then a fresh `/models` catalog. Run `tk models PROVIDER --refresh` to update it. Toki does not poll for prices.

- OpenRouter reports `pricing.prompt`, `pricing.completion` and optional `pricing.input_cache_read` in USD per token.
- Other gateways must declare `currency: USD` and `unit: per_token` or `per_million_tokens` under `pricing`.
- A list of IDs alone supplies no prices.

For ChatGPT and the official OpenAI API, Toki can fall back to reference rates from Pi 1.10.0 for exact model IDs. Where applicable, requests above 272,000 input tokens use the long-context rate. Third-party gateways never use this fallback.

These are **API cost estimates**, not subscription charges. They exclude other fees. New rates do not change past estimates. The `/model` list and `/settings model` show the known rates beside each model ID; models without known rates show no amount.
