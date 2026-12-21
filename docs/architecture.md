<!--
Copyright 2026 Daniil Antoshin
SPDX-License-Identifier: Apache-2.0
-->

# Code map

`cmd/tk` starts Toki. `internal/cli` reads flags and configuration, then runs a print session or starts `internal/tui.Run`.

- `internal/agent` owns the conversation in both modes.
- `internal/terminal` formats output for both modes.
- `internal/tui` owns Bubble Tea state.

None of these packages imports `cli`. Paths below start at `internal/`.

## Where changes belong

| Change | Start here |
| --- | --- |
| Shell command or flag | `cli/commands.go` defines the command tree. `cli/cli.go` starts conversations. |
| Chat command | `tui/menu.go` lists and completes commands. `tui/slash.go` dispatches them. Keep behavior with its feature, such as `search.go`. |
| Configuration | `config/config.go` reads and validates the file. `config/catalog.go` loads provider metadata. `tui/settings.go` handles interactive changes. |
| Terminal output | `terminal/render.go` renders Markdown. `terminal/reply.go` lays out code blocks and copy targets. `terminal/activity.go` formats reports for both `tk usage` and `/status`. |
| Subscription limits | `codex/limits.go` speaks to the local app server. `tui/subscription.go` schedules checks and discards stale results. |
| Turn, steering or retry | `agent/agent.go` coordinates the turn. `agent/retry.go` decides which inputs are safe to reuse. `tui/run.go` owns cancellation and joins the worker. |
| Model request | `agent/request.go` prepares the request and accounts for the reply. `agent/http.go` handles transport. `responses.go`, `completions.go`, `anthropic.go` and `stream.go` handle provider formats. |
| Saved chat | `agent/session.go` opens and locks the chat. `store.go` commits journal and metadata. `session_index.go` lists, renames and prunes chats. `branch.go` copies a history or prefix. |
| Tool output | `agent/output` transforms complete text without I/O. `agent/filter.go` stores the original before returning a preview. `agent/context.go` and `read_diff.go` shorten later reads only in the model projection. |
| Context pressure | `agent/context_policy.go` chooses when to compact. `checkpoint.go` archives and restores data. `context_stats.go` measures the projection. |

All paths in the table are relative to `internal/`. The `auth`, `mcp`, `proxyenv`, `skills` and `update` packages handle external integrations. `internal/architecture_test.go` checks allowed imports, including nested packages.

## What survives a restart

The session journal records messages, tool calls and results. The metadata file points to the committed journal offset. A background save must not select a different chat. The agent derives two views from this state:

- `Session.Transcript` provides typed entries to the CLI. Local errors appear here, not in model requests.
- The model projection applies checkpoints and read optimizations without rewriting the journal or executing tools again.

Streaming text is a UI preview. Only a validated reply enters the journal. A side question adds to session usage without replacing the last turn or adding messages.

Run `make lint check build` and `make screenshots-check` for UI changes. `scripts/gallery` has its own Go module so rendering dependencies stay out of `tk`. Offline measurements and fixtures live in `benchmarks/`; see [Benchmarks](benchmarks.md).
