# Tasks: Blind Hunter Isolation Bundle

- [x] Author OpenSpec proposal, design, tasks, and `specs/blind-review/spec.md` with GIVEN/WHEN/THEN scenarios.
- [x] Implement `BlindReviewInput`, `BlindReviewBundle`, and `BuildBlindReviewBundle` in `internal/contracts/blind_review_bundle.go`.
- [x] Add unit tests in `internal/contracts/blind_review_bundle_test.go` covering isolation, stripping audit, validation errors, and deterministic `BundleSHA256`.
- [x] Run `go test -race ./internal/contracts/...`, `go run ./cmd/ctx agent spec validate`, and `go run ./cmd/ctx agent arch check --dir .`.
