<!--
Copyright 2026 Daniil Antoshin
SPDX-License-Identifier: Apache-2.0
-->

# How Toki saves tokens

A test log can cost input tokens more than once. If the model reads the log,
edits a file and runs the test again, each follow-up request can include the
first log. Shortening that log saves space on every request that carries it.

## What the model sees

By default, the model gets one tool: Bash. It can search a directory and
filter the matches in one command. With [MCP](guide.md#plugins-and-mcp), Toki
adds two tools for discovery and execution. The model asks for the schemas
it needs instead of receiving every server's tool catalog up front.

Suppose the model runs `go test ./...`, reads `parser.go`, edits it and
checks the result. Here's what can change between requests:

- **Test output.** Toki can summarize a successful run, counting packages
  without tests separately. It skips this summary if the command fails,
  the output is incomplete or a line doesn't match the expected format.
- **Same file, one edit.** On a second `cat parser.go`, Toki can send a line
  diff if the new file is at least 1 KiB and the diff is at most half its
  size. Both reads must be complete, unfiltered text. After three consecutive
  diffs, the next changed read appears in full.
- **Same command, same result.** Toki still runs the command. If the successful
  output is identical and at least 1 KiB, Toki shortens the later copy.

Need the exact text? Ask Toki to run `cat parser.go # raw`. The trailing
comment disables folding for that command. [Output limits](guide.md#local-data-and-limits)
still apply.

## When a chat gets long

Use `/context` to find the largest entries. If you still need the recent
work but not the old logs, `/archive` removes eligible tool data from the
next request locally. For a summary instead, try `/compact keep the failing
test name and reproduction steps`. This uses a model request and can miss
details. Both operations preserve the local journal. Use `/context restore`
to [undo the checkpoint](guide.md#context-checkpoints).

Changing the start of a conversation can break prompt cache reuse. If the
chat still fits, check `/cache` before compacting it just to save money.

## Check the numbers

| Command | What it measures |
| --- | --- |
| `/status savings` | Bytes of captured tool text before filtering and in the current context, plus how often a hint was ignored. This is not a token count. |
| `/context turns` | Usage by reply. Press Enter to inspect individual requests when available. |
| `/cache` | How much input the provider reported reading from its prompt cache. Missing data does not mean zero hits. |

For example, if a request has 10,000 input tokens, 8,000 cache reads and
500 output tokens, the total is **10,500 tokens**. Excluding cache reads,
it's **2,500**. The cached tokens still occupy context space and may still
cost money.

The [scripted comparison](benchmarks.md#results) reports both figures using
estimated tokens and simulated cache reads. For a real session, see the
[provider usage example](guide.md#cache-example).
