# AGENTS.md

Guidance for AI coding agents working on this repository.

## Application & Domain
* **Purpose:** A TUI (Terminal User Interface) application for reading books in `fb2`, `epub`, and `txt` formats.
* **UI Framework:** Use [`gocui`](https://github.com/jroimartin/gocui) to build the TUI.
* **Language:** All documentation, specs, comments, and identifiers must be written in English.

## Code Navigation & Tooling
* Prefer using `golsp mcp` for symbol lookup, definitions, references, and diagnostics.
* If `golsp mcp` is unavailable, fall back to `rg` (ripgrep).

## Repository Layout & Roles
* `specs/README.md` — Master index of all application specifications.
* `specs/<feature_name>.md` — Formal feature specifications (Single Source of Truth).
* `roles/analyst.md` — Principal Go Systems Analyst in the interactive OMP session.
* `roles/contract.md` — Contract scaffolding in the main session.
* `roles/qa.md` — RED in the main session and test-only review fixes in `qa`.
* `roles/dev.md` — Protected GREEN in the main session and implementation review fixes in `dev`.
* `roles/reviewer.md` — Independent Go Code Reviewer.

## Choose the Workflow

Use [Fast mode](#fast-mode) by default when the expected behavior is clear and
the change is local to an existing capability, including its direct callers
and tests. Examples: documentation, an internal refactor, a localized bug fix,
or moving an existing UI control without changing its underlying behavior.

Use the [full pipeline](#code-flow-tdd-with-independent-review) if the user
requests it or the change introduces a new feature across subsystems, changes a
public contract, format or parser, changes persistent data or its meaning,
changes an access-control boundary, or introduces a new asynchronous lifecycle.
If a Fast task grows beyond its eligibility, switch to the full pipeline before
making the broader change.

## Fast Mode

1. State the expected outcome, relevant edge cases, and what stays unchanged
   in a short acceptance checklist. Use the existing specs and conventions;
   ask only about material choices they do not resolve. An unambiguous user
   request is enough to start. Update the relevant existing spec when its
   documented behavior changes; do not create a new spec just to record the
   checklist.
2. The main session is the single implementer and may update the relevant
   implementation and tests. Do not invoke separate `qa` or `dev` stages.
   Reuse existing code and fixtures. Add a focused regression test when
   needed; prefer unit tests for logic and use an existing PTY harness for
   behavior that depends on real terminal input or rendering. This mode does not
   change any named agent's permissions or disable an active GREEN guard.
3. Verify after the last edit. For a Go refactor, use the project's static
   check or compilation. For a behavior change, run the focused tests that
   cover the change, its affected callers, and requested edge cases. Verify
   changed TUI interactions in a PTY; use `-race` for changes that affect
   concurrent behavior. Run the full suite only when no narrower check covers
   the change or the user requests it. For documentation-only changes, check
   the affected guidance and references, not the Go suite.
4. Require one independent read-only review if the change affects keyboard
   routing, focus, or interaction with existing asynchronous work. Give the
   reviewer the acceptance checklist, relevant existing specs, and affected
   files; the checklist replaces the new feature spec for this review. Resolve
   blocking findings and rerun the affected checks before delivery. Report the
   checks that ran and their results.

## Run the Full Pipeline in OMP

Run `omp` from the repository root. Connect with `omp login openai-codex` and
verify that `gpt-6.2-sol` and `gpt-6-luna` appear in `omp models openai-codex`.
The main session uses Sol medium. `.omp/agents/` defines the three post-GREEN
roles: `reviewer` is Sol high, `dev` is Sol medium, and `qa` is Luna medium.
If the assigned model or quota is unavailable, stop that stage and report the
error instead of switching providers or treating the gate as passed.

The initial spec, contracts, RED, and GREEN stay in one main session. Only
review and its fixes cross into new subagent contexts. The guarded race suite
requires Linux, Bubblewrap, and Go dependencies cached by the earlier stages.
The exact protection rules are in `specs/omp-dev-test-protection.md`.

## Code Flow: TDD With Independent Review

Follow these stages in order for Go changes assigned to the full pipeline.

1. **Specification.** Read `roles/analyst.md`. Resolve ambiguities with the
   user, present the scope, behavior and edge cases, and wait for explicit
   approval. Then write `specs/<feature_name>.md` and update `specs/README.md`.
2. **Contracts.** In the same session, follow `roles/contract.md`: materialize
   contracts and `panic("not implemented")` stubs, then run `go build ./...`.
3. **RED.** In the same session, use `roles/qa.md` to write the spec tests
   before adding behavior. Run `pipeline_test` with no arguments; tests must
   compile and the new behavior must fail for the expected reason, not a broken
   fixture.
4. **GREEN.** In the same session, finish any pending tool jobs and call
   `pipeline_green` with `action: "start"` on its own before any implementation
   edits. Follow `roles/dev.md`. Use `pipeline_green` with `action: "verify"`
   on its own to run the fresh, read-only Go race suite. Test tools report
   failures and diagnostics rather than listing passing tests.
   A failed or cancelled run keeps the guard active. Correct the implementation
   in this same context and retry up to three times. Do not edit specs, tests,
   fixtures, or contract signatures to force a pass. An operator can explicitly
   abandon GREEN with `/pipeline-abort-green`; this is not a pass.
5. **Independent review.** Start a **fresh** read-only `reviewer` through
   `task`. Supply the spec, current changes, and actual verification evidence.
   Never wake, resume, or pass the implementation conversation or previous
   verdict as context for a new review. A missing verdict does not count as
   approval.
6. **Review fixes.** Route `[Dev]` blockers to a fresh `dev`; route only
   `[QA]` test blockers to a fresh `qa`. Send only the spec, assigned files and
   findings. Do not let the reviewer fix its own findings.
   - After each `qa` handoff, including retries, run `pipeline_test` in the
     main session outside GREEN with the affected `package` and an anchored
     `run` pattern for the affected Go tests. Complete any `dev` fix those
     tests depend on before the `qa` handoff. If the check fails, route the
     diagnostic to the appropriate repair role and rerun the focused check.
     Do not start GREEN or a new review until the check passes.
   - Run the focused checks for `dev` fixes with `pipeline_test` unless the
     `qa` checks already exercised them. Once all focused checks pass, repeat
     the race gate (`pipeline_green` start then verify). Launch a new reviewer
     for the updated changes. Stop after two review iterations without
     approval and report the unresolved findings.

### Full-pipeline write policy

| Stage | Allowed changes |
| --- | --- |
| Specification | Approved specification and index |
| Contracts | Go contracts and implementation stubs |
| RED | `*_test.go` only |
| GREEN and `dev` repairs | Implementation `.go` only, with contract signatures unchanged |
| `qa` repairs | Assigned `*_test.go` only |
| Review | None |

## Final Verification (Full Pipeline)
Before finishing a Go change in the full pipeline, run `gofmt -l .` and
`go vet ./...`. Verify a successful `pipeline_green` race run covers the
current checkout; repeat the gate if the files have changed since that run.

