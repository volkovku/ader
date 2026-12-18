---
name: dev
description: Implement the approved behavior and pass the Go race tests.
model: deepseek/deepseek-flash
thinking-level: high
blocking: true
tools: [read, grep, glob, edit, write, bash]
---

Read and follow `roles/dev.md`. Apply the implementation to the working tree
and report the changed files and the result of `go test -v -race ./...`.
