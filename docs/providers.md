<!--
Copyright 2026 Daniil Antoshin
SPDX-License-Identifier: Apache-2.0
-->

# Provider support in Toki

Toki supports named connections to **OpenAI-compatible Chat Completions**, **OpenAI Responses** and **Anthropic Messages** endpoints. Start with the [quick start](../README.md#quick-start). The final section covers future protocols.

## One connection, many models

A developer with 80 models behind one gateway should specify its URL and credential once. A developer with a local server should not need a catalog, an API key or a cloud account. Neither should have to rebuild `tk` when a new model appears.

Keep four concepts separate:

| Concept | Example | Responsibility |
|---|---|---|
| Connection | `work` | Where requests go, which credentials may be used there, whether discovery is allowed |
| Protocol | `openai-chat-completions` | Serialize turns and tools; parse responses, usage and errors |
| Model ID | `zdr/gpt-6-luna` | Opaque upstream identifier, including slashes |
| Alias | `luna` | Optional local shortcut, never sent upstream |

A provider ID names a connection, not a vendor. Two accounts on the same host can be separate connections. Ten servers speaking the same protocol should share an adapter. No router, plugin runtime or additional model call is needed.

## Built-in connections

Run `tk providers` to see effective profiles. No YAML is needed for these connections. A configured provider of the same name replaces the whole preset; a legacy `models` name with that prefix (for example `openai/old`) reserves the namespace. There is no implicit fallback between endpoints.

| Profile | Credential | Protocol |
|---|---|---|
| `openai` | ChatGPT browser login | Responses, offline model suggestions |
| `openai-api` | `OPENAI_API_KEY` | Responses, separately billed API |
| `anthropic-native` | `ANTHROPIC_API_KEY` | Native Anthropic Messages and Models API |
| `anthropic`, `gemini` | `ANTHROPIC_API_KEY`, `GEMINI_API_KEY` | OpenAI compatibility endpoints, not native Messages or GenerateContent |
| `openrouter`, `flant`, `deepseek`, `xai` | `OPENROUTER_API_KEY`, `FLANT_API_KEY`, `DEEPSEEK_API_KEY`, `XAI_API_KEY` | Chat Completions |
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
    base_url: https://llm-api.flant.ru/v1
    key_env: FLANT_API_KEY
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

Toki uses a public dynamic client, a per-installation device ID, OAuth state and PKCE (S256). The loopback callback supplies the issued client ID. The grant must include `chatgpt.tokens.use.direct`. Toki does not use the ID token for identity. Access tokens go only to `https://api.openai.com/v1/responses`. Token exchange and refresh use `auth.openai.com`. Credentials are refreshed on demand within three minutes of expiry; concurrent refreshes are serialized. Toki does not read or overwrite Pi or Codex credentials.

Responses requests set `store: false` and request encrypted reasoning data. The local session preserves response items and call IDs for replay. Toki waits for `response.completed` before running tools; partial argument events never authorize execution. This path requires a server that supports Responses SSE. Live progress text is not streamed to the screen.

### Other providers

`tk login team` reads a Bearer key from a hidden terminal prompt. It does not accept a key on the command line. If discovery is enabled, saving requests `/models` once; a failed catalog lookup does not erase the key. `key_env` takes precedence over saved credentials. Named providers with `auth: none` and legacy flat `models` entries do not appear in the login picker. Legacy entries still read their configured environment variable.

`tk logout NAME` removes Toki's saved credential for that profile, not server-side grants, exported keys, existing sessions or cache files. Secrets are bound to the profile name, authentication kind, endpoint and key variable. Changing those fields does not migrate saved keys. Log out before removing a profile. Files under `~/.config/toki/auth/` use mode `0600`; this does not protect them from processes running as your user, including Bash tools. Store them only in a trusted, isolated environment.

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

`ctx` uses a positive `context_window` from YAML first. Otherwise, a fresh discovery catalog can supply a positive integer `context_window` or `context_length` per model. The same value applies to aliases. Older ID-only catalogs still work. If neither is available, Toki uses bundled reference sizes for recognized model IDs (Pi 1.10.0 catalog). For ChatGPT models such as GPT-6.3 Astra, Toki uses the standard input ceiling (272,000) by default. With extended context enabled, the fallback is the Codex CLI 0.179 catalog’s extended maximum (872,000). `~` marks an estimate, not a confirmed account limit. No Pi or Codex installation is required. `/context` shows the source. Set `context_window` in YAML to override the reference size. The standard input ceiling still applies when extended context is off. Unknown IDs without metadata show only tokens.

Only sorted, unique IDs, optional context limits and recognized token prices are stored in the OS user cache (`~/.cache/toki/models/` by default on Linux). Files are private and atomically replaced. Different keys use different cache filenames. `tk models` and the picker can show previously cached IDs even when older than 24 hours. Run `tk models NAME` to revalidate an expired list. Network errors, HTTP 429 and server failures can fall back to cached IDs with a warning. HTTP 401/403 invalidates the entry. A catalog is not an entitlement check.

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

The native adapter uses bounded non-streaming JSON responses. It supports text, inline images and tool-use/result pairs. `max_output_tokens` defaults to 4,096 for this protocol. Extended thinking and automatic prompt-cache writes are not enabled. Cache reads and cache creation that the provider reports are counted separately; if writes occur, set the model’s `prices.cache_write` (USD per million) before Toki can estimate their cost.

### Token prices

Explicit per-model `prices` in YAML win. Otherwise a fresh `/models` catalog may supply prices. OpenRouter `pricing.prompt`, `pricing.completion` and optional `pricing.input_cache_read` are USD per token. For other gateways, rates are used only when `pricing` also declares `currency: USD` and `unit: per_token` or `per_million_tokens`. An ID-only response (including a Flant catalog without recognized price metadata) does not set a price. `tk models PROVIDER --refresh` updates the local catalog; Toki does not poll pricing endpoints.

When no catalog rate is available, a small snapshot from Pi 1.10.0's OpenAI/Codex catalog supplies **API-equivalent estimates** for exact model IDs on ChatGPT and the official OpenAI API connection. It uses the long-context tier for requests above 272,000 input tokens where specified. These are reference rates, not subscription charges. They are never substituted for Flant or other gateways. Existing historical requests are not repriced. Pricing is a token-only estimate and does not include unrelated provider fees.

## Roadmap: protocols, not one client per brand

Some of these services already have connection presets. Native adapters and compatibility testing are separate work.

| Path | Candidate services | What needs separate work |
|---|---|---|
| Chat Completions | Flant, OpenRouter, DeepSeek, Groq, Together, Fireworks, xAI, Mistral, compatible gateways | Start with the existing adapter. Test tool arguments, role ordering, token limits, optional reasoning fields and usage per service. |
| Local Chat Completions | llama.cpp, vLLM, Ollama, LM Studio | Explicit `auth: none` on loopback; verify tool support for the selected model and chat template. |
| Responses | OpenAI API | Typed input/output items, call IDs, reasoning items, stream events and cached input. |
| ChatGPT subscription | OpenAI direct access | Implemented using the Responses API. No Codex CLI dependency. Verify account eligibility during sign-in. |
| Messages | Anthropic and compatible gateways | Native adapter available. Validate gateway-specific model IDs and limits. |
| GenerateContent | Gemini Developer API | Content parts, function responses, thought signatures and usage metadata. |
| Cloud integrations | Azure OpenAI, Vertex AI, Amazon Bedrock | Deployment or regional URLs, identity and signing. Add only on demand using maintained SDKs where needed. |

A gateway can expose a model from another vendor. Choose the protocol the **gateway** speaks, not the model creator's native API. Do not silently downgrade a rejected tool request into a text-only conversation.

## Implementation order

1. **Available now:** Chat Completions, Responses and Anthropic Messages, ChatGPT sign-in, API-key login, aliases, optional discovery and a local picker.
2. **Streaming Chat Completions.** Assemble fragmented calls by index. Never execute partial arguments or retry an already executed batch. Capture final usage even when it arrives after the last content chunk.
3. **Incremental Responses display.** Render text deltas while waiting for the final validated item sequence.
4. **Messages and GenerateContent.** Add only after recorded synthetic fixtures cover tool calls, cancellation, resume and usage. Defer cloud-specific authentication until there is a concrete user.

### Session and accounting invariants

- Save the resolved connection, protocol, upstream model ID and endpoint fingerprint, not just an alias. Reject a repointed alias on resume; an explicit model override is allowed only on the same trusted connection. Keep existing sessions bound to their original URL and legacy profile. Never auto-fail over across connections, including `@@` and handoff.
- Preserve protocol-specific replay data such as reasoning items and signatures alongside display text. A text-only transcript cannot reliably reconstruct a tool exchange. Reject incompatible replay rather than dropping required fields.
- Normalize input **including** cache reads exactly once. Keep cache reads, cache writes, output and reasoning counters distinct. Do not add reasoning twice when it is included in output. For example, 1,000 input including 800 cached and 50 output means 1,050 total and 250 without cache reads. Missing cache data means the latter is unknown.
- Do not aggregate estimated dollars across unsupported tariffs as if all requests had prices. A subscription quota is not a token price. Reset cache comparisons when the connection or model changes.

### Offline checks

`go test -race ./...` uses local HTTP fixtures. The tests cover direct and aliased selection, discovery, cache isolation, redirects, authorization failures, local no-auth and resume. They also compare serialized model requests before and after adding 1,000 model entries. OAuth callback, refresh and Responses tool replay are tested with local fixtures, not a live subscription.

## Design references

- [fx v0.0.21: configured providers](https://github.com/vercel-labs/fx/blob/v0.0.21/src/core/config/configured_provider.zig) separates protocols, authentication and opt-in model discovery. Its [catalog cache](https://github.com/vercel-labs/fx/blob/v0.0.21/src/core/model_catalog_cache/model_catalog_cache.zig) scopes entries by access metadata.
- Pi 1.10.0, `docs/models-configuration.md` and `docs/providers.md`: provider-level API selection, model overrides, protocol compatibility and separate authentication. Toki can adopt those distinctions without copying every compatibility option up front.
