<!--
Copyright 2026 Daniil Antoshin
SPDX-License-Identifier: Apache-2.0
-->

# Toki benchmarks

[Startup and memory](#startup-and-memory) · [Tool output](#tool-output-size) · [Agent comparison](#results) · [Run it yourself](#reproduce-the-comparison) · [Provider counts](#provider-reported-usage)

## Startup and memory

[Toki v0.4.1](https://github.com/danilrwx/toki/releases/tag/v0.4.1), Linux ARM64, 100 × 32 pseudoterminal. The unpacked `tk` binary was 18,546,848 bytes (17.7 MiB).

| Measurement | Median | Range |
| --- | ---: | ---: |
| Launch to first prompt | 24.4 ms | 23.3–26.2 ms |
| Resident memory one second later | 23.4 MiB | 22.4–24.6 MiB |

We discarded one warm-up run and measured 20 new processes on the same host. Each had a fresh home directory, the welcome screen enabled, updates disabled and a single model configured on a loopback endpoint. A Python harness timed process launch until it read both the input marker and the model name from the terminal. It sampled RSS from `/proc/<pid>/statm` one second later.

These numbers describe a fresh chat with a warm filesystem cache. They exclude model latency and do not predict memory use in a long session with tool output or images.

## Tool output size

How much text does a tool result add to the model’s context? Run the [Go benchmark](../internal/agent/payload_test.go) locally. It generates fixtures in memory, uses a temporary directory, and needs no model, API key or running service.

```sh
go test ./internal/agent -run '^$' -bench '^BenchmarkToolPayload$' -benchtime=1x
```

| Synthetic fixture | Raw bytes | Bytes in context | Reduction |
|---|---:|---:|---:|
| 250 passing Go packages and 250 without test files | 21,007 | 105 | 99.5% |
| 500 search matches in sequentially numbered services | 21,397 | 140 | 99.3% |
| 500 timestamped INFO messages and a final error | 24,521 | 216 | 99.1% |
| 500 passing Go packages | 18,507 | 81 | 99.6% |
| 500 identical log lines and a final status | 9,520 | 131 | 98.6% |
| 500 distinct rows, read once | 7,007 | 7,007 | 0% |
| Same rows, one changed line on the second read | 14,022 | 7,227 | 48.5% |
| Same distinct rows, read twice | 14,014 | 7,096 | 49.4% |

Compare `raw-B` with `sent-B`. Both measure tool content in bytes, including exit status. They do not measure tokens or the full HTTP request.

In the last two rows the first read stays intact. The second adds 220 bytes for a one-line edit or 89 bytes for an exact repeat.

The benchmark checks that the saved copy matches the original byte for byte. It uses a ten-digit filename plus `.log` for stable counts. These examples are synthetic, not project averages.

## Agent comparison

Each agent ran the same shell commands in a temporary workspace. A local mock sent one command per step, then `DONE`. No model chose the commands or wrote code.

This measures the size of instructions, tool definitions and results. It cannot tell you which agent solves a task better.

### Results

The first three agent columns are estimated input plus scripted output. The last three subtract **simulated** cache reads. [CSV with all counters](../benchmarks/results.csv) · [Task definitions](../benchmarks/tasks.cjs) · [Runner](../benchmarks/compare.cjs)

| Task | Requests each | Toki | Pi | Codex | Toki − read | Pi − read | Codex − read |
|---|---:|---:|---:|---:|---:|---:|---:|
| lookup | 2 | 373 | 2,563 | 17,724 | 373 | 1,411 | 9,020 |
| search | 3 | 793 | 4,072 | 26,941 | 793 | 1,640 | 9,405 |
| failure | 3 | 822 | 4,121 | 26,940 | 822 | 1,689 | 9,404 |
| repair | 6 | 2,719 | 9,277 | 55,569 | 2,719 | 2,237 | 10,257 |
| status | 3 | 1,440 | 5,158 | 28,013 | 1,440 | 2,214 | 9,837 |
| diff | 3 | 12,483 | 15,759 | 35,109 | 6,467 | 7,567 | 13,477 |
| logs | 4 | 1,161 | 16,180 | 43,324 | 1,161 | 5,300 | 11,964 |
| dense | 3 | 4,707 | 7,989 | 30,868 | 2,531 | 3,637 | 11,284 |
| reread | 4 | 7,071 | 15,439 | 46,062 | 2,719 | 5,839 | 13,550 |
| changed | 4 | 9,105 | 13,465 | 44,081 | 4,753 | 5,785 | 13,489 |
| large-review | 13 | 82,567 | 97,304 | 181,519 | 9,095 | 11,032 | 17,807 |
| large-incident | 16 | 15,877 | 346,797 | 435,923 | 8,069 | 37,549 | 41,939 |
| large-repair | 19 | 74,659 | 94,954 | 249,684 | 10,403 | 10,090 | 18,516 |
| large-dense | 21 | 419,700 | 441,897 | 614,475 | 35,956 | 36,905 | 45,899 |
| large-migration | 22 | 27,954 | 51,262 | 233,111 | 8,754 | 5,566 | 14,743 |
| large-debug | 21 | 35,103 | 57,408 | 230,010 | 10,271 | 6,976 | 15,482 |
| **All tasks** | 147 | 696,534 | 1,183,645 | 2,299,353 | 106,326 | 145,437 | 266,073 |

| Subset | Toki total / − read | Pi total / − read | Codex total / − read |
|---|---:|---:|---:|
| 10 short tasks | 40,674 / 23,778 | 94,023 / 37,319 | 354,631 / 111,687 |
| 6 large tasks | 655,860 / 82,548 | 1,089,622 / 108,118 | 1,944,722 / 154,386 |
| All except `logs` and `large-incident` | 679,496 / 97,096 | 820,668 / 102,588 | 1,820,106 / 212,170 |

The totals weight long traces more heavily. Toki had the smallest total on all 16 traces. Pi had the lowest estimate after simulated reads on `repair`, `large-repair`, `large-migration` and `large-debug`. A larger initial prompt can cross the simulated cache threshold sooner. Changing that threshold or the mix of tasks changes the result.

### What the large tasks check

| Trace | Work and checks |
|---|---|
| `large-review` | Inspect a 90-file Git diff, fix the outlier, verify all 90 files and run `git diff --check`. |
| `large-incident` | Inspect 12 logs of 701 lines each, extract failure codes and verify the exact report. |
| `large-repair` | Inspect 10 neighboring modules, repair one of 120 services, add a regression script and rerun checks. |
| `large-dense` | Read 16 shards, merge 4,160 records and compare the entire export byte for byte. |
| `large-migration` | Rename a JSON field in eight clients, test each client and run 4,000 assertions together. |
| `large-debug` | Reproduce dropped zeros, fix a Python converter, regenerate six batches and compare all 1,500 values. |

The runner looks for a marker in each result. It allows a missing marker for broad log and diff reads when Codex reports truncation and exits successfully.

Codex omitted 15 markers: two in diffs and 13 in logs. Pi and Toki omitted none. All agents ran the same follow-up checks. Those checks were scripted in advance, so these counts do not measure task failures.

### Counting method

- One run per task per agent: 48 sessions, 441 requests, 393 shell calls. Each session starts with a fresh project, temporary HOME and no previous cache. We retained each CLI’s native system prompt, schemas and result formatting. Codex used its workspace-write sandbox; Pi and Toki used their normal Bash runners.
- `js-tiktoken` 1.0.21, `o200k_base`: encode the JSON object containing `instructions` (if present), `tools` and `input` in that order. Sum all requests, not only the final context. Output counts the serialized mock response item, not SSE framing or hidden reasoning. `first_input` includes the user prompt. JSON token counts are estimates, not the provider’s private serialization.
- For each request, compare its encoded input with the immediately preceding request in that session. Credit the longest identical prefix only if it reaches 1,024 tokens, rounded down to 128-token blocks. Assume no eviction. `simulated_without_read = input + output − simulated_read`. No cross-task reuse, actual cache hits, keepalive or provider billing are modeled.
- Timings, temporary paths, generated IDs and CLI versions can shift counts. This is one snapshot, not an average or a guaranteed saving. A quality comparison would need independent model runs and scoring, including unsuccessful attempts.

### Reproduce the comparison

Recorded on Linux ARM64 with Toki `ed9bc50`, stock `@earendil-works/pi-coding-agent` 1.10.0, `@openai/codex` 0.179.0, Node 22.19.0, Git 2.47.3, Bash, GNU utilities and Python 3.13.5. `gpt-5.4` is a fixture ID, **not** a model invocation. Use the actual stock Pi executable, not a wrapper loading extensions. Run from the repository root with the CLIs on `PATH` and `js-tiktoken` 1.0.21 available to Node. The comparison is optional and is not part of `make check`.

```sh
make build
# If needed, point NODE_PATH at an existing node_modules containing js-tiktoken.
PI_BIN=/path/to/stock/pi node benchmarks/compare.cjs > /tmp/toki-results.csv
# Or run just selected tasks:
PI_BIN=/path/to/stock/pi node benchmarks/compare.cjs lookup large-migration
```

The runner creates a new local server for each session, configures the client to use `127.0.0.1`, and does not pass user credentials to the children. The script runs actual commands, including edits and temporary Git fixture initialization. Inspect the scripts and use an isolated machine with trusted binaries. The harness is not a security sandbox.

### Refactor regression check

[Per-task comparison](../benchmarks/regression.csv) using the same offline runner, 16 tasks and 147 requests per Toki build. The fixture workspaces have no personal instructions or installed skills. These runs are separate from the historical comparison above.

| Toki build | Estimated total | Excluding simulated reads |
|---|---:|---:|
| `5359613` | 696,576 | 106,368 |
| `3c0d89d` (before the cleanup) | 700,336 | 107,440 |
| After the cleanup | 696,506 | 106,298 |

The nested-instructions reminder is now part of the small system prompt rather than a second unconditional addition at workspace discovery. The spread between the first and last runs is small enough to be noise. The 16 single-turn replays do not measure checkpoint savings. Multi-turn compaction is tested separately with synthetic journals and a fake model in [checkpoint tests](../internal/agent/checkpoint_test.go).

### Filter regression check

[Filter comparison](../benchmarks/filters.csv): both builds finished 16 tasks with 147 requests and no missing markers. Estimated totals rose from 693,723 to 693,740 tokens. Excluding simulated cache reads, they rose from 103,899 to 103,916.

These tasks do not cover the new Go, search and timestamp patterns. Unlike the byte benchmark, the runner leaves temporary paths unchanged.

## Provider-reported usage

In the [recorded cache experiment](guide.md#cache-example), the model read a synthetic log and later recovered two exact values after the file was removed. Across five requests:

| Measurement | Calculation | Tokens |
|---|---|---:|
| Total | 32,778 input + 63 output | **32,841** |
| Read from cache | Provider counter | 24,414 |
| Without cache reads | 32,778 − 24,414 + 63 | **8,427** |

Caching changes how much input is reused. It doesn't remove that input from the request. This single run is not a cost estimate or a comparison with another agent.

## Research and limits

These papers motivate the design. They are not head-to-head evaluations of Toki, Codex CLI and stock Pi.

- **Who decides what stays in context?** Microsoft Research’s [FreeHand paper](https://arxiv.org/abs/2612.02442) and [reference implementation](https://github.com/microsoft/FreeHand) explore giving the model control over its working context. Toki also separates the session journal from what the model sees, but uses deterministic rules to abbreviate repeated results. This preserves the earlier prompt prefix without asking the model to edit its own history.
- **Does a long context guarantee reliable recall?** Liu et al., [Lost in the Middle](https://arxiv.org/abs/2307.03172) (TACL 2024), found that performance on retrieval and multi-document QA often depended on where the relevant information appeared. This motivates reducing repetition, but does not prove that Toki’s filters improve coding accuracy.
- **Can shorter prompts preserve useful information?** Jiang et al., [LLMLingua](https://arxiv.org/abs/2310.05736) (EMNLP 2023), measured compression and task performance together. Their method uses a model to select tokens. Toki uses deterministic rules and keeps the original output available. Recoverability alone does not prove the agent will retrieve a missing detail.

Caching is separate from compression. [OpenAI’s prompt caching guide](https://platform.openai.com/docs/guides/prompt-caching) describes exact prefix matching. Toki abbreviates the **later** copy of repeated output because changing the first copy would change the prefix. A stable prefix makes reuse possible, not certain.

## Experimental skill loading

Run `make build` and `node benchmarks/skills.cjs` with `js-tiktoken` 1.0.21 available to Node. Each run uses a temporary HOME and workspace, a loopback Responses mock and two synthetic skills. The [57 runs](../benchmarks/skills.csv) compare legacy Bash `cat`, the separate `skill` tool and the internal `skill NAME...` command through Bash. The runner checks the prompt, tool schema and skill contents in request order.

| Scenario | cat | Tool | Command |
|---|---:|---:|---:|
| Original 16 tasks, no skill reads (147 requests) | 714,328 | 721,825 | 714,328 |
| Same tasks excluding simulated cache reads | 107,352 | 110,497 | 107,352 |
| One skill | 1,152 | 1,258 | 1,110 |
| Two skills in one call | 1,243 | 1,328 | 1,175 |
| Three reads of one skill | 2,425 | 2,488 | 2,257 |

`compare.cjs` counts `o200k_base` tokens in JSON `{instructions, tools, input}` and generated response items. The runner normalizes temporary paths and generated output filenames before counting. The simulation credits identical prefixes of consecutive inputs within a run from 1,024 tokens in blocks of 128. The tool adds 51 tokens to the first request. The command saves 278 tokens across the three skill scenarios (5.77% versus `cat`). Calls are scripted. These counts do not measure model choices, live cache hits or provider billing.
