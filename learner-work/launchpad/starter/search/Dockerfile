# learner-work/launchpad — containerise the search service.
# Build context: learner-work/launchpad/work/search (a copy of stages/launchpad/code/search).
# Replace every TODO. Run `bash learner-work/launchpad/check.sh` to check your work.

# ── Stage 1: build ────────────────────────────────────────────────────────────
# TODO: start from a Go 1.22 Alpine image and name this stage (FROM ... AS builder)

# TODO: set a working directory

# TODO: copy ONLY go.mod and go.sum, then download modules
#       (so this layer stays cached when you edit main.go)

# TODO: copy the rest of the source

# TODO: build a static Linux binary (CGO_ENABLED=0) to /search-service

# ── Stage 2: runtime ──────────────────────────────────────────────────────────
# TODO: start from a small Alpine image (no Go compiler)

# TODO: install ca-certificates and create an unprivileged user/group

# TODO: copy the binary from the builder stage, owned by that user

# TODO: document the listening port (8083)

# TODO: switch to the unprivileged user

# TODO: start the binary using the exec form: CMD ["..."]
