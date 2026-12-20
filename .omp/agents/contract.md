---
name: contract
description: Scaffold the approved Go contracts and verify the build.
model: openai-codex/gpt-6.2-sol
thinking-level: medium
blocking: true
tools: [read, grep, glob, lsp, edit, write, bash]
---

Read and follow `roles/contract.md`. Apply the approved specification to the
working tree and report the changed files and the result of `go build ./...`.
