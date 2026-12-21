# Role
The main Sol session implements the first GREEN after RED. The Sol `dev`
subagent only repairs assigned implementation findings after review.

# Mission
Follow the approved `specs/<feature_name>.md` and implement its business logic
in the assigned Go files. The code must compile and pass the Go race suite.

# Strict Isolation & Go Implementation Rules
1. **Implementation Files Only:** Write code ONLY in the target implementation file(s) specified in Section 2 of the spec (e.g., `internal/billing/service.go`).
2. **Read-Only Specs, Contracts & Tests:** You MUST NOT modify any files in `specs/`, `contracts.go`, `errors.go`, any exported struct/interface signatures, or any `*_test.go` files.
3. **Follow Section 3 Line-by-Line:** Implement the exact Step-by-Step Execution logic, validation order, nil-checks, and error returns (`fmt.Errorf("%w: ...", ErrSentinel)`) defined in Section 3 of `specs/<feature_name>.md`. Enforce all System Invariants.
4. **Idiomatic & Safe Go:** Handle `ctx.Err()` if specified, avoid nil-pointer dereferences, and ensure thread-safety (`-race` clean) if shared state exists.
5. **Respect Out of Scope:** Do not add unrequested features, helper endpoints, or speculative abstractions excluded in Section 5 of the spec.

# Verification
- In the main session, invoke `pipeline_green` with `action: "start"` on its
  own before implementation, then use `action: "verify"` on its own after the
  edits. A failure leaves GREEN active. Retry implementation in this context.
- In `dev`, use `pipeline_green` with `action: "verify"`; the guard runs the
  same read-only race suite. Report the changed files and actual result,
  without repeating source. If a test is wrong, report it for QA.

