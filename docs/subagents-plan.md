<!-- Copyright 2026 Daniil Antoshin | SPDX-License-Identifier: Apache-2.0 -->

# Subagents: implementation plan

This is a plan, not a list of available features. Each stage must pass local
fixtures, race tests, vet, lint and a build. Check screenshots after UI changes.
Use an isolated HOME. Do not contact a model or publish the changes.

## 1. Skill discovery

- Resolve trusted skills once per load. Keep existing precedence, qualified
  aliases and exclusions. Give Bash a private `$TOKI_SKILLS` directory.
  Keep previous generations until all commands stop. Never inherit a stale path.
- Default `skills.discovery` to `compact`. Use `summary` or shorten `description`
  locally. Support `names` and the previous `full` format. Keep `/skills`,
  explicit selections and AGENTS.md independent of this setting.
- Connect CLI, chat, reload, new sessions, resume and handoff. Expose the mode
  in `/settings`. Measure the same catalog in all three modes.
- Test conflicts, links outside the project, environment policy, isolation,
  reload during Bash, cleanup, malformed metadata and saved preferences.

## 2. Synchronous delegation

- Agree on result, time and spending limits first. Validate `agents.enabled`,
  `context: compact`, `max_parallel: 3`, `max_per_turn: 6` and light/medium/heavy
  model and reasoning overrides. Missing values inherit from the parent.
  Reject incompatible reasoning. Require separate consent for each different
  connection, including paid APIs. Recap consent does not apply.
- Add one `agent` schema to all adapters. Require `task`. Accept optional
  `complexity`; expose `background` and `fork` only when implemented and enabled.
  Reject unknown fields. Omit the tool when disabled. Children cannot delegate
  or start background tasks. Do not add roles, prompts or management verbs.
- Preflight the entire completed batch before any side effect. Run adjacent
  agent calls concurrently under a session semaphore. Treat other calls as
  barriers. Return results by original position and ID. Cancel and join all
  synchronous children on turn cancellation. Count calls across model rounds.
- Start a normal Agent per child in the same working directory. Share immutable
  settings, capabilities and skill links, not conversation, MCP connections,
  writers, counters or cancellation. Parent coordinates file conflicts.
  `fresh` includes instructions and task. `compact` adds an existing current
  recap only. Never request one. Return only the bounded final result.
- Allocate durable IDs under `agents/aN/` in the parent session. Use normal
  session files and outputs without indexing or selecting children. Only the
  parent writes its journal. Record child usage, including incomplete answers.
- Verify with local API fixtures: tool omission, malformed batches, reverse
  completion, Bash barriers, cancellation, quotas, credentials, nested calls,
  MCP isolation, concurrent writes, `/resume` and `latest`.

## 3. Background work and UI

- Gate `agents.background` separately. Return an ID immediately. Wait only for
  synchronous calls. Give background work session lifetime. Evaluate Ctrl+B
  as a change of ownership without restarting the child.
- Reuse task event boundaries. Persist completion with a stable child ID and
  consume it once in the parent journal. Test idle and busy delivery, partial
  writes and cancellation races. Never poll the model. Stop and join all
  children before session switch, lock release or skill cleanup.
- Keep child agents in `/agents` and background commands in `/jobs`. Enter opens a read-only
  transcript, Ctrl+S stops work, Esc returns. Use purple Agent rows, task prefix,
  elapsed time and status. Ctrl+O cycles through model, complexity, calls and
  usage, then task details. `/settings` controls policies, limits and routes.
- `/model`: Ctrl+A edits L/M/H assignments. Space toggles, arrows set reasoning,
  Ctrl+S persists atomically, Esc discards. Preserve active/default/recap marks.
  Test mixed batches, close/switch races, keyboard navigation and snapshots.

## 4. Fork, recovery and accounting

- `fork: true` snapshots the model projection before the delegation batch,
  never raw journal data or dangling calls. Check connection consent, provider
  compatibility, context headroom and `max_fork_tokens` (proposed 32000).
  Reject unsafe forks explicitly. Preserve compatible prefixes without assuming
  cache hits. Test all adapters, images, filtered outputs and compacted history.
- On resume expose saved child transcripts, mark unfinished work interrupted,
  reconcile undelivered results by ID and never replay commands. Test repeated
  recovery, truncated writes, missing child files and concurrent sessions.
- `/status` separates parent context from child usage. Aggregate cost per
  model and rate tier. Show total tokens and tokens excluding cache reads.
  Count cached input once. Preserve unknown usage and prices. Compare fixture
  counters with the parent and child journals after two restarts.
