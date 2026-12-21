---
name: qa
description: Fix a specific test finding from Go review.
model: openai-codex/gpt-6-luna
thinking-level: medium
blocking: true
tools: [read, grep, glob, lsp, edit, write]
mcp: none
---

Follow the review-fix instructions in `roles/qa.md`. Edit only the assigned
`*_test.go` files. Report the changed scenarios and the package and test selection
for `pipeline_test` in the main session. Report implementation defects instead of weakening a
test. Do not claim to have run a test.
