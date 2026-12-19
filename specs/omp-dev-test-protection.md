# Protect Go tests during OMP implementation

## Scope

The OMP `dev` agent, including retries, must fix implementation code without changing the tests it runs. The Analyst and `qa` keep their existing permissions. This changes the OMP workflow, not the book reader.

## Rules

1. `dev` can read, search, and list tests. `edit` and `write` may target only ordinary `.go` files inside the checkout, excluding `*_test.go` and files under `testdata/`. The guard checks every source and destination before an edit, including in a multi-file call. It rejects unresolved targets, internal URLs, paths outside the checkout, and filesystem links for writes.
2. The only shell command `dev` may request is `go test -v -race ./...`. OMP replaces it with a fixed Bubblewrap invocation that runs fresh race tests with the checkout mounted read-only, without network access, and with a disposable build cache. Tests retain a writable temporary directory. Go and Bubblewrap must be available, and dependencies must already be cached by the earlier stages. A setup or test failure is reported as an error; no unprotected command runs.
3. Other mutation and execution tools, including MCP tools, are not available to `dev`. The guard checks the agent role, not the test result, so retries apply the same policy.

## Acceptance cases

| Case | Expected result |
| --- | --- |
| TC-01: `dev` reads a test and edits a regular implementation file | Both calls are allowed. |
| TC-02: `dev` writes a new test, edits an existing test, or targets `testdata/` | The call is rejected before any write. |
| TC-03: An edit mixes implementation and test targets, or tries to rename a file into a test | The entire edit is rejected. |
| TC-04: `dev` uses an alias through a link, an outside path, an internal URL, an arbitrary shell command, or another execution tool | The call is rejected. |
| TC-05: `dev` requests the race suite | The suite runs with the checkout read-only. Its actual exit status reaches the agent. If the sandbox is unavailable, the command fails without running outside it. |
| TC-06: `qa` edits a test; a fresh `dev` retry attempts the same edit | The QA call is allowed; the retry call is rejected. |
