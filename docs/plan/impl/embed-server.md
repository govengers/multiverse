# embed-server: `embedder`, a local embedding server for multi

Task: `private/multiverse/embed-server` · branch `plan/embed-server` · planned 17.12.2026

## 1. Read this first: two premises of the order did not survive the spike

The order was written on two assumptions. Both were checked on the M5 Max on 17.12.2026 and both are wrong. The plan below is built on what was measured.

1. **"Ollama cannot run voyage-4-nano, Go cannot run it natively" is outdated.** llama.cpp supports the model since 19.10.2026 (issue #30605, fix #30607: bidirectional attention plus the 1024 to 2048 projection as `dense_2`), from build b11729. MongoDB publishes official GGUF files (`MongoDB/voyage-4-nano-GGUF`, F16 699 MB, Q8_0 374 MB). The installed Ollama 0.40.16 and the installed llama.cpp b13368 both load them. Verified here, numbers in section 2.
2. **The benchmark figure 0.962 MRR@10 for voyage-4-nano is inflated.** `~/.riker/out/embed-bench/emb/voyage-4-nano.docs.npy` holds 710 NaN rows out of 3000 (sentence-transformers in fp16 on MPS overflows; fp32 has none). In `bench.py` a NaN target compares as "nothing ranks higher", so it counts as rank 1: 64 of the 300 generated-query targets and 142 of the 600 summary targets scored for free, and NaN documents never competed as distractors. Clean numbers: **0.940 EN / 0.945 DE, R@1 0.903 / 0.910.** Against the current `qwen3-embedding:4b` (0.927 / 0.929) that is +0.015 pooled over 600 queries, paired bootstrap 95 % interval +0.0003 to +0.030. The quality edge is small; the real gains are speed (33 docs/s against 3.4) and memory (1.0 GB against 3.7 to 8.8 GB). No other model file in `emb/` contains NaN.

Consequences:

- The runtime is **llama.cpp's `llama-server` as a supervised child process**, not a Python worker. Section 3.
- **DeepThought could switch to voyage-4-nano today through Ollama with zero new code.** Whether `embedder` is still worth building is MaPa's call, open question 1 in section 16. The plan stands either way.

## 2. Spike evidence

All runs on the M5 Max, 17.12.2026, same corpus and queries as the benchmark (3000 notes, 300 EN + 300 DE generated queries), documents cut at 2048 tokens like the reference, NFC-normalised, prompts prepended client-side. Scripts, result files and the clean reference vectors: `~/.riker/out/embed-server/spike/` (`spike.py`, `st_ref.py`, `paired.py`, `parity.py`, one JSON per run, `st-fp32-b8.docs.npy`). Nothing in the benchmark directory was modified.

| run | EN MRR@10 | DE MRR@10 | docs/s | memory | load | 1 - cos against ST fp32 |
|---|---|---|---|---|---|---|
| benchmark reference (ST fp16 MPS, 710 NaN rows) | 0.962 (invalid) | 0.962 (invalid) | 44 | 9.0 GiB MPS | 2.0 s | n/a |
| ST fp32 MPS, clean (the true reference) | 0.9403 | 0.9453 | 35.5 to 38.4 | 3.0 GiB MPS | 0.4 to 1.2 s plus Python start | 0 |
| `llama-server` b13368, F16 GGUF | 0.9403 | 0.9470 | 30.5 to 34.7 | 2.4 GB RSS (8 slots) | 0.6 s | mean 1.1e-5, max 4.9e-5 |
| `llama-server` b13368, Q8_0 GGUF | 0.9405 | 0.9454 | 30.0 to 39.4 | 1.0 GB footprint (2 slots x 8192) | 0.4 to 0.7 s | mean 4.5e-4, max 1.1e-3 |
| Ollama 0.40.16 (isolated instance), Q8_0 GGUF, `num_ctx` 8192 | 0.9405 | 0.9454 | 32.3 to 33.7 | 1.3 GB | n/a | mean 4.5e-4, max 1.1e-3 |
| `qwen3-embedding:4b` in Ollama (today) | 0.9271 | 0.9291 | 3.4 | 3.7 to 8.8 GB | n/a | n/a |

Further checks:

- Queries embedded by llama.cpp F16 scored against the old reference documents reproduce the benchmark's 0.9615 / 0.9619 to the fourth digit. The NaN artefact is the whole difference.
- ST fp16 reproduces the NaN rows (71 of the first 300 documents); fp32 runs at the same speed without them.
- Throughput does not depend on the slot count (1 slot 29.7, 4 slots 34.9, 16 slots 35.7 docs/s): the GPU is the limit.
- `llama-server` listens on a UNIX socket (`--host <path>`), answers `/health`, `/v1/embeddings`, `/tokenize`. SIGTERM to exit: 0.07 s, memory gone with the process. Its socket file stays behind after the exit.
- An input above the batch size is refused with HTTP 500 `input (N tokens) is too large to process`. The server in front has to truncate.
- NFD against NFC text of the same German sentence: cosine 0.76. The original tokenizer normalises to NFC, llama.cpp does not. The server in front has to normalise.
- `dimensions` is ignored by `llama-server` (returns 2048). `encoding_format: base64` works.
- The release tarball `llama-b13368-bin-macos-arm64.tar.gz` (17.6 MB, 44 MB unpacked, ad-hoc signed) runs after a plain download and unpack.
- Other candidates through the same runtime, Q8_0 community GGUF files against their own reference vectors:

| model | GGUF | EN / DE here | EN / DE reference (ST) | docs/s | footprint | note |
|---|---|---|---|---|---|---|
| harrier-oss-v1-0.6b | `mradermacher/harrier-oss-v1-0.6b-GGUF` Q8_0 | 0.931 / 0.922 | 0.932 / 0.927 | 20.7 | 2.1 GB | parity, cosine mean 0.9999 |
| Nemotron-3-Embed-1B | `nanoandrew4/Nemotron-3-Embed-1B-GGUF` Q8_0 | 0.945 / 0.946 | 0.950 / 0.956 | 12.7 | 1.4 GB | needs `--pooling mean` (no pooling in the file); cosine mean 0.9988, MRR 0.005 to 0.010 lower, inside the noise of about 0.012 |
| Nemotron-3-Embed-8B | only community Q-quants, 8.5 GB | not run | 0.967 / 0.966 | 2.5 (ST) | n/a | not verified, not in the first registry |

## 3. Runtime decision

| | A: Python worker (sentence-transformers on MPS, env through uv) | B: `llama-server` child (recommended) | C: Ollama only, no build |
|---|---|---|---|
| quality against the clean reference | identical by construction, **only in fp32**; fp16 silently writes NaN vectors | F16 identical (max 1 - cos 4.9e-5), Q8_0 same MRR | same as B |
| speed | 35 to 38 docs/s | 30 to 39 docs/s | 32 to 34 docs/s |
| footprint loaded | 3.0 GiB | 1.0 GB | 1.3 GB |
| cold load | Python start plus import (seconds) plus 1 s | 0.5 s | similar to B |
| first-use download | uv, managed Python, about 830 MB of wheels, 693 MB weights | 17.6 MB runtime, 374 MB model | 374 MB model |
| code executed from the model repo | yes (`trust_remote_code`) | no | no |
| worker protocol | to be designed and maintained | `llama-server`'s own HTTP API | n/a |
| Linux | CUDA or CPU torch, a second dependency set | same code, upstream builds for x64 and arm64 | n/a |
| model coverage | every sentence-transformers model, Nemotron-8B included | models with a verified GGUF | Ollama library plus GGUF pulls |
| tray, 1 h and keep toggle, manual load and unload | built | built | not available; idle unload only through the global `OLLAMA_KEEP_ALIVE` |
| effort | largest | medium | none |

**Decision: B.** Equal quality is verified against the sentence-transformers reference on the benchmark, the runtime is 17.6 MB instead of a Python environment, the unload is a process kill that returns all memory in 0.07 s, and the child already speaks HTTP, so there is no private protocol.

Cost of not taking A: models without a trustworthy GGUF cannot be served. Today that is Nemotron-3-Embed-8B, and Nemotron-3-Embed-1B runs with a community file that is 0.005 to 0.010 MRR under its reference. Cost of not taking C: about one implementer run of this plan and two pins to maintain (llama.cpp build, GGUF revisions).

Rejected without a spike: llama.cpp linked into the Go process (cgo or purego bindings). It would put cgo into the Linux build and make "unload" depend on allocator behaviour instead of a process exit. ONNX Runtime and CoreML from Go: community exports only, a tokenizer to port, no advantage over B.

## 4. Goal, scope, non-goals

**Goal.** A new binary `embedder` in this repo: an OpenAI-compatible `/v1/embeddings` server that downloads its runtime and the selected model on first use, loads the model on demand, unloads it after one hour without requests, shows and controls that from a macOS tray icon, and installs itself into autostart.

In scope:

- `cmd/embedder` and `internal/embedder/...` (section 6).
- Model registry with three verified models: `voyage-4-nano` (default), `harrier-oss-v1-0.6b`, `nemotron-3-embed-1b`.
- Lifecycle: on-demand load, idle unload, keep-loaded mode, manual load, unload, reload, model switch, persisted across restarts.
- macOS tray (Wails v3 `application.SystemTray`, the vibemon approach), headless on Linux and in cgo-free builds.
- `embedder install` and `uninstall`: LaunchAgent on macOS, systemd user unit on Linux.
- Docs: README section with an LLM runbook, `llms.txt` section.
- Build and release split for the cgo darwin build.
- Tests on every layer, an end-to-end suite with a fake `llama-server`.

Non-goals:

- Switching DeepThought. Section 15 gives the config; applying it and the reindex are MaPa's separate step.
- **Any change to `multi`'s code.** multi keeps its contract and its prefix settings (section 10).
- **Listening beyond loopback, and with it authentication.** Both listeners accept loopback addresses only. A remote consumer uses an SSH tunnel.
- Windows, Intel Macs (upstream ships no macOS x64 build), CUDA or Vulkan runtime downloads. A user with a GPU build points `EMBEDDER_LLAMA_SERVER_PATH` at it.
- More than one model loaded at a time, user-defined models, reranking, chat.
- A Python or sentence-transformers runtime. Nemotron-3-Embed-8B (no verified GGUF).
- Releasing `ingester` through goreleaser (it is not released today; spotted, not touched).
- A CI workflow for pull requests (the repo has none; spotted, not touched).

## 5. Architecture

```mermaid
flowchart LR
    multi["multi reindex, similar, explore"] -->|"POST /v1/embeddings"| api
    other["any OpenAI-compatible client"] -->|"POST /v1/embeddings"| api
    cli["embedder status, load, unload, mode, use"] -->|"/api routes"| api
    subgraph embedderProcess["embedder serve, one process per EMBEDDER_HOME"]
        api["server and controllers, Gin on 127.0.0.1:7171"]
        emb["EmbeddingService: NFC, prompts, truncation, dimensions, vector checks"]
        sup["Supervisor: lifecycle loop, idle timer, leases"]
        tray["tray: status icon and menu, darwin with cgo"]
        prefs["PreferenceRepository: preferences.json"]
        art["artifact.Store: download, sha256, unpack, verify"]
        lsc["llamaserver.Launcher and Worker"]
        metrics["metrics server on 127.0.0.1:7172"]
        api --> emb
        api --> sup
        emb --> sup
        tray --> sup
        sup --> prefs
        sup --> art
        sup --> lsc
    end
    lsc -->|"HTTP over a UNIX socket"| child["llama-server child process, Metal or CPU"]
    art -->|"HTTPS, pinned revision and sha256"| hf["huggingface.co GGUF files"]
    art -->|"HTTPS, pinned build and sha256"| gh["github.com ggml-org llama.cpp release"]
    art --> home["EMBEDDER_HOME: models, runtime, run"]
    child --> home
```

One process owns everything; the tray lives in it and talks to the Supervisor in memory. The only other process is the `llama-server` child, which exists exactly while a model is loaded. Unload means stopping the child.

Cold request, the path that matters:

```mermaid
sequenceDiagram
    participant C as multi
    participant A as OpenAIController
    participant E as EmbeddingService
    participant S as Supervisor
    participant L as llama-server
    C->>A: POST /v1/embeddings, model voyage-4-nano
    A->>E: Embed
    E->>S: Acquire voyage-4-nano
    Note over S: state unloaded, files present and verified
    S->>L: start child, poll /health, warm up
    L-->>S: healthy
    S-->>E: lease of generation 1
    E->>L: count tokens only for inputs longer than the byte bound
    E->>L: POST /v1/embeddings
    L-->>E: vectors, checked for count, size and finite values
    E->>S: release lease, idle deadline now plus 1 h
    E-->>A: result
    A-->>C: 200, OpenAI embedding list
```

## 6. Files

```text
cmd/embedder/main.go                                          new  CLI tree, Configuration, bootstrap, shutdown order
internal/embedder/model/model.go                              new  Model, Artifact, Runtime, RuntimeInstall, Mode, State, Status, Preferences, InputType, EmbeddingRequest, EmbeddingResult, CheckVectors
internal/embedder/model/errors.go                             new  ErrUnknownModel, ErrInvalidRequest, ErrLoadFailed, ErrWorkerFailed, ErrInvalidVectors, ErrPreferencesNotSaved, ErrOverloaded, ErrShuttingDown, PublicError
internal/embedder/registry/registry.go                        new  Registry type and lookups
internal/embedder/registry/table.go                           new  build tag: !e2e; the three models and the runtime pin
internal/embedder/registry/table_e2e.go                       new  build tag: e2e; fixture models for the end-to-end suite
internal/embedder/registry/registry_test.go                   new
internal/embedder/repository/preference_repository.go         new  preferences.json, atomic write
internal/embedder/repository/preference_repository_test.go    new
internal/embedder/client/artifact/store.go                    new  EnsureRuntime, EnsureModel, IsModelPresent
internal/embedder/client/artifact/download.go                 new  resumable download, sha256, progress
internal/embedder/client/artifact/unpack.go                   new  root-confined tar.gz unpack, manifest
internal/embedder/client/artifact/store_test.go               new
internal/embedder/client/llamaserver/launcher.go              new  argument list, environment, start, health wait, warm-up, stale worker cleanup
internal/embedder/client/llamaserver/worker.go                new  Embed, CountTokens, Stop, Exited, ExitError
internal/embedder/client/llamaserver/llamaserver_test.go      new  against the fake server binary
internal/embedder/client/llamaserver/fakeserver/main.go       new  test double of llama-server (package main)
internal/embedder/service/supervisor.go                       new  lifecycle loop
internal/embedder/service/supervisor_test.go                  new
internal/embedder/service/embedding_service.go                new  request preparation and post-processing
internal/embedder/service/embedding_service_test.go           new
internal/embedder/controller/openai_controller.go             new  /v1/embeddings, /v1/models
internal/embedder/controller/control_controller.go            new  /api/status, /api/models, load, unload, reload, mode, model
internal/embedder/controller/controller_test.go               new
internal/embedder/server/server.go                            new  listeners, router, middleware order, admission, drain
internal/embedder/server/guard.go                             new  origin and host check
internal/embedder/server/homelock.go                          new  exclusive lock per EMBEDDER_HOME
internal/embedder/server/server_test.go                       new
internal/embedder/controlclient/client.go                     new  the CLI's client for /api
internal/embedder/controlclient/client_test.go                new
internal/embedder/autostart/autostart.go                      new  Install, Uninstall, unit rendering, escaping
internal/embedder/autostart/launchd_darwin.go                 new
internal/embedder/autostart/systemd_linux.go                  new
internal/embedder/autostart/unsupported.go                    new  other platforms
internal/embedder/autostart/autostart_test.go                 new  rendering only
internal/embedder/tray/menu.go                                new  Menu view model built from Status, platform neutral
internal/embedder/tray/menu_test.go                           new
internal/embedder/tray/tray_darwin.go                         new  build tag: darwin && cgo; Wails SystemTray, painter, exit path
internal/embedder/tray/icon_darwin.go                         new  build tag: darwin && cgo; three template glyphs drawn in code
internal/embedder/tray/tray_headless.go                       new  build tag: !(darwin && cgo)
test/e2e/embedder_test.go                                     new  build tag: e2e
.goreleaser.yaml                                              changed  embedder build for linux, archive ids, extra_files
.github/workflows/release.yml                                 changed  macOS job for the cgo build
.gitignore                                                    changed  /dist-extra/
justfile                                                      changed  build, install, check, e2e, embedder-smoke
go.mod, go.sum                                                changed
README.md                                                     changed  section "Embedder", runbook, layout, shadow index paragraph
llms.txt                                                      changed  section "Optional: local embedding server"
```

Layering follows govengers/standards for a service (controller, service, repository, client), nested under `internal/embedder` because the repo holds three binaries. `cmd/embedder` holds only `main.go`; it is the only place that reads configuration and builds components (CFG-006, ARC-006). Every component is built with `New...(options *...Options)` and returns an error (DES-001). Interfaces are declared by their consumer: `service` declares `Worker`, `WorkerLauncher`, `ArtifactStore`, `PreferenceStore` and `Clock`.

## 7. Contracts

### 7.1 Binary and commands

Binary name: `embedder` (the repo's pattern: `multi`, `ingester`). CLI built with `urfave/cli/v3` like the other two.

| command | does |
|---|---|
| `embedder serve` | runs the server in the foreground; with the tray on macOS when built with cgo and `EMBEDDER_TRAY` is true |
| `embedder status [--json]` | state, loaded model, selected model, mode, unload time, download progress, last error |
| `embedder models [--json]` | the registry: name, size, licence, dimensions, prompts, downloaded, selected |
| `embedder use <model>` | selects the model (persisted) and loads it, replacing a loaded one; prints download progress; exit code as for `load` |
| `embedder load` | loads the selected model; prints download progress; exits 0 when loaded, 1 with the reason when the load failed |
| `embedder unload` | stops the worker; returns when it is gone |
| `embedder reload` | unload, then load |
| `embedder mode auto\|keep` | idle unload after the timeout, or keep loaded (persisted) |
| `embedder install` | writes and starts the autostart unit |
| `embedder uninstall` | stops and removes it |

All commands except `serve`, `install` and `uninstall` are thin calls to the running server through `controlclient` and fail with `embedder is not running on <address>` when nothing answers. The control routes are synchronous on the server (section 7.9), so the command's exit code is the operation's outcome; `load`, `reload` and `use` poll `/api/status` every 500 ms from a second goroutine only to print download progress.

### 7.2 Configuration

Declared once in `main.go` with `github.com/govengers/config/v2`, bound into `Configuration`, printed at startup. Loaded with `config.LoadConfigWithOptions(values, &config.LoadConfigOptions{DisableDotEnv: true})` in every command: a `.env` in whatever directory the command runs in must never choose the executable this daemon starts. Every value has a default, so a bare `embedder serve` works. The tagged `v2.0.0` lacks `Duration` and `Enum`; pin `github.com/govengers/config/v2 v2.0.1-0.20261202124654-1daafa3dada2` (main of 02.12.2026) or a later tag that has them.

| variable | type, default | meaning |
|---|---|---|
| `EMBEDDER_LISTEN_ADDRESS` | String, `127.0.0.1:7171` | API listener |
| `EMBEDDER_METRICS_ADDRESS` | String, `127.0.0.1:7172` | `/metrics` listener |
| `EMBEDDER_HOME` | String, empty = `~/.embedder` | data root: `models/`, `runtime/`, `run/`, `preferences.json` |
| `EMBEDDER_IDLE_TIMEOUT` | Duration, `1h` | idle time before unload in mode `auto` |
| `EMBEDDER_LOAD_TIMEOUT` | Duration, `2m` | child start until the warm-up embedding returned, download excluded |
| `EMBEDDER_REQUEST_TIMEOUT` | Duration, `5m` | all work of one request on the worker, token counting and embedding together; also the longest a lease can live (multi's own client timeout is 5 minutes) |
| `EMBEDDER_SHUTDOWN_TIMEOUT` | Duration, `10s`, at most `20s` | time running requests get to finish on shutdown (section 7.11) |
| `EMBEDDER_LLAMA_SERVER_PATH` | String, empty | use this `llama-server` instead of the managed download; must be an absolute path to an executable file at startup |
| `EMBEDDER_ARTIFACT_MIRROR` | String, empty | fetch every artifact from `<mirror>/<artifact name>` instead of its upstream URL; the sha256 check stays |
| `EMBEDDER_TRAY` | Bool, `true` | no effect in builds without the tray |
| `EMBEDDER_LOG_LEVEL` | Enum `debug`, `info`, `warn`, `error`; `info` | |
| `EMBEDDER_DEV_MODE` | Bool, `false` | dev emitter instead of JSON |

Startup validation beyond the types: both addresses must be `<loopback IP literal>:<port>` (`127.0.0.0/8` or `::1`); anything else, a host name or a wildcard included, fails startup with a message that names the SSH tunnel. That is what makes it sound to run without authentication.

Deployment facts live in the environment; the user's choices (mode, selected model) live in `preferences.json` and are changed through the tray or the CLI only. There is no environment variable for either, so the two never disagree.

`EMBEDDER_HOME` and every directory below it are created with mode 0700, files with 0600 (executables 0700). At startup the home and its `models/`, `runtime/` and `run/` directories must be real directories owned by the current user and not writable by group or others, otherwise startup fails: they hold an executable this process runs (section 7.5 says what that check is for and what it is not).

### 7.3 Data model

No database. The persisted and exchanged shapes:

```mermaid
erDiagram
    MODEL ||--|| ARTIFACT : "ships as one GGUF"
    RUNTIME ||--|{ ARTIFACT : "one archive per platform"
    PREFERENCES }o--|| MODEL : "selects"
    STATUS }o--o| MODEL : "reports loaded"
    STATUS ||--o| DOWNLOAD_PROGRESS : "while downloading"
    STATUS ||--o| WORKER_RECORD : "while a child exists"
    MODEL {
        string Name
        string Title
        string License
        int Dimensions
        ints MatryoshkaDimensions
        string QueryPrompt
        string DocumentPrompt
        int ContextTokens
        int Slots
        strings ExtraArguments
    }
    ARTIFACT {
        string Name
        string URL
        string SHA256
        int64 Bytes
    }
    RUNTIME {
        string Build
        string Platform
    }
    PREFERENCES {
        string Mode
        string Model
    }
    STATUS {
        string State
        string Model
        string SelectedModel
        string Mode
        int IdleTimeoutSeconds
        time UnloadAt
        int InFlight
        string LastError
        string Version
    }
    DOWNLOAD_PROGRESS {
        string Artifact
        int64 ReceivedBytes
        int64 TotalBytes
    }
    WORKER_RECORD {
        string SocketPath
        string RuntimePath
    }
```

- `model.Mode`: `ModeAuto = "auto"`, `ModeKeep = "keep"`. `model.State`: `StateUnloaded`, `StateDownloading`, `StateLoading`, `StateLoaded`, `StateUnloading` with the lower-case words as values. `model.InputType`: `InputTypeRaw = ""`, `InputTypeQuery = "query"`, `InputTypeDocument = "document"`. Typed constants (DES-009).
- `preferences.json` in `EMBEDDER_HOME`: `{"mode":"auto","model":"voyage-4-nano"}`. Missing file means these defaults. A model name that is no longer in the registry falls back to the default and is logged. Written through a temp file and rename.
- `Status` JSON uses snake_case keys: `state`, `model`, `selected_model`, `mode`, `idle_timeout_seconds`, `unload_at` (RFC 3339, present only while a model is loaded in mode auto and no request runs), `in_flight`, `download` (`artifact`, `received_bytes`, `total_bytes`; present only while downloading), `last_error`, `version`.
- `run/worker.json` is the `WORKER_RECORD`: the socket path and the runtime path that together identify the child, written before the child is started and removed after it is reaped (section 7.6).
- multi's `EmbedSettings` is not changed.

### 7.4 Registry

`registry.New()` returns the built-in table; `Model(name)`, `Models()`, `Default()`, `Runtime(goos, goarch)`. Adding a model is a code change with a parity run (section 13.4), on purpose: an unverified entry is how silent quality loss gets in.

| Name | GGUF URL (pinned revision) | SHA256 | Bytes | Dim | Matryoshka | QueryPrompt | DocumentPrompt | ExtraArguments | licence |
|---|---|---|---|---|---|---|---|---|---|
| `voyage-4-nano` (default) | `https://huggingface.co/MongoDB/voyage-4-nano-GGUF/resolve/03547551689253732502486d62de4cd0970d6564/voyage-4-nano-Q8_0.gguf` | `c6ed6cc898d50ae1a4492809affadc6c0d023f8ac05c07a37abe20c563152560` | 374128832 | 2048 | 1024, 512, 256 | `Represent the query for retrieving supporting documents: ` | `Represent the document for retrieval: ` | none | Apache-2.0 |
| `harrier-oss-v1-0.6b` | `https://huggingface.co/mradermacher/harrier-oss-v1-0.6b-GGUF/resolve/d79decec1ab9442e969e79804515b9c31683d30e/harrier-oss-v1-0.6b.Q8_0.gguf` | `ba2c9408f82cfdb73aaf70aaea9f125f3fb24c5e76ce0efb469e1530e5ec53e4` | 639448320 | 1024 | none | `Instruct: Given a web search query, retrieve relevant passages that answer the query\nQuery: ` | empty | none | MIT |
| `nemotron-3-embed-1b` | `https://huggingface.co/nanoandrew4/Nemotron-3-Embed-1B-GGUF/resolve/22112b2985a0e7e94720624e6ae11f66dd0b766a/model-Q8_0.gguf` | `474369bf4bb61bbb16ff30c4edfe25c5e1246ba92d2e4291709529230163fa27` | 1220293696 | 2048 | none | `query: ` | `passage: ` | `--pooling`, `mean` | OpenMDW-1.1 |

Every model: `ContextTokens` 8192, `Slots` 2. The local file name is the artifact name prefixed with the model name (`voyage-4-nano--voyage-4-nano-Q8_0.gguf`), so `model-Q8_0.gguf` cannot collide. Q8_0 for voyage-4-nano because its MRR equals F16 at half the size; F16 is not a second entry.

Runtime pin: llama.cpp build `b13368`, the build every spike number comes from.

| platform | artifact | SHA256 | Bytes |
|---|---|---|---|
| darwin/arm64 | `https://github.com/ggml-org/llama.cpp/releases/download/b13368/llama-b13368-bin-macos-arm64.tar.gz` | `615d610946ca893197d29d6fe4fced29db4a65aafc06c6883617902cdf8b066c` | 17629551 |
| linux/amd64 | `.../b13368/llama-b13368-bin-ubuntu-x64.tar.gz` | `20bc773e5520fd593df1cd7f51d9845f4b7e565296fbda940db739727358ba83` | 24501903 |
| linux/arm64 | `.../b13368/llama-b13368-bin-ubuntu-arm64.tar.gz` | `d8d87879ea308f4f3e6bfcd2ed2b913e39da20d1da890958607be6aa51494580` | 19904357 |

The archive unpacks to `llama-b13368/llama-server` next to its shared libraries, some of them symlinks. Any other platform without `EMBEDDER_LLAMA_SERVER_PATH` fails the first load with a message that names the variable. The implementer re-checks the two Linux digests against the release page before hard-coding them (the darwin one was verified by download).

The table lives in `table.go` (`//go:build !e2e`). `table_e2e.go` (`//go:build e2e`) replaces it in the test binary with two fixture models `fixture-a` and `fixture-b` (different prompts, both 8 dimensions, the same 1 MiB deterministic byte pattern stored under two file names); the same file exports `FixtureModelBytes()` so the harness serves exactly those bytes and the digest check is real. There is no environment variable or file that changes the registry of a production binary.

### 7.5 `artifact.Store`

```go
type StoreOptions struct {
    Home         string            // EMBEDDER_HOME, resolved
    Mirror       string            // EMBEDDER_ARTIFACT_MIRROR
    RuntimePath  string            // EMBEDDER_LLAMA_SERVER_PATH
    Runtime      model.Runtime     // registry pin for this platform; zero when unsupported
    HTTPClient   *http.Client
    StallTimeout time.Duration     // 60s from main; milliseconds in tests
    RetryBackoff time.Duration     // 2s from main, doubled per retry, with jitter
    Registerer   prometheus.Registerer
}
func NewStore(options *StoreOptions) (*Store, error)
func (s *Store) EnsureRuntime(ctx context.Context, progress func(model.DownloadProgress)) (model.RuntimeInstall, error)
func (s *Store) EnsureModel(ctx context.Context, m model.Model, progress func(model.DownloadProgress)) (path string, err error)
func (s *Store) IsModelPresent(m model.Model) bool
```

`model.RuntimeInstall{Path string; Managed bool}` says which `llama-server` to start and whether `embedder` installed it; the Supervisor passes it into the `WorkerSpec` unchanged, and the Launcher derives the child's working directory and environment from `Managed`.

Every step observes its context: transfers, backoff sleeps, hashing (checked between chunks) and unpacking (checked between entries) end within a moment of a cancel, so a cancelled attempt and a shutdown are never held up by them.

Download, to `<target>.part`:

- Request `Range: bytes=<size of the part file>-` when a part file exists. `206` with a `Content-Range` that starts at that offset and names the pinned total: append. `200`: truncate the part file and take the body from zero. `416`: if the part file already has the pinned size go on to the hash, otherwise delete it and start over. Any other status, or a `Content-Range` that does not match: error.
- Never write past the pinned `Bytes`; a body that keeps going aborts the transfer with an error. A part file larger than the pinned size is deleted.
- After the last byte: sha256 over the whole file, then rename. A wrong digest deletes the part file and fails with both digests in the local error.
- Progress callbacks at most every 250 ms. No overall deadline (sizes vary), but a transfer fails after `StallTimeout` without a byte (RES-001) and is retried up to three times with `RetryBackoff`, resuming from the part file (RES-002, RES-005).

Reuse:

- **Directories.** `NewStore` checks `models/`, `runtime/` and `run/`, and `EnsureRuntime` the build directory: each must be a real directory (no symlink), owned by the current user, not writable by group or others. A cached model or runtime file must be a regular file. Anything else fails with the path in the local error.
- **Model file.** Verified by full sha256 the first time a process loads it (0.3 to 1 s) and after that only when its size or modification time changed. A mismatch deletes the file and downloads again, once; a second mismatch fails the load.
- **Runtime.** Unpacking writes `manifest.json` (relative path, size, sha256 of every regular file; target of every symlink). Before every launch the whole directory is checked against it (44 MB, tens of milliseconds). A mismatch, a missing manifest or an unexpected file removes the directory and installs it again from the pinned archive, once.
- **What these checks are for.** Ownership and mode keep other accounts on the machine out; the manifest and the hash catch corruption and half-finished installs. They do not defend against the user's own account: whoever can write into `EMBEDDER_HOME` as that user can equally replace the `embedder` binary or its LaunchAgent. Authenticating the unpacked runtime against the pinned archive on every launch was considered (review round 2) and left out for that reason.
- `EMBEDDER_LLAMA_SERVER_PATH` set: `EnsureRuntime` returns it with `Managed` false, downloads nothing and checks nothing beyond "absolute, regular file, executable"; that binary is the user's responsibility.

Unpack:

- Into a fresh `runtime/<build>.tmp-<random>` (0700), all file operations through `os.Root` opened on that directory, so no entry can be written outside it, not even through a symlink created by an earlier entry. Then the manifest, then a rename to `runtime/<build>`. Leftover `*.tmp-*` directories are removed at startup.
- Allowed entry types: directory, regular file, symlink. A symlink target must be relative, contain no `..` element, and resolve inside the root. Hard links, devices, FIFOs and anything else fail the unpack.
- Modes are reduced to 0700 for directories and executables and 0600 for other files; setuid, setgid and sticky bits are dropped.

### 7.6 `llamaserver`

```go
type LauncherOptions struct {
    RunDirectory   string        // EMBEDDER_HOME/run
    LoadTimeout    time.Duration // start until the warm-up returned
    HealthInterval time.Duration // 100ms from main
    StopGrace      time.Duration // 5s from main: SIGTERM, then SIGKILL
}
func NewLauncher(options *LauncherOptions) (*Launcher, error)
func (l *Launcher) Launch(ctx context.Context, spec service.WorkerSpec) (service.Worker, error)
func (l *Launcher) CleanUpStaleWorker() error
```

`service.WorkerSpec{Runtime model.RuntimeInstall; ModelPath string; Model model.Model}`. The argument list, exactly as measured:

```text
<Runtime.Path> -m <ModelPath> --embedding --host <socket> -np <Slots>
  -c <Slots*ContextTokens> -b <Slots*ContextTokens> -ub <Slots*ContextTokens> --no-webui <ExtraArguments...>
```

The interface the Supervisor and the EmbeddingService use:

```go
type Worker interface {
    Embed(ctx context.Context, inputs []string) (vectors [][]float32, promptTokens int, err error)
    CountTokens(ctx context.Context, text string) (int, error)
    Stop(ctx context.Context) error
    Exited() <-chan struct{}  // closed when the process is gone, whatever the cause
    ExitError() error         // valid after Exited is closed: nil after Stop, else exit status plus the output tail
}
```

- **Socket.** `/tmp/embedder-<uid>/<random>/w.sock`. The root `/tmp/embedder-<uid>` is fixed on purpose: it does not depend on `TMPDIR`, which differs between a shell and a service manager, and it is short (UNIX socket paths are limited to 104 bytes on macOS, so not under `EMBEDDER_HOME`). The root is created with mode 0700 and must be a real directory owned by the current user, checked with `Lstat`; otherwise the launch fails. Each launch gets a fresh random subdirectory, which makes the socket path unique to that launch.
- **Working directory and environment.** llama.cpp's Linux builds look for backend libraries in the working directory and load what they find, and `llama-server` reads `LLAMA_ARG_*` variables as arguments. So the child never inherits either. Managed runtime: working directory is the verified runtime directory; the environment is built from scratch with `HOME`, `TMPDIR`, `LANG` and `PATH=/usr/bin:/bin`. User-supplied runtime (`Runtime.Managed` false): working directory is the binary's directory; the daemon's environment without any `LLAMA_*` and `GGML_*` variable (a GPU build may need its library paths).
- **Process group.** The child is started in its own process group. A Ctrl-C in the terminal and the service manager's SIGTERM then reach only `embedder`, which finishes its requests and stops the child itself. The price: after a `kill -9` of `embedder` the child lives on until the next start, where `CleanUpStaleWorker` removes it; under launchd and systemd that next start follows within seconds.
- **Record before spawn.** `run/worker.json` (`{"socket_path": "...", "runtime_path": "..."}`, written through a temp file and rename) exists before the child is started and is removed after it is reaped. A crash at any point in between leaves a record that identifies the child.
- **Launch.** Write the record, start the child, poll `GET /health` every `HealthInterval` until 200, then embed the string `warmup` once through `Embed`, so a worker that answers with broken vectors never counts as loaded. `LoadTimeout` bounds all of that together; so does the child's exit and the context. Every unsuccessful launch ends with the child terminated and reaped, the socket directory and the record removed, before `Launch` returns.
- **Embed.** `POST /v1/embeddings` with `encoding_format: base64` (verified against b13368: little-endian float32, bit-identical to the float output). Base64 instead of JSON numbers on purpose: JSON cannot carry NaN or infinity, a `null` in a number array would decode to zero in Go and slip through every check, while raw float32 shows a non-finite value as what it is. The client rejects a string that is not valid base64 or whose length is not a multiple of 4 bytes, checks that the `index` values are exactly 0 to n-1, each once, puts the vectors in input order, and then runs `model.CheckVectors`: as many vectors as inputs, each of the model's `Dimensions`, every value finite, every norm above zero. A violation is `ErrWorkerFailed` wrapping `model.ErrInvalidVectors`. The deadline comes with the context. A status other than 200 is an error. No retries: a failed embedding call is the client's to repeat.
- **CountTokens.** `POST /tokenize` with `{"content": <text>, "add_special": true}`; the answer is `{"tokens": [ids...]}` (checked against b13368). The client walks the `tokens` member with a streaming decoder and counts the ids without keeping them. The deadline comes with the context.
- **Output.** The child's stdout and stderr go into a ring buffer of 64 lines and nowhere else (it writes several lines per input). The tail appears in `ExitError()` and in launch errors, which are local diagnostics (section 7.9 says what leaves the process).
- **Stop.** SIGTERM, wait `StopGrace`, SIGKILL, reap, remove the record, the socket file and its directory.
- **`CleanUpStaleWorker`**, called once at startup while the home lock is held. It returns an error when it cannot finish, and startup then fails (exit 1): launching a new worker over an unresolved record would lose the only trace of the old one.
  - No record: nothing to do.
  - Validate the record: `socket_path` must be `/tmp/embedder-<uid>/<name>/w.sock` for the current uid, `runtime_path` an absolute path. A record that fails this is logged and deleted, nothing else is touched.
  - Find candidates with `pgrep -u <uid> -f <socket path, regex-quoted>`. Exit status 1 means no match; any other failure to run `pgrep` is an error.
  - A candidate is the worker only if `ps -o command= -p <pid>` shows a command that starts with the recorded `runtime_path` and contains `--host <socket_path>`. Anything else that merely mentions the path (an editor, a `curl`) is left alone.
  - Each worker found gets SIGTERM; after `StopGrace` its identity is checked again the same way before SIGKILL, so a recycled pid is never signalled.
  - When none is left: remove the socket file, then its directory with a non-recursive remove, then the record.

### 7.7 `Supervisor`

```go
type SupervisorOptions struct {
    Registry    *registry.Registry
    Artifacts   ArtifactStore
    Launcher    WorkerLauncher
    Preferences PreferenceStore
    Clock       Clock            // Now, NewTimer; the real one in main, a fake in tests
    IdleTimeout time.Duration
    Emitter     wideevent.Emitter
    Registerer  prometheus.Registerer
}
func NewSupervisor(options *SupervisorOptions) (*Supervisor, error)      // reads the preferences, publishes the first snapshot
func (s *Supervisor) Run(ctx context.Context) error                       // the lifecycle loop; returns after worker and attempt are gone
func (s *Supervisor) Acquire(ctx context.Context, modelName string) (*Lease, error)
func (l *Lease) Worker() Worker
func (l *Lease) Release()
func (s *Supervisor) Load(ctx context.Context) (model.Status, error)      // the selected model; returns when loaded or failed
func (s *Supervisor) Unload(ctx context.Context) (model.Status, error)    // returns when unloaded
func (s *Supervisor) Reload(ctx context.Context) (model.Status, error)    // unload, then load
func (s *Supervisor) SetMode(ctx context.Context, mode model.Mode) (model.Status, error)
func (s *Supervisor) SelectModel(ctx context.Context, name string) (model.Status, error)  // select, persist, load
func (s *Supervisor) SelectedModel() string
func (s *Supervisor) Status() model.Status
func (s *Supervisor) Models() []model.ModelAvailability                   // Model plus Downloaded and Selected
func (s *Supervisor) Subscribe() (updates <-chan model.Status, cancel func())
```

Design: one lifecycle goroutine started by `Run` owns the state, the worker, the attempt, the two queues and the timer; nothing else touches them. Public methods send a message to the loop and wait for the reply. The loop never calls one of its own blocking methods: everything that takes time (a load, a stop, a compound command) is state it advances when the next event arrives. The control methods return the `Status` snapshot the loop took at the moment the operation completed, so a caller never reads a later, unrelated state. `Status()` and `SelectedModel()` read the last published snapshot. `Subscribe` delivers the latest snapshot on a channel of size 1 that drops older values, so a slow tray never blocks the loop (CON-005). Every goroutine is recovered and joined by `Run` (CON-001, CON-006).

Terms used by the rules:

- **Active model**: the model of the attempt or of the worker.
- **Attempt**: one download-and-launch, run in its own goroutine with its own cancellable context. It ends with exactly one terminal event to the loop: a worker or an error.
- **Generation**: a counter that goes up with every worker. A lease belongs to one generation.
- **Queue**: waiting `Acquire` entries in arrival order.
- **Operation**: a control call (`Load`, `Unload`, `Reload`, `SetMode`, `SelectModel`) in a second FIFO. One operation is active at a time. Replies travel on channels of size 1, so the loop never waits for a caller.
- **Stop**: a pending wish to end the worker or the attempt, with its reason (`idle`, `switch`, `manual`).

```mermaid
stateDiagram-v2
    [*] --> unloaded
    unloaded --> downloading: queue head, a file is missing
    unloaded --> loading: queue head, files present
    downloading --> loading: files verified
    downloading --> unloaded: download failed
    downloading --> unloading: Unload, Reload or SelectModel cancels the attempt
    loading --> loaded: worker healthy and warmed up
    loading --> unloaded: start failed or load timeout
    loading --> unloading: Unload, Reload or SelectModel cancels the attempt
    loaded --> loaded: lease granted or released
    loaded --> unloading: a stop is pending and no lease is out
    loaded --> unloaded: worker exited on its own
    unloading --> unloaded: worker stopped or cancelled attempt ended
    unloaded --> [*]: Run returns
```

Rules, each one a test:

| # | rule |
|---|---|
| S1 | **One at a time.** At most one attempt exists, at most one worker exists, never both. An attempt starts only from `unloaded`. A cancelled attempt keeps the state at `unloading` until its terminal event has arrived and whatever it produced is cleaned up. Two attempts can therefore never touch the same part file, runtime directory or worker record. |
| S2 | **Fast grant.** `Acquire(M)` is granted at once when the state is `loaded`, M is the active model, the queue is empty and no stop is pending. Otherwise it joins the queue. |
| S3 | **Serving the queue.** In `unloaded`: start an attempt for the head's model. In `loaded` with no stop pending: if the head wants the active model, grant it and every entry behind it that wants the same model, up to the first entry for another model; if the head wants another model, a stop with reason `switch` becomes pending. During an attempt the queue waits: an attempt is never cancelled for a switch. The order of service is therefore arrival order, grouped by model. |
| S4 | **Stopping.** While a stop is pending nothing is granted. With a worker: wait until no lease of its generation is out, then stop it; state `unloading`, then `unloaded`. There is no timeout on that wait and none is needed: all work under a lease runs under one deadline of `RequestTimeout` (section 7.8), so a lease cannot outlive it by more than a moment, and a valid embedding is never killed to make room. With an attempt (only `Unload`, `Reload`, `SelectModel` and shutdown do this): cancel its context, state `unloading`, wait for the terminal event; a worker it still delivered is stopped; then `unloaded`. Every entry in the queue that wants that model gets `ErrLoadFailed` with the public message `load cancelled`. |
| S5 | **Attempt result**, not cancelled. Success: the worker is installed, new generation, state `loaded`, serve the queue. Failure: every entry in the queue that wants that model, wherever it stands, gets `ErrLoadFailed`; `LastError` is set, state `unloaded`, serve the queue. One failed attempt thus answers everyone who was waiting for that model; nobody is silently retried. An `Acquire` that arrives afterwards starts a fresh attempt. |
| S6 | **Giving up.** When the caller's context ends, `Acquire` sends an abandon message for its entry and waits for the acknowledgement; these two steps ignore the caller's context and select only on the loop having ended. The loop answers every abandon: an entry still queued is removed; an entry that was granted a lease in the same moment has that lease released by the loop itself. The caller discards whatever is in its reply channel. A lease is therefore never left without an owner. The attempt runs on the Supervisor's context and continues, so a download survives an impatient client. |
| S7 | **Leases and generations.** `Release` counts only for the lease's own generation; for a retired generation (crash, shutdown) it does nothing. Releasing twice does nothing. |
| S8 | **Idle deadline.** The timer is armed exactly while the state is `loaded`, the mode is `auto`, no lease is out and no stop is pending; the deadline is the moment that condition began plus `IdleTimeout`. Any lease, a mode change to `keep` or leaving `loaded` disarms it. This covers a manual load, a load whose waiters all gave up, and a switch from `keep` to `auto`. When it fires and the condition still holds, a stop with reason `idle` becomes pending. |
| S9 | **Operations.** Taken from their FIFO one at a time and advanced by the loop's events; the reply carries the snapshot at completion. The steps: **load** = put an entry for the selected model at the back of the queue like any `Acquire`, marked to be released the moment it is granted, and wait for its result; **stop** = make a stop with reason `manual` pending, or cancel the attempt (S4), and wait for `unloaded`; with nothing loaded it is done at once. `Load`: load. `Unload`: stop. It disables nothing: entries that remain in the queue and later `Acquire` calls load again. `Reload`: stop, then load. `SetMode(keep)`: persist, then load. `SetMode(auto)`: persist; S8 arms the timer. `SelectModel(N)`: an unknown name is `ErrUnknownModel`; persist; if another model is active, stop; then load. |
| S9a | **Persist first.** The mode and the selection change in memory only after they were saved. A failed save ends the operation with `ErrPreferencesNotSaved`, sets `LastError`, and leaves the previous mode and selection in force. Any other failing step also ends the operation there, with its error and `LastError`. |
| S9b | **Interrupting a load.** An operation that waits in its load step does not block the ones that stop: when `Unload`, `Reload` or `SelectModel` arrives, the waiting operation's entry is failed with `load cancelled`, that operation ends with `ErrLoadFailed`, and the newcomer becomes the active operation and performs its stop, which cancels the attempt and waits for its cleanup (S4). A first-use download can therefore always be cancelled. |
| S9c | **A caller that leaves.** An operation whose caller's context ended before it became active is dropped: nothing is saved, nothing is done. Once active it runs to its end; what it saved stays saved. Its reply goes into the size-1 channel whether or not anyone still reads it. |
| S10 | **Crash.** The worker's `Exited` closes while `loaded` and no stop of it is in progress: retire the generation, state `unloaded`, `LastError` from `ExitError()` in its public form, unload reason `crash`. Serve the queue, which loads again if someone waits. Calls still running on that worker fail by themselves with `ErrWorkerFailed`. |
| S11 | **Start.** `NewSupervisor` reads the preferences and publishes the first snapshot, so `SelectedModel()` and `Status()` are right before the first request can arrive. `Run` then puts a `Load` operation into the FIFO when the mode is `keep`. A failed load at start is logged and does not end `Run`. |
| S12 | **Shutdown.** When `Run`'s context ends: every queue entry and every operation, active or waiting, gets `ErrShuttingDown`; an attempt is cancelled and awaited, a worker it delivered is stopped; the worker is stopped without waiting for leases; subscriptions are closed; `Run` returns. After that the methods that return an error return `ErrShuttingDown` at once, `Status`, `SelectedModel` and `Models` return the last snapshot, `Subscribe` returns a closed channel, and `Release` does nothing. |
| S13 | **The request's model decides.** The selected model is used only when a request names none, and by the operations. A request never gets vectors from a model it did not name. |

### 7.8 `EmbeddingService`

```go
type EmbeddingServiceOptions struct {
    Registry       *registry.Registry
    Supervisor     LeaseProvider     // Acquire, SelectedModel
    RequestTimeout time.Duration     // one deadline for everything done under a lease
    Registerer     prometheus.Registerer
}
func NewEmbeddingService(options *EmbeddingServiceOptions) (*EmbeddingService, error)
func (e *EmbeddingService) Embed(ctx context.Context, request model.EmbeddingRequest) (*model.EmbeddingResult, error)
```

`model.EmbeddingRequest{Model string; Inputs []string; InputType model.InputType; Dimensions int}`. Steps, in this order:

1. Resolve the model once: an empty name becomes `SelectedModel()` at this moment; an unknown name is `ErrUnknownModel`. Everything below uses this registry entry and this explicit name, whatever is selected later.
2. Validate against that entry: 1 to 2048 inputs, none empty and none larger than 1 MiB (1,048,576 bytes; an input that size is far beyond any context window, and refusing it openly is better than cutting it unseen); `InputType` one of the three constants; `Dimensions` zero, the model's `Dimensions`, or one of its `MatryoshkaDimensions`. Otherwise `ErrInvalidRequest` with the allowed values in the message.
3. For each input: `norm.NFC.String(input)` (`golang.org/x/text/unicode/norm`), then the prompt for the input type in front. Raw gets no prompt.
4. `Acquire` the lease for the resolved name; release it in a defer. From here on everything runs under a context with a deadline of `RequestTimeout`: all token counts and the embedding call together.
5. Truncate, always to a prefix of the prepared text that ends on a rune boundary and that the worker itself has counted. With `limit = ContextTokens - 16`:
   - A text of at most `limit` bytes cannot exceed `limit` tokens and is sent as is. multi's note texts (about 4.6 kB at most) never go further than this line.
   - For a longer text: `n = CountTokens(text)`; while `n > limit`, cut the text to `len(text) * limit / n * 0.95` bytes, back off to the previous rune boundary, count again. One to three rounds; after eight the request fails with `ErrWorkerFailed`. The 1 MiB input limit bounds the size of every count. A text is never cut on a guess: only a count by the worker decides, so a long run of one character that happens to tokenize into few tokens is sent whole.
   - No detokenizing and no token ids on the wire: the text sent is exactly the text counted, and the runtime adds its own special tokens (harrier pools on the last one).
6. `Worker.Embed` with all inputs in one call. The worker client returns only vectors that passed `model.CheckVectors` (section 7.6): right count, right order, the model's `Dimensions`, finite values, norms above zero. The benchmark's NaN rows are the reason that check exists.
7. For a smaller requested `Dimensions`: cut, run `model.CheckVectors` again with the smaller size (a prefix can be all zeros), L2-normalise. Every `model.ErrInvalidVectors`, from step 6 or 7, is answered as `ErrWorkerFailed` and counted in `embedder_invalid_vectors_total`.
8. Result: vectors in input order, `PromptTokens`, the resolved model name.

It records on the request's wide event: `embedding.model`, `embedding.inputs`, `embedding.input_type`, `embedding.truncated`, `embedding.tokens`, `model.cold_start`, `model.wait_ms`.

### 7.9 HTTP API

`POST /v1/embeddings`

```json
{"model": "voyage-4-nano", "input": ["text"], "input_type": "document", "dimensions": 1024, "encoding_format": "float"}
```

- `input`: a string or an array of strings. Token arrays are refused with 400.
- `input_type`: optional extension, `query` or `document` (the names Voyage's own API uses). Absent means raw: the text is embedded as sent, which is what a strict OpenAI client and multi's prefix settings expect.
- `encoding_format`: `float` (default) or `base64` (little-endian float32, what the OpenAI SDKs request by default).
- Response: `{"object":"list","data":[{"object":"embedding","index":0,"embedding":[...]}],"model":"voyage-4-nano","usage":{"prompt_tokens":8,"total_tokens":8}}`. `model` is the resolved name.

`GET /v1/models`: the registry in OpenAI list shape.

Control routes, JSON in and out. Each answers when its operation has ended, with the `Status` the Supervisor returned for it:

| route | body | answer |
|---|---|---|
| `GET /api/status` | | 200 `Status` |
| `GET /api/models` | | 200 list of `{name, title, license, bytes, dimensions, matryoshka_dimensions, query_prompt, document_prompt, downloaded, selected}` |
| `POST /api/load` | | 200 `Status` when loaded; 503 `model_load_failed` |
| `POST /api/unload` | | 200 `Status` when unloaded |
| `POST /api/reload` | | 200 `Status` when loaded again; 503 `model_load_failed` |
| `PUT /api/mode` | `{"mode":"auto"}` | 200 `Status`; 400 on another value; 503 when `keep` could not load |
| `PUT /api/model` | `{"model":"harrier-oss-v1-0.6b"}` | 200 `Status` when selected and loaded; 404 unknown; 503 `model_load_failed` (the selection is kept) |
| `GET /api/health`, `GET /api/ready` | | `telemetry/health` handlers; ready while not draining |

Errors use the OpenAI shape `{"error":{"message":"...","type":"...","code":"..."}}`:

| cause | status | type, code |
|---|---|---|
| `ErrInvalidRequest`, malformed JSON, body over the limit | 400 | `invalid_request_error` |
| request with an `Origin` header, or a `Host` other than the bound address or `localhost` with the bound port | 403 | `invalid_request_error`, `forbidden_origin` |
| `ErrUnknownModel` | 404 | `invalid_request_error`, `model_not_found` |
| `ErrOverloaded` | 429 with `Retry-After: 1` | `rate_limit_error`, `overloaded` |
| `ErrPreferencesNotSaved` | 500 | `server_error`, `preferences_not_saved`; the previous mode and selection stay in force |
| `ErrLoadFailed` | 503 | `server_error`, `model_load_failed` |
| `ErrWorkerFailed` | 503 | `server_error`, `worker_failed` |
| `ErrShuttingDown` | 503 | `server_error`, `shutting_down` |

**What an error says.** Every error that can reach a client or `Status.LastError` is a `model.PublicError` with a fixed, short message and no local detail: `download failed: HTTP 404 from huggingface.co`, `download failed: connection stalled`, `checksum mismatch for voyage-4-nano-Q8_0.gguf`, `worker did not become ready within 2m0s`, `worker exited with status 1`, `worker returned invalid vectors`, `load cancelled`, `could not save preferences`. File paths, full URLs, the child's output and wrapped Go errors go to the wide event in the local log only.

**Who is trusted.** `embedder` trusts every process that can reach its loopback ports, exactly like Ollama: such a process can embed, switch the model, start a download and unload. It is a tool for a single-user machine and the README says so; a host shared with other accounts is not a supported place to run it. An owner-only control socket would close that gap and is not built.

**Guard**, on both listeners. Any web page can send a simple POST to a loopback port. Requests carrying an `Origin` header are refused, so a page can neither unload the model nor probe the API. The `Host` header must be `<bound IP>:<bound port>` or `localhost:<bound port>` (IPv6 in brackets), compared after parsing with `net.SplitHostPort`; that defeats DNS rebinding. The check uses the address the listener actually bound.

**Admission and deadlines.**

- `/v1/embeddings` takes a slot before it reads the body: 8 requests run, 64 more wait, anything beyond gets `ErrOverloaded`. The wait ends with the client's own context. The slot is held until the handler returns.
- The server sets only a header timeout of 10 s. A server-wide read timeout would start before admission and could expire while a request waits for a slot. Instead the handler sets a read deadline of 60 s through `http.NewResponseController` when it has its slot and starts reading the body, and a write deadline of 60 s when it starts writing the response, so neither a slow sender nor a reader that stopped reading can hold a slot.
- Bodies are capped at 16 MB; one input at 1 MiB (section 7.8).
- A response sent before the body was read (403 from the guard, 429 from admission) first sets `Connection: close` and an immediate read deadline. Otherwise Go's server would try to drain the unread body before it flushes, and a sender that stalls could hold the connection open.
- Nothing stops two local clients from alternating models, which costs a 0.5 s swap each time; documented in the README.

Middleware order: recovery, wide events (`wide-event-logger/ginadapter`, health routes skipped), request metrics (`telemetry/ginadapter`, namespace `embedder`), guard, admission (embeddings only), controller.

### 7.10 Logging and metrics

- Wide events, JSON on stdout (dev emitter with `EMBEDDER_DEV_MODE`): one per request through the middleware, plus own events `startup`, `model.load` (model, downloaded bytes, duration, outcome), `model.unload` (model, reason), `artifact.download`. Every handled failure is recorded on the event of its unit of work with its full local detail (LOG-002).
- Own Prometheus registry from `telemetry.NewRegistry()` in `main`, served by `telemetry.NewMetricsServer` on `EMBEDDER_METRICS_ADDRESS` (loopback only, section 7.2; wrapped with the same guard), never on the API listener (MET-001, MET-002). Components receive the `prometheus.Registerer` through their options.

| metric | labels |
|---|---|
| `embedder_http_requests_total`, `embedder_http_request_duration_seconds`, `embedder_http_requests_in_flight` | from the middleware |
| `embedder_model_loaded` (gauge, 0 or 1) | `model` |
| `embedder_model_loads_total` | `model`, `outcome` |
| `embedder_model_load_duration_seconds` | `model` |
| `embedder_model_unloads_total` | `model`, `reason`: `idle`, `manual`, `switch`, `shutdown`, `crash` |
| `embedder_embedding_inputs_total` | `model`, `input_type` |
| `embedder_embedding_tokens_total` | `model` |
| `embedder_embedding_truncated_inputs_total` | `model` |
| `embedder_invalid_vectors_total` | `model` |
| `embedder_artifact_download_bytes_total` | `artifact` |

All label values come from the registry or from closed sets.

### 7.11 Bootstrap and shutdown in `main.go`

`serve`, in this visible order (LAY-002):

1. Configuration (validated, printed), emitter, metrics registry.
2. Home: create, check ownership and mode, take the **home lock**: an exclusive non-blocking `flock` on `run/embedder.lock`, held until the process exits (the pattern of `internal/ingest/dispatch.go`). Not obtained: exit with `embedder is already running with home <path>`. Nothing below runs without the lock, so a second `serve` can never touch the first one's worker.
3. Bind both listeners. A bind failure exits before any lifecycle work.
4. Model registry, `PreferenceRepository`, `artifact.Store` (checks the directories, removes leftover temp directories), `llamaserver.Launcher`, then `CleanUpStaleWorker`.
5. `Supervisor` (reads the preferences), `EmbeddingService`, controllers, API server, metrics server.
6. Run. Requests are accepted only now, after the Supervisor has its first snapshot.

Two contexts keep shutdown ordered: the **root context** (`signal.NotifyContext` for SIGINT and SIGTERM, also cancelled by the tray's Quit) only announces the shutdown; the **Supervisor context** is cancelled by `main` at step c. Sequence after the root context ends, under one deadline of `EMBEDDER_SHUTDOWN_TIMEOUT`:

- a. Readiness reports draining. `apiServer.Shutdown` until the deadline: no new connections, running handlers finish; their leases keep the worker alive.
- b. At the deadline: cancel the handlers' base context and `apiServer.Close()`, which closes the remaining connections, so a handler blocked in a body read or a response write returns too. Wait for the handlers to return (they are counted), at most 2 s.
- c. Cancel the Supervisor context and wait for `Run` to return (S12). Hashing, unpacking and backoff observe the context (section 7.5), so the wait is `StopGrace` plus the kill at most.
- d. Shut down the metrics server (1 s), release the lock.

Bound: `EMBEDDER_SHUTDOWN_TIMEOUT` + 2 s + `StopGrace` (5 s) + 1 s. Startup refuses an `EMBEDDER_SHUTDOWN_TIMEOUT` above 20 s, so the bound is at most 28 s and stays under the 30 s both service units allow (section 9).

Exit codes: 0 after a shutdown that was asked for (Quit, SIGINT, SIGTERM) and completed; 1 for everything else, startup failures included.

**With a tray.** Steps 1 to 5 run before the tray starts; a failure there exits 1 without Cocoa. Then the run-and-shutdown sequence above runs in a goroutine ("the server group") and `tray.Run` blocks the main goroutine, which Cocoa needs.

- Wails' `Quit()` on macOS ends in `[NSApp terminate:nil]`: the process terminates inside Cocoa and `main` never gets control back. So the exit code cannot be decided after it. The rule: **when the server group has finished, cleanup is complete, and the process ends with `os.Exit(code)` from the goroutine that waited for the group**, code 0 or 1 as above. `application.Quit()` is never used to end the process.
- **One exit coordinator.** A single function owns the process exit. It receives two facts, each at most once: "the tray could not start" and "the server group finished with this result". Code 1 if the tray failed to start or the group returned an error, otherwise 0; it calls `Exit` exactly once, after the group has finished. `main` reports a tray start failure to the coordinator before it cancels the root context, so that failure can never be overtaken by a clean group result. `tray.Options.Exit func(code int)` is `os.Exit` in `main` and a recorder in tests, so the coordinator is unit-tested without Cocoa.
- Every way to quit leads into the same path by cancelling the root context: the menu's Quit; SIGTERM and SIGINT; and a native termination request (logout, system shutdown).
- **Native termination.** Wails maps the application option `ShouldQuit` returning false to `NSTerminateCancel`, which would veto the logout. So `ShouldQuit` never returns false: it cancels the root context and then blocks until the coordinator ends the process. Cocoa's main thread is held for that time, at most the 28 s bound; the painter stops with the root context and makes no further UI call, so nothing else needs that thread.

## 8. Tray

Only in builds with `darwin && cgo`. Wails v3 pinned to the version vibemon runs, `github.com/wailsapp/wails/v3 v3.0.0-alpha2.117`, built with the tag `production` (section 11). The application has no window: `application.New` with `Mac.ActivationPolicy: application.ActivationPolicyAccessory` and `ShouldQuit` as in section 7.11, `app.SystemTray.New()`, `SetTemplateIcon`, `SetLabel`, `SetMenu`.

Two deliberate differences from vibemon:

- **The menu is built once** and its items are kept. Wails alpha2.117 registers every menu item in a process-wide map, so rebuilding the menu on each update would grow without bound in a daemon that runs for weeks. Updates go through `MenuItem.SetLabel`, `SetEnabled`, `SetHidden` and one `Menu.Update()`. The set of items is fixed because the registry is fixed.
- **No radio and no checkbox items.** Wails changes their checked state itself on a click, in its own goroutine, which would race with the painter. All items are plain ones from `Menu.Add`; the current choice is shown by a `✓ ` in front of its label, derived from `Status` alone.

Exactly one goroutine, the painter, ever touches a menu item, the icon or the label. It reads `Subscribe()` and applies the latest `Status` at most once per second. Painting starts on `events.Common.ApplicationStarted`, not before (vibemon's note: a label pushed before the tray exists sticks).

```go
// package tray
type Options struct {
    Supervisor  Controller      // Status, Subscribe, Models, Load, Unload, Reload, SetMode, SelectModel
    IdleTimeout time.Duration
    LogPath     string
    Quit        func()          // cancels the root context
    Done        <-chan int      // delivers the exit code when the server group has finished
    Exit        func(code int)  // os.Exit in main
}
func Available() bool                                   // false in the headless build
func Run(ctx context.Context, options *Options) error   // blocks; returns only if the tray could not start
func BuildMenu(status model.Status, models []model.ModelAvailability, idleTimeout time.Duration) Menu  // menu.go, every platform
```

`menu.go` holds the whole decision logic as data (`Menu{StatusLine, ErrorLine string; Icon IconKind; Label string; LoadEnabled, UnloadEnabled, ReloadEnabled bool; AutoLabel, KeepLabel string; Models []ModelItem}`), so it is tested on Linux too; `tray_darwin.go` only applies it to the kept items.

Click handlers follow vibemon: each starts a goroutine that makes one Supervisor call with the application's context and ignores what it returns, because the Supervisor already put every operation failure into `Status.LastError`, which the menu shows. A handler never touches a menu item and nothing waits on the UI thread. Choosing a model is the single call `SelectModel`, which selects and loads (S9).

```mermaid
flowchart TD
    icon["menu bar icon: ring = unloaded, ring with dot = downloading or loading, disc = loaded"] -->|"click"| menu
    subgraph menu["tray menu"]
        line["status line, disabled"]
        err["last error line, hidden when empty"]
        load["Load"]
        unload["Unload"]
        reload["Reload"]
        auto["Unload after 1 h idle, with a check mark when active"]
        keep["Keep loaded, with a check mark when active"]
        models["submenu Model: one item per registry entry, check mark on the selected one"]
        log["Open log"]
        quit["Quit embedder"]
    end
    load -->|"Load"| sup["Supervisor"]
    unload -->|"Unload"| sup
    reload -->|"Reload"| sup
    auto -->|"SetMode auto"| sup
    keep -->|"SetMode keep"| sup
    models -->|"SelectModel"| sup
    sup -->|"Status through Subscribe, applied by the painter"| icon
    log --> file["opens the log file"]
    quit --> stop["cancels the root context; the process exits 0 after cleanup"]
```

What the one screen shows and does:

- **Icon.** Three template glyphs drawn in code like vibemon's `icon.go` (no image assets): ring, ring with a centre dot, filled disc. Label beside the icon: empty, except `43 %` during a download.
- **Status line.** `voyage-4-nano: unloaded` · `voyage-4-nano: downloading 43 % (161 of 374 MB)` · `voyage-4-nano: loading` · `voyage-4-nano: loaded, unloads 21:14` · `voyage-4-nano: loaded, in use` · `voyage-4-nano: loaded, kept` · `voyage-4-nano: unloading`. The unload time is absolute, so the line needs no ticker.
- **Last error.** `Last error: ...`, the public message cut at 80 characters, shown while `LastError` is set; cleared by the next successful load.
- **Load** enabled while unloaded. **Unload** enabled while downloading, loading or loaded. **Reload** enabled while loaded.
- **Mode items.** `Unload after 1 h idle` (the label carries the configured timeout) and `Keep loaded`; the active one starts with `✓ `.
- **Model submenu.** `Title (374 MB)` plus `, downloaded` when the file is present; the selected one starts with `✓ `. Choosing one selects it and loads it.
- **Open log** opens `LogPath` with the default application. `main` sets `LogPath` to `~/Library/Logs/embedder.log` only when the process's stdout is that very file (`os.SameFile`), which is the case under the LaunchAgent; in a foreground run it stays empty and the item is hidden.
- **Quit embedder** ends the process with exit code 0, which the LaunchAgent does not restart (section 9).

## 9. Autostart

`autostart.Install(options *InstallOptions) (*Result, error)` and `Uninstall()`. `InstallOptions{ExecutablePath string; Environment map[string]string; LogPath string}`. `main` passes the absolute, symlink-resolved path of the running binary and exactly those variables of section 7.2 that are set in the installing shell; no other variable is ever persisted. Install refuses a binary under the temp directory or a Go build cache. Rendering is a pure function per platform and is what the tests cover; running `launchctl` and `systemctl` is not unit-tested.

Rendering never pastes raw strings into a config language, and each target language has its own renderer:

- **plist**: built with `encoding/xml` escaping for every text node.
- **systemd unit directive**: `ExecStart=:"<binary>" serve`. The `:` prefix switches off environment-variable substitution for the whole command line, so a `$` in the path stays literal and is not doubled; `%` is written as `%%` because specifiers are still expanded; `"` and `\` are backslash-escaped inside the quotes. To be verified on a real systemd during WP7 with a binary path that contains a space, `$` and `%` (`systemd-analyze verify`, then a start). If this systemd does not accept the quoted executable, `install` on Linux refuses a binary path with whitespace instead.
- **systemd environment file**: `KEY="value"` with `"` and `\` backslash-escaped and nothing else changed, because environment files expand neither specifiers nor variables; doubling `%` or `$` there would alter the value.
- A path or value containing a newline or a NUL byte is refused by all three.
- The golden tests include adversarial fixtures: a path with spaces, `&`, `<`, `"`, `%h`, `$HOME`, a mirror URL with `%20`. For the two systemd renderers each test also parses the rendered text back with a small reader written to systemd's documented grammar and compares with the input.

macOS, `~/Library/LaunchAgents/de.mxcd.embedder.plist` (label next to the existing `de.mxcd.multi-reindex`), mode 0600:

- `ProgramArguments`: the binary and `serve`. `RunAtLoad` true.
- `KeepAlive` as a dictionary with `SuccessfulExit` false, and `ThrottleInterval` 30: exit code 1 restarts it at most every 30 s, exit code 0 (Quit, or a stop through launchd) does not. A persistent startup failure therefore shows as one log line every 30 s, which is the intended crash loop (CFG-003). (vibemon uses plain `KeepAlive` true, which would undo Quit.)
- `ExitTimeOut` 30, above the 28 s shutdown bound.
- `LimitLoadToSessionType` `Aqua`, because the tray needs the GUI session.
- `StandardOutPath` and `StandardErrorPath`: `~/Library/Logs/embedder.log`.
- `EnvironmentVariables`: the passed values.
- No `ProcessType`: `Background` would throttle the embedding child.
- Activation as in vibemon's `just autostart`: `launchctl bootout gui/<uid>/de.mxcd.embedder` (failure ignored), then `launchctl bootstrap gui/<uid> <plist>`; a reinstall therefore always restarts the service with the new settings. Uninstall: bootout, remove the file.

Linux, `~/.config/systemd/user/embedder.service`:

- `ExecStart` as rendered above, `Restart=on-failure`, `RestartSec=30`, `WantedBy=default.target`.
- `KillMode=mixed` and `TimeoutStopSec=30`: SIGTERM goes to `embedder` alone, which drains and stops the child; whatever is left after 30 s is killed with the control group.
- The environment goes into `~/.config/embedder/embedder.env` (mode 0600), referenced as `EnvironmentFile=`; no value is written into the unit.
- `systemctl --user daemon-reload`, `enable embedder.service`, then `restart embedder.service`, so a reinstall also takes effect on a running unit. Uninstall: `disable --now`, remove unit and env file, `daemon-reload`.

Docs, the LLM-facing part of the order:

- `README.md`, new section `## Embedder - local embedding server (embedder)` after the Ingester section: what it is, the model table with the spike numbers and each model's prompts, the API with `input_type`, configuration table, tray, the single-user and loopback-only stance with the SSH tunnel, and `### Autostart install (LLM-friendly runbook)` in the style of the ingester runbook:
  - prerequisites: macOS 26 or newer on Apple silicon (the tray build targets `MACOSX_DEPLOYMENT_TARGET=26.0`), or Linux on x64 or arm64; Xcode command line tools for a source build;
  - install: `just install`, or the release archive into `~/.local/bin` with the `xattr -d com.apple.quarantine` note for browser downloads;
  - `embedder install`, then `embedder load` (first-use download with progress);
  - verify: `embedder status`, one `curl` against `/v1/embeddings`, `launchctl print gui/$(id -u)/de.mxcd.embedder`;
  - point multi at it: the snippet and the four cautions of section 15, then `multi --brain <name> reindex`, never a bare `multi reindex`;
  - uninstall, and where the data lives;
  - three rules for the agent: never hand-edit the plist (re-run `install`), never start a second instance, never run a reindex with `--force` without the user's word.
- `README.md` "Install" and the ingester runbook, `llms.txt` "Install": they say `just install` builds `multi` and `ingester`; they now name all three binaries and the platforms the release ships `embedder` for.
- `llms.txt`, new section `## Optional: local embedding server` beside the ingester section: ten lines with the commands above and a pointer to the README runbook; the "Semantic shadow index" paragraph names `embedder` as a second local endpoint with the voyage-4-nano prefixes; "Pointers" gains `cmd/embedder`.
- README "Semantic recall" gains the `embedder` config example of section 15. README "Layout" gains `cmd/embedder` and `internal/embedder`.

## 10. Where prompts live, and why `multi` stays untouched

**Decision: the registry is the one place that knows a model's prompts, and the server applies them when a request says what kind of text it carries** (`input_type`: `query` or `document`). Without that field the server embeds the text exactly as sent.

**multi is not changed.** It keeps sending plain OpenAI requests and keeps prepending `query_prefix` and `doc_prefix` from its config; against `embedder` that is the raw path. For voyage-4-nano both prefixes are non-empty, and a non-empty field in a machine's `~/.config/multi/config.yaml` replaces the brain's value, so the per-machine override of section 15 works with multi as it is. `embedder models` prints each model's two prompts, so the config block is copied, not typed.

The first draft of this plan added an `input_type` setting to multi. Review round 1 showed what that really costs: a flag that can be switched off again needs a three-state override through both merge levels of `EmbedSettings.Over`, the index needs the embedding mode in its identity (with unchanged model and an empty `doc_prefix`, toggling the flag would leave old vectors in place under identical hashes), and an inherited `api_key_env` would follow the request to another endpoint. That is a change to multi's index semantics, not a side effect of a new server. It is left as a possible follow-up; the server side of it (`input_type`) is in this plan and tested, so the follow-up would touch `internal/brain` only.

## 11. Build and release split

How vibemon does it (checked): no goreleaser; a matrix job builds linux with `CGO_ENABLED=0` on ubuntu and darwin/arm64 with `CGO_ENABLED=1` and `MACOSX_DEPLOYMENT_TARGET=26.0` on `macos-latest`, a last job creates the release with `gh` and a `SHA256SUMS`. Its tray file is `//go:build darwin` and Linux gets `headless_linux.go`.

Here goreleaser stays the release tool, and the one cgo build is fed into it:

- **Build tags.** `tray_darwin.go` and `icon_darwin.go`: `//go:build darwin && cgo`. `tray_headless.go`: `//go:build !(darwin && cgo)`. So `CGO_ENABLED=0 GOOS=darwin` still builds a working headless binary, Linux never sees Wails, and `go vet ./...` and `go test ./...` on ubuntu stay green.
- **`.goreleaser.yaml`.** New build `id: embedder`, `main: ./cmd/embedder`, **`binary: embedder`** (without it goreleaser names the executable after the project, `multiverse`), `CGO_ENABLED=0`, `goos: [linux]`, `goarch: [amd64, arm64]`, same flags and ldflags as `multi`. The existing archive gets `ids: [multi]` (without it the new binary lands in the `multi` archives); a second archive `id: embedder`, `ids: [embedder]`, `name_template: "embedder_{{ .Version }}_{{ .Os }}_{{ .Arch }}"`. `release.extra_files` and `checksum.extra_files` both with `glob: ./dist-extra/*.tar.gz`, so the macOS archive is attached and listed in `checksums.txt`. `before.hooks` gains `go test -tags e2e ./test/e2e/...`.
- **`.github/workflows/release.yml`.** New job `embedder-darwin` on `macos-latest`: checkout, setup-go, `go vet -tags production ./...`, `go test -tags production ./internal/embedder/...` (the only place the tray file is compiled in CI), then `CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 MACOSX_DEPLOYMENT_TARGET=26.0 go build -tags production -trimpath -ldflags "-s -w -X main.version=${GITHUB_REF_NAME#v}" -o embedder ./cmd/embedder`, `tar czf embedder_${GITHUB_REF_NAME#v}_darwin_arm64.tar.gz embedder README.md`, `actions/upload-artifact`. The `goreleaser` job gets `needs: embedder-darwin` and downloads the artifact into `dist-extra/` before goreleaser runs (`--clean` only empties `dist/`).
- **Wails `production` tag.** Without it Wails alpha2.117 compiles its debug application (`application_dev.go`), which honours `FRONTEND_DEVSERVER_URL` and probes it at startup. Every darwin cgo build of `embedder` that is installed or released is built with `-tags production`: the release job, `just build` and `just install`. The `go vet` and `go test` steps of the macOS job run with the same tag, so the released variant is the compiled one.
- **`justfile`.** `export MACOSX_DEPLOYMENT_TARGET := "26.0"` with vibemon's comment; `build` and `install` add `./cmd/embedder` with `-tags production`; `check` adds `go test -race ./internal/embedder/...`; new `e2e` (`go test -tags e2e ./test/e2e/...`) and `embedder-smoke` (section 13.4). The recipe comments say three binaries, not "both".
- `.gitignore`: `/dist-extra/`.

The release binary is not notarised, like vibemon's. A browser download carries the quarantine attribute; the runbook says so. `go install` and `just install` are not affected.

```mermaid
flowchart LR
    tag["tag v*"] --> mac["job embedder-darwin on macos-latest: vet, test, cgo build, tar.gz"]
    mac -->|"artifact into dist-extra"| gor["job goreleaser on ubuntu: tests, e2e, multi for all platforms, embedder for linux"]
    gor --> rel["GitHub release: archives plus checksums.txt covering every file"]
```

## 12. Dependencies

Added to `go.mod`: `github.com/gin-gonic/gin`, `github.com/govengers/config/v2` at the revision named in section 7.2, `github.com/govengers/wide-event-logger`, `github.com/govengers/telemetry`, `github.com/prometheus/client_golang`, `github.com/wailsapp/wails/v3` (imported only from the darwin cgo files), `golang.org/x/sync` (errgroup, semaphore). `golang.org/x/text` is already there (`unicode/norm`). All govengers modules are public. Tests keep to the standard library's `testing`, as the rest of the repo does; no assertion library is introduced. The `multi` and `ingester` binaries import none of this and do not grow.

Standards applied: options pattern, wiring only in `main`, configuration through the environment, wide events, own Prometheus registry on an internal listener, controller, service, repository and client layers, graceful shutdown, an `e2e`-tagged suite against the built binary. Not applicable to this binary and left out: PostgreSQL, sqlc, the auth libraries, tracing, the generated OpenAPI document and clients.

## 13. Tests

Three kinds, named for what they touch:

- **Unit**: in memory, fake clock, no process, no socket. Supervisor, EmbeddingService, registry, preferences, menu, rendering, the tray's exit decision.
- **Loopback**: `httptest` servers or a subprocess on a UNIX socket, still no network and no model. Controllers and server, artifact store, control client, `llamaserver`. Their timing knobs (`HealthInterval`, `StopGrace`, `LoadTimeout`, `StallTimeout`, `RetryBackoff`, the service's `RequestTimeout`) are options and are set to a few milliseconds, so no test waits on a production delay.
- **End to end**: the built binary, tag `e2e`.

### 13.1 Unit

- **Supervisor** (`supervisor_test.go`), with a fake `Clock`, a fake `WorkerLauncher` whose launches the test completes or fails by hand, a fake `ArtifactStore` and an in-memory `PreferenceStore`. One test per rule S1 to S13 with S9a to S9c, and these sequences by name:
  - M loads, N queues, a second M arrives: order of grants is M, N, M, and the attempt for M is not cancelled.
  - A hundred concurrent `Acquire` calls share one attempt.
  - A switch waits for a lease that is held for a long time and never retires it; the lease's work completes.
  - Abandon after the caller's context has ended, forced at the grant boundary: the loop releases the lease, the count returns to zero, idle unload still happens.
  - Release of a lease from a retired generation after a crash: the new generation's count and deadline are untouched.
  - `Unload` during a download: the state stays `unloading` until the fake attempt reports its end, and only then does a queued `Acquire` start a new attempt; an attempt that still delivers a worker after its cancel has that worker stopped.
  - `SelectModel` during a load of another model: every entry waiting for the cancelled model gets `load cancelled`; the queue is then served in arrival order, the selection's own load entry in its place.
  - A failed attempt answers every waiter of that model, also one standing behind an entry for another model; none is retried.
  - `Unload` while a `Load` operation waits for a download: the `Load` ends with `ErrLoadFailed` (`load cancelled`), the attempt is cancelled and awaited, the `Unload` completes at `unloaded`.
  - An operation whose caller left before it became active is dropped without a save; one whose caller left after it became active completes, and its unread reply does not block the loop.
  - A failed save: `ErrPreferencesNotSaved`, mode and selection unchanged in the snapshot.
  - Idle deadline after `Load`, after a load whose waiters all gave up, after `keep` to `auto`; no timer while a lease is out or a stop is pending; fires exactly at the deadline.
  - Every operation returns the snapshot of its own completion, even when the next queue entry changes the state immediately afterwards.
  - Operations queued behind one another run one at a time and in order.
  - `NewSupervisor` exposes the persisted selection before `Run` is called.
  - After `Run` returned: `Acquire` and the five operations return `ErrShuttingDown` without blocking; `Status`, `SelectedModel` and `Models` return the last snapshot; `Subscribe` returns a closed channel; `Release` does nothing.
  - Preferences are saved on `SetMode` and `SelectModel` before the snapshot changes, and are read by `NewSupervisor`.
  - All of it under `-race`.
- **Registry** (`registry_test.go`): names unique and lower-case; every URL is https and contains a 40-character revision or a build tag; sha256 is 64 hex characters; `Bytes`, `Dimensions`, `ContextTokens`, `Slots` positive; Matryoshka sizes below the native size; the default exists; a runtime pin exists for darwin/arm64, linux/amd64, linux/arm64 and nothing else.
- **EmbeddingService** (`embedding_service_test.go`, table tests against a fake worker that records what it was sent):
  - NFD input reaches the worker as NFC; the right prompt per input type and none for raw.
  - A text at the byte bound is not counted. A longer one is cut to a prefix on a rune boundary (multi-byte characters at the cut), the sent text is exactly the last counted one, the loop ends within eight rounds and fails cleanly when the fake never gets under the limit. An input of exactly 1 MiB is accepted, one byte more is `ErrInvalidRequest`. A long text that the fake counts as few tokens is sent whole.
  - One deadline for the whole lease: a fake whose counts are slow makes the request fail at `RequestTimeout`, and the lease is back by then.
  - The model is resolved once: a selection change between resolve and acquire changes neither the model used nor the dimension check.
  - Dimension cut and renormalisation.
  - `model.CheckVectors` on its own: too few vectors, wrong length, NaN, infinity, zero vector. In the service: `model.ErrInvalidVectors` from the worker and a Matryoshka prefix of zeros are both answered as `ErrWorkerFailed` and counted.
  - Every validation error; unknown model; the lease is released on every path, errors included.
- **Preferences, autostart rendering, tray menu, tray exit**: defaults for a missing file and an unknown model, atomic write; golden plist, unit and env files with the adversarial fixtures of section 9, parsed back; `BuildMenu` for every state, both modes, with and without error, download label, in use, check marks; the exit coordinator with the recorder in place of `os.Exit`: 0 for a clean group result, 1 for a group error, 1 when the tray failed to start even if the group then ends cleanly, and exactly one call in every order of the two facts.

### 13.2 Loopback, and the worker protocol without the real model

`internal/embedder/client/llamaserver/fakeserver` is a small `package main` that behaves like `llama-server` for exactly the surface used:

- It accepts the same flags (`-m`, `--embedding`, `--host <socket>`, `-np`, `-c`, `-b`, `-ub`, `--no-webui`, `--pooling`) and listens on the UNIX socket.
- `/health`; `/v1/embeddings` in base64, with deterministic unit vectors of 8 dimensions derived from the sha256 of the model file's name and the input, so two models give different vectors for the same text; `/tokenize` answering `{"tokens":[...]}` with one token per byte, so the truncation arithmetic is exact. Inputs above its batch size get the real server's 500 message.
- At startup it always writes `startup.json` (arguments, working directory, environment) next to its socket. That needs no environment variable, so it also works under the managed runtime's stripped environment.
- Faults through the environment, which reaches it only as a user-supplied runtime (that is how the tests and the e2e suite start it): `FAKE_LLAMA_START_DELAY`, `FAKE_LLAMA_EXIT_BEFORE_HEALTHY`, `FAKE_LLAMA_EXIT_AFTER`, `FAKE_LLAMA_IGNORE_SIGTERM`, `FAKE_LLAMA_HANG_WARMUP`, `FAKE_LLAMA_HANG_EMBED`, `FAKE_LLAMA_SLOW_TOKENIZE`, `FAKE_LLAMA_TOKENS_PER_BYTE`.
- `FAKE_LLAMA_BAD_RESPONSE` (`nan`, `short`, `zero`, `not-base64`, `odd-length`, `shuffled`, `duplicate-index`, `missing-index`, `index-out-of-range`) applies from the second embeddings request on: the first one is the warm-up and is answered correctly, so `Launch` returns a worker to test. `FAKE_LLAMA_BAD_WARMUP` takes the same values and applies to the first request only.

- **`llamaserver_test.go`** builds the fake once in `TestMain` into a temp directory and drives the real `Launcher` and `Worker` against it:
  - argument list; working directory and environment for a managed and for a user-supplied runtime, read from `startup.json`, with `LLAMA_ARG_N_PARALLEL`, `GGML_X` and `LD_PRELOAD` set in the test's own environment;
  - the record exists before the child and is gone after the stop;
  - health wait; load timeout during health and during a hung warm-up, each leaving no process, socket directory or record; every `FAKE_LLAMA_BAD_WARMUP` value fails the launch the same way; exit before healthy with the output tail in the local error;
  - embed: vectors come back in input order for a shuffled answer; every other `FAKE_LLAMA_BAD_RESPONSE` value is `ErrWorkerFailed`, the vector faults wrapping `model.ErrInvalidVectors`;
  - count from the `tokens` member without retaining ids; a context deadline ends a hung embed and a slow count;
  - stop within the grace; SIGKILL after an ignored SIGTERM; `Exited` and `ExitError` on a crash; the child is in its own process group;
  - the socket root: created 0700, refused when it is a symlink or owned by someone else, independent of `TMPDIR`;
  - stale cleanup: kills a fake found by its socket path although no pid was ever stored; leaves alone a process that only mentions the socket path, and one whose command does not start with the recorded runtime path; checks identity again before SIGKILL; deletes a record whose path is outside `/tmp/embedder-<uid>` without removing anything there; returns an error, record kept, when `pgrep` cannot run (a stub on `PATH` that exits 2).
- **Controllers and server** (`controller_test.go`, `server_test.go`, `httptest`):
  - response shape field by field for string and array input; `float` and `base64` decode to the same vector; `/v1/models`;
  - each row of the error table with its public message and no path or URL in any body;
  - the guard on both listeners (Origin; Host with a wrong port, a foreign name, IPv6);
  - body limit; admission (the 9th request waits, the 73rd gets 429); the 73rd request and a request with an `Origin` header each get their answer and a closed connection although their body never arrives; a request that waits for its slot longer than the body deadline still reads its body; a sender that stalls its body and a reader that stops reading each lose their slot at the deadline;
  - a request that arrives during a load waits and succeeds; each control route answers with the status of its own operation; `PUT /api/model` with a failing load answers 503 and keeps the selection; a failing save answers 500 `preferences_not_saved` and `GET /api/status` still shows the old mode and selection;
  - health routes carry no wide event;
  - startup validation refuses `0.0.0.0:7171`, `example.org:7171`, a metrics address off loopback and a shutdown timeout of 21 s; the home lock refuses a second holder; a group-writable `runtime/` and a symlinked `models/` are refused; a failing `CleanUpStaleWorker` fails startup;
  - the shutdown order of section 7.11: a handler blocked in a body read and one blocked in a write both end at the deadline, and the Supervisor is stopped only after they returned.
- **artifact.Store** (`store_test.go`, `httptest`): fresh download; resume with a correct 206; server ignores Range and answers 200; wrong `Content-Range`; 416 with a complete and with a short part file; body longer than the pinned size; stall; retry with backoff; cancel during a transfer, during a backoff sleep, during hashing and during unpack, each returning promptly; wrong digest removes the part file; mirror URL; progress callbacks; unpack with symlinks; entries with `../`, an absolute symlink, a symlink chain that leaves the root, a hard link, a device node and a setuid bit are refused or neutralised; manifest mismatch reinstalls once; a changed model file is re-hashed and replaced; `RuntimePath` short-circuits.
- **controlclient**: against an `httptest` server, including the "not running" message and a 503 from `load`.

### 13.3 End to end

`test/e2e/embedder_test.go`, `//go:build e2e`. The harness builds `embedder` with `-tags e2e` (cgo off; the fixture registry of section 7.4) and the fake server, unless `E2E_BINARY` names a binary built the same way. It starts `embedder serve` on free ports with an explicit environment (`EMBEDDER_HOME` in a temp directory, `EMBEDDER_LLAMA_SERVER_PATH` at the fake, `EMBEDDER_ARTIFACT_MIRROR` at an `httptest` server that serves `registry.FixtureModelBytes()` under both fixture file names, `EMBEDDER_IDLE_TIMEOUT=2s`, `EMBEDDER_TRAY=false`), waits for `/api/health`, and stops it with SIGTERM.

Flows: first request downloads, loads and answers; status shows `loaded`; after the idle timeout status shows `unloaded` and the fake's process is gone; the next request loads again; `mode keep` survives the timeout and a restart of the binary; `unload`, `load`, `reload`, `use` through the CLI with their exit codes; a request for the second fixture model swaps and returns different vectors for the same text; `/metrics` on the metrics port and not on the API port; a second `serve` on the same home exits 1 and leaves the first one's worker running; after `kill -9` of the server the next start removes the orphaned fake; SIGTERM exits 0 and leaves no child.

### 13.4 With the real model, on the implementer's machine, not in CI

- `just embedder-smoke`: starts the built production binary with a temp `EMBEDDER_HOME`, lets it download the runtime and `voyage-4-nano`, embeds the model card's example (one query with `input_type` `query`, four documents with `document`), checks 2048 dimensions, unit norm, and that the Mars document ranks first; embeds one text of about 9000 tokens and one of exactly 1 MiB and checks 200, finite values and `embedding.truncated` on the wide event for both; an input of 1 MiB plus one byte gets 400; then `unload` and checks the child is gone.
- **Parity gate**, before the work counts as done, with `~/.riker/out/embed-server/spike/parity.py` (reads the benchmark data, compares against the clean fp32 reference `st-fp32-b8.docs.npy` in the same folder, refuses non-finite vectors):
  - `--mode raw`: the client normalises, prompts and cuts at 2048 tokens; the server must not change the text. Expected EN MRR@10 0.9405, DE 0.9454, each within 0.002; 1 - cos mean about 4.5e-4, max below 2e-3; at least 28 docs/s on the M5 Max. The script was run in this mode against `llama-server` with the plan's arguments on 17.12.2026: 0.9405 / 0.9454 at 39.4 docs/s.
  - `--mode server`: the client sends the untouched text with `input_type`; the server normalises, prompts and truncates. Expected: for documents of at most 2048 tokens the same vector distances as in raw mode; EN and DE within 0.010 of the raw run (the 264 longer documents are now cut at the server's limit instead of 2048 tokens).
  - A different result means the server changed the text or the arguments.
- `parity.py` is written for voyage-4-nano (its tokenizer, prompts and reference vectors are fixed in the script). A model added to the registry later needs the same two runs against its own reference: `spike.py` in the same folder takes prompts, tokenizer snapshot and reference file as arguments and was used that way for harrier and Nemotron. In every case the reference vectors come from sentence-transformers in fp32, never fp16 on MPS.

## 14. Work packages

```mermaid
flowchart TD
    wp1["WP1 model types, registry, preferences, configuration, home lock, main skeleton"] --> wp2["WP2 artifact store: download, verify, unpack, manifest"]
    wp1 --> wp3["WP3 llamaserver launcher and worker, fake server"]
    wp2 --> wp4["WP4 Supervisor lifecycle loop"]
    wp3 --> wp4
    wp4 --> wp5["WP5 EmbeddingService, controllers, server, metrics, shutdown order, CLI client commands"]
    wp5 --> wp6["WP6 tray and menu view model"]
    wp5 --> wp7["WP7 autostart, README runbook, llms.txt"]
    wp5 --> wp8["WP8 e2e suite, goreleaser and release workflow, justfile"]
    wp6 --> wp9["WP9 smoke and parity gate with the real model"]
    wp7 --> wp9
    wp8 --> wp9
```

One commit per work package, conventional commits, no AI attribution.

Gates:

1. `just check` green (vet, tests, `-race` on `internal/embedder`).
2. `just e2e` green.
3. `CGO_ENABLED=0 GOOS=linux go build ./cmd/embedder`, `CGO_ENABLED=0 GOOS=darwin go build ./cmd/embedder` and the cgo build with `-tags production` on the Mac all succeed.
4. `goreleaser check` and `goreleaser release --snapshot --clean --skip=publish` with a dummy file in `dist-extra/`: the `multi` archives contain only `multi`, both Linux `embedder` archives contain an executable named `embedder`, `checksums.txt` lists the extra file.
5. `just embedder-smoke` and both parity runs of section 13.4.
6. Seen by hand on the Mac with the production-tagged tray build, stated as seen or not seen in the report:
   - tray icon in all three states, both mode items, model switch, the error line after a forced failed load;
   - clicking through the menu while a reindex runs: no crash, check marks follow the status, the menu still responds afterwards;
   - Quit exits 0 and is not restarted by launchd; `launchctl bootout` exits 0; logging out of the macOS session stops the worker;
   - a startup failure (occupied port) exits 1, is restarted every 30 s and logged; a server failure while the tray is up exits 1;
   - restart and orphan cleanup after `kill -9`; autostart after logout and login.

## 15. Pointing DeepThought at it (not applied by this task)

Per machine, in `~/.config/multi/config.yaml`, so machines without `embedder` keep working from the shared `brain.yaml`. All four fields are non-empty, so each replaces the brain's value, the qwen3 `query_prefix` included:

```yaml
brains:
  - name: deep-thought
    path: /Users/mapa/vaults/deep-thought
    embeddings:
      base_url: http://127.0.0.1:7171/v1
      model: voyage-4-nano
      query_prefix: "Represent the query for retrieving supporting documents: "
      doc_prefix: "Represent the document for retrieval: "
```

Then, at once, `multi --brain deep-thought reindex` (with `--brain`: a bare `multi reindex` follows the directory's scope and may rebuild another brain). The model name differs from the stored one, so the index is rebuilt in full, about 100 s for 3300 notes at 33 docs/s.

Four cautions before switching; they describe how multi works today, none is changed by this task:

- **Do the reindex right after the config change and check that it finished.** Between the two, `multi similar` and `multi explore` embed queries with the new model and compare them with the old 2560-dimension vectors; `nearest` in `internal/brain/embed.go` does not check which model an index was built with, so the results are meaningless until the rebuild is done. If the reindex fails, put the old block back.
- **Check for an inherited `api_key_env`** in three places: the brain's `brain.yaml`, the top-level `embeddings:` block of `~/.config/multi/config.yaml`, and the brain's own entry there. An override cannot clear a field, so a key named anywhere would be sent as a bearer token to whatever listens on port 7171. DeepThought's `brain.yaml` sets none. If one is set, remove it where it is set before pointing the brain at a local server.
- The LaunchAgent `de.mxcd.multi-reindex` runs every hour over all brains. A run embeds only when a note changed, but on a working day one usually did, so with a one-hour idle timeout the model will stay loaded through the day and unload at night. With a 0.5 s load and 1.0 GB loaded that costs little either way.
- A vector goes from 2560 to 2048 dimensions, so the index file shrinks slightly.

The same two prefixes and `base_url: http://localhost:11434/v1` with the model name of the Ollama pull are the whole of option A in question 1.

Spotted in multi and not touched: `nearest` should refuse an index whose model differs from the configured one, and an override should be able to clear `api_key_env`. Both belong in multi's `TODO.md`.

## 16. Open questions for MaPa

1. **Build `embedder` at all?** The order assumed Ollama cannot run voyage-4-nano. It can since October 2026: the spike ran MongoDB's official Q8_0 GGUF in the installed Ollama 0.40.16 with the same quality (0.9405 EN / 0.9454 DE) and speed (33 docs/s) as the planned server. Option A, Ollama only: `ollama pull hf.co/MongoDB/voyage-4-nano-GGUF:Q8_0`, a Modelfile with `num_ctx 8192` and `num_batch 8192` (the repo default of 32768 reserves about 6 GB), the two prefixes in multi's config, reindex. No code, done in minutes. Missing: the tray, the one-hour and keep toggle (Ollama unloads after 5 minutes by default and reloads in 0.5 s, steered only by the global `OLLAMA_KEEP_ALIVE`), NFC normalisation, the check for invalid vectors. Option B, build `embedder` as planned here: all of the above, a standalone embedding server for multi users without Ollama, at the price of this implementation and two pins to maintain. Recommendation: switch DeepThought through Ollama now and build `embedder` only if the tray and a multi-owned runtime are wanted for their own sake; the plan is ready for that case.
2. **Nemotron-3-Embed-8B is not in the first registry.** The order named it as a model the selection should cover. Only community Q-quant GGUF files exist (8.5 GB for Q8_0), none verified, and it embeds 2.5 docs/s. Adding it needs a download and a 20-minute parity run. Recommendation: leave it out until someone wants it.
3. **The benchmark record is wrong in three places** and should be corrected by whoever owns them: `~/.riker/out/embed-bench/README.md` and `results.md` (0.962, R@1 0.94, "no Ollama/GGUF"), and the two DeepThought notes `local-embedding-benchmark-on-deepthought-notes-...` and `mapa-17-12-2026-build-a-dedicated-voyage-4-nano-embedding-server-...`. Correct values are in sections 1 and 2. `bench.py` should refuse NaN vectors and load sentence-transformers models in fp32. The planner changed none of them.

## 17. Risks

1. **Tray process model.** A windowless Wails v3 alpha application owns the main goroutine while two HTTP servers, the Supervisor and a child process shut down in order, and the process must leave through `os.Exit` after cleanup because Wails' own quit never returns. During a logout `ShouldQuit` blocks Cocoa's main thread until cleanup is done; whether macOS grants the full 28 s there before it kills the process is not verified, and the worker would then be removed at the next start. If Wails insists on an asset handler without windows, pass an empty `fstest.MapFS`. Gate 6 is the only test of all this.
2. **Supervisor concurrency.** Queue order across models, operations advanced by events, the abandon handshake, the single attempt: this is where a deadlock or a leaked child would live. The single-owner loop and the named sequences of 13.1 under `-race` are the guard; no state may be touched outside the loop, and the loop must never wait on itself.
3. **Silent text changes.** The value of the whole binary is that vectors equal the reference. Prompt, NFC, truncation and special tokens are four places to get it subtly wrong without any error. The two parity runs in 13.4 are the only tests that see it; they are not optional.
4. **Pins age.** llama.cpp releases several builds a day and prunes nothing so far, but community GGUF repositories (harrier, Nemotron) can disappear. The digest check turns that into a clear load error; `EMBEDDER_ARTIFACT_MIRROR` is the way out.
5. **Release wiring.** `binary`, `archives.ids`, `extra_files`, the `production` tag and the job order are easy to get almost right; gate 4 exists for that. The first real tag is the first true test of the macOS job.
6. **Unsigned binary.** A browser download of the release archive is quarantined on macOS. Documented, not solved; notarisation is out of scope.

## 18. Review record

Three adversarial Codex rounds on 17.12.2026 (gpt-6.3-astra, high effort, through the vibemon server pool), each ending in REJECT:

| round | blockers | majors | minors | what changed afterwards |
|---|---|---|---|---|
| 1 | 11 | 28 | 1 | the change to multi was cut; loopback only, no API key; home lock; Supervisor rules rewritten; truncation by counted prefix; vector checks; download, unpack and manifest rules; public and local errors; tray menu built once; escaped unit rendering; two-context shutdown; build-tagged fixture registry; config library pinned |
| 2 | 11 | 18 | 1 | one attempt at a time, awaited when cancelled; no forced lease retirement; operations with their own status snapshot; abandon exempt from the caller's context; base64 from the worker with index check; child working directory and environment; record before spawn; per-request deadlines after admission; forced close at the shutdown deadline; `os.Exit` after cleanup in tray builds; plain menu items and one painter; Wails `production` tag; separate systemd renderers |
| 3 | 7 | 14 | 0 | `/tokenize` envelope; stopping operations interrupt a waiting load; `ShouldQuit` blocks instead of vetoing; failed stale cleanup fails startup; no byte pre-cut, a 1 MiB input limit instead; `:` prefix in `ExecStart`; smoke sizes; a failed attempt answers every waiter; one deadline per lease; operation abandonment; `RuntimeInstall`; stricter worker identity; fixed socket root; warm-up validated; 500 for a failed save; early rejections close the connection; fake diagnostics and fault timing; one exit coordinator; Open log only for the LaunchAgent's file; `parity.py` scoped to voyage-4-nano |

Every blocker and major was taken into the plan, with one exception stated in section 7.5 (authenticating the unpacked runtime against the pinned archive on every launch). The changes after round 3 were not reviewed again; the brief ends the loop after three rounds. The round files are in `~/.riker/out/embed-server/` (`embed-server-codex-round1.md` to `round3.md`), not in the repo.
