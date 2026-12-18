---
name: contract
description: Scaffold the approved Go contracts and verify the build.
model: deepseek/deepseek-flash
thinking-level: high
blocking: true
tools: [read, grep, glob, edit, write, bash]
---

Read and follow `roles/contract.md`. Apply the approved specification to the
working tree and report the changed files and the result of `go build ./...`.
