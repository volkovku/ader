# Protect Go tests during OMP implementation

## Scope

Specs, contracts, RED tests, and first GREEN stay in the main OMP session.
GREEN and the `dev` review-fix role cannot change tests. This changes the OMP
workflow, not the book reader.

## Rules

1. After RED, run `pipeline_green` with `action: "start"` before touching the
   implementation. GREEN is recorded for the session and restored on resume.
   Ordinary main-session work outside GREEN is unaffected.
2. During GREEN and in `dev`, `edit` and `write` can target only ordinary
   implementation `.go` files inside the checkout. The guard checks every
   target, including in multi-file edits. Tests, `testdata`, filesystem links,
   unresolved destinations, and paths outside the checkout are rejected.
   `qa` can edit and write only `*_test.go` files outside `testdata`; the
   `reviewer` can only inspect. Arbitrary execution tools are blocked for all
   protected stages.
3. In the main session, `pipeline_green` with `action: "verify"` runs the
   Go race suite against a read-only checkout. Only a successful run ends
   GREEN. Failure or cancellation leaves it active. An operator may run
   `/pipeline-abort-green` while idle to abandon the phase without a pass.
4. `dev` also uses `pipeline_green` with `action: "verify"` to run the race
   suite. Both race checks run fresh in Bubblewrap without network access, with
   a writable temporary directory and disposable build cache. Missing
   prerequisites fail the check rather than running it outside the sandbox.
5. The main session uses `pipeline_test` for RED or focused checks outside
   GREEN. After each `qa` review-fix handoff, including retries, the main
   session immediately checks the named package and tests using `package`
   and `run`. A failure or compilation error must be resolved and the
   focused check rerun before starting the next protected race gate or review.
   Both test tools show failed tests and build or runtime diagnostics, omit
   passing and skipped tests, and preserve the Go test exit status.

## Acceptance cases

| Case | Expected result |
| --- | --- |
| Main session enters GREEN and edits implementation | The Go edit is allowed. A test or fixture edit, including a mixed edit, is blocked. |
| Resume GREEN or retry after a failed race run | The same restrictions still apply. |
| Race run succeeds | GREEN ends and reports success. |
| `dev` requests protected verification or arbitrary shell access | Only protected verification runs, through the read-only sandbox. |
| `qa` writes a test or implementation, or `reviewer` attempts a write | Only the QA test write is allowed. |
| `qa` returns a test repair | The main session runs the named package and tests immediately; a failure blocks the next race gate and review until the focused check passes. |
| Tests pass, fail, or cannot compile | Success returns one status line. Test and build failures retain their diagnostics and error status. |
