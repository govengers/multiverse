# TODO

- `nearest` in `internal/brain/embed.go` does not check which model an index was built with: after a model switch, `similar`/`explore` compare new-model queries against old vectors until `reindex` finishes. It should refuse (or rebuild) an index whose model differs from the configured one. Found 17.12.2026 while planning the embedder server (plan on branch `plan/embed-server`).
- An embeddings override (`~/.config/multi/config.yaml`, per-brain local block) cannot clear a field such as `api_key_env`, so a key named in the brain's `brain.yaml` is always sent to whatever endpoint the override points at. Allow an explicit empty value to clear it.
