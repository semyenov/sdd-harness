# Tasks: Fix-Guided Verification Filter

- [x] Author OpenSpec proposal, design, tasks, and `specs/review-verification/spec.md` with GIVEN/WHEN/THEN scenarios.
- [x] Implement `ReviewFinding`, `VerificationFilterReport`, and `ApplyFixGuidedVerificationFilter` in `internal/contracts/review_verify_filter.go`.
- [x] Add unit tests in `internal/contracts/review_verify_filter_test.go` covering verified blocking findings, unverified downgrades, missing counterfactual tests, medium/low passthrough, and input immutability.
- [x] Run `go test -race ./internal/contracts/...`, `go run ./cmd/ctx agent spec validate`, and `go run ./cmd/ctx agent arch check --dir .`.
