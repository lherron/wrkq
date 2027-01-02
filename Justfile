set shell := ["bash", "-cu"]

# Go build tags for the local build; single source in scripts/go-tags.sh.
go_tags := `scripts/go-tags.sh`

# Each top-level recipe run posts run.settled to the wrkq project timeline
# through the `just` shim this repo installs (`wrkp info`).
# wrkp: run.settled

# Default task
default:
  @just info
  @just --list

# Project information
info:
  @echo "Current Project: wrkq"
  @echo "Description: Task management CLI and library for agent work queues"
  @echo "Stack:       Go with SQLite"
  @echo ""
  @echo "Key commands:"
  @echo "  just build     - Build wrkq, wrkf, wrkqadm, wrkqd binaries"
  @echo "  just install   - Publish binaries + @wrkq/client (refuses a dirty"
  @echo "                   worktree; override with allow-dirty=1)"
  @echo "  just test      - Run Go tests"
  @echo "  just lint      - Run golangci-lint"
  @echo "  just verify    - Run lint + test"

# --- Database tasks ---

# Seed development data
db-seed-dev:
  node scripts/db-seed.mjs --dir db/seeds/dev

# Seed test data (requires --allow-remote flag for safety)
db-seed-test url:
  node scripts/db-seed.mjs --dir db/seeds/test --url "{{url}}" --allow-remote

# Generate baseline schema from current database
db-baseline:
  node scripts/db-baseline.mjs --out db/baseline.sql

# Reset database (drop all tables and re-migrate)
db-reset:
  #!/usr/bin/env bash
  set -euo pipefail
  echo "⚠️  This will DROP all tables and re-run migrations!"
  read -p "Are you sure? [y/N] " -n 1 -r
  echo
  if [[ $REPLY =~ ^[Yy]$ ]]; then
    node scripts/db-reset.mjs --dir db/migrations
  else
    echo "Cancelled."
  fi

# --- CLI tasks (Golang) ---

# Build shipped CLI binaries (wrkq, wrkf, wrkc, wrkp, wrkqadm, wrkqd)
build:
  #!/usr/bin/env bash
  set -euo pipefail
  echo "Building wrkq, wrkf, wrkc, wrkp, wrkqadm, and wrkqd binaries..."
  rm -f bin/wrkq-rpccli bin/wrkq-legacy
  LDFLAGS="$(scripts/ldflags.sh)"
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkq ./cmd/wrkq
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkf ./cmd/wrkf
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkc ./cmd/wrkc
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkp ./cmd/wrkp
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkqadm ./cmd/wrkqadm
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkqd ./cmd/wrkqd

# Build the portable, CGO-free, REMOTE-ONLY wrkq and wrkf clients (T-07090,
# T-07092).
#
# This is the second build product: it links no SQLite driver, needs no cgo
# toolchain, and cross-compiles to any Go target. It speaks rpc:// only and
# refuses a local database locator. For local-file operation use `just build`,
# which carries the wrkq_local tag.
#
#   just build-portable                  # host platform
#   just build-portable windows amd64
#   just build-portable linux arm64
build-portable goos="" goarch="":
  #!/usr/bin/env bash
  set -euo pipefail
  target_os="{{goos}}"; target_arch="{{goarch}}"
  target_os="${target_os:-$(go env GOHOSTOS)}"
  target_arch="${target_arch:-$(go env GOHOSTARCH)}"
  ext=""; [ "$target_os" = "windows" ] && ext=".exe"
  mkdir -p dist/portable
  LDFLAGS="$(scripts/ldflags.sh)"
  for bin in wrkq wrkf; do
    out="dist/portable/${bin}-${target_os}-${target_arch}${ext}"
    CGO_ENABLED=0 GOOS="$target_os" GOARCH="$target_arch" \
      go build -ldflags "$LDFLAGS" -o "$out" ./cmd/$bin
    # Fail loudly if the cgo/server dependency ever regrows: a portable binary
    # that silently linked SQLite would stop cross-compiling on the next target.
    if CGO_ENABLED=0 GOOS="$target_os" GOARCH="$target_arch" go list -deps ./cmd/$bin \
       | grep -qE 'sqlite|wrkq/internal/(db|store|search|wrkqd)$'; then
      echo "✗ portable $bin linked durable local state; see internal/{rpccli,wrkfcli}/portable_importguard_test.go" >&2
      exit 1
    fi
    echo "✓ $out ($(du -h "$out" | cut -f1 | tr -d ' '), remote-only)"
  done

# Install the portable wrkq.exe on a Windows node over ssh (default: alphawin).
# Windows clients don't self-update, so run this from max3 at each wrkq release.
# Windows won't overwrite a running exe, so the old one is renamed aside first;
# leftovers from earlier runs are deleted when nothing holds them.
#   just install-windows-client            # alphawin
#   just install-windows-client otherbox
install-windows-client host="alphawin":
  #!/usr/bin/env bash
  set -euo pipefail
  just build-portable windows amd64
  want="$(git rev-parse --short=7 HEAD)"
  # Defender on alphawin excludes the path wrkq.exe and nothing else, so the new
  # build is copied straight to that name, never to a staging name beside it.
  ssh "{{host}}" '$ErrorActionPreference="Stop"; Set-Location "$HOME\.local\bin";
    if (Test-Path wrkq.exe) { Move-Item wrkq.exe ("wrkq.exe.old-" + [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()) }'
  got=""
  if scp -q dist/portable/wrkq-windows-amd64.exe "{{host}}:.local/bin/wrkq.exe"; then
    got="$(ssh "{{host}}" '(& "$HOME\.local\bin\wrkq.exe" version --json | ConvertFrom-Json).commit' 2>/dev/null | tr -d '\r' | tail -1)" || true
  fi
  if [ "${got:0:7}" != "$want" ]; then
    echo "✗ {{host}} reports wrkq ${got:-?}, expected $want; the previous binary, if Defender left it, is wrkq.exe.old-*" >&2
    exit 1
  fi
  # A copy still held by a running process stays until the next install.
  ssh "{{host}}" 'Get-ChildItem "$HOME\.local\bin\wrkq.exe.old-*" -ErrorAction SilentlyContinue | Remove-Item -ErrorAction SilentlyContinue; exit 0'
  echo "✓ {{host}}: ~/.local/bin/wrkq.exe at $got"

# Build the portable client for every target we ship to
build-portable-all:
  #!/usr/bin/env bash
  set -euo pipefail
  for target in "windows amd64" "linux amd64" "linux arm64" "darwin arm64"; do
    just build-portable $target
  done

# Conservative no-network check for agents/CI sandboxes
agent-check:
  scripts/agent-check.sh

# Compile packages only with vendored deps, no network, and conservative parallelism
agent-compile:
  GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOFLAGS='-mod=vendor -p=1' CGO_CFLAGS='-O0 -g0' \
    go test -tags "{{go_tags}}" -run '^$' ./...

# Build all binaries with vendored deps, no network, and conservative parallelism
agent-build:
  #!/usr/bin/env bash
  set -euo pipefail
  mkdir -p bin
  LDFLAGS="$(scripts/ldflags.sh)"
  export GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOFLAGS='-mod=vendor -p=1' CGO_CFLAGS='-O0 -g0'
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkq ./cmd/wrkq
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkf ./cmd/wrkf
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkc ./cmd/wrkc
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkp ./cmd/wrkp
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkqadm ./cmd/wrkqadm
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkqd ./cmd/wrkqd

# Run the wrkq CLI
run *args:
  go run ./cmd/wrkq {{args}}

# Find source entry points for a topic
find-entry-points topic:
  @go run ./cmd/find-entry-points --root . "{{topic}}"

# Explain source area exports and import relationships
explain-area path:
  @go run ./cmd/explain-area --root . "{{path}}"

# Run the wrkqadm CLI
wrkqadm-run *args:
  go run ./cmd/wrkqadm {{args}}

# Run CLI tests with coverage
test-coverage:
  go test -tags "{{go_tags}}" -v -coverprofile=coverage.out ./...
  go tool cover -html=coverage.out -o coverage.html

# Install CLI binaries to ~/.local/bin and, on producer nodes, publish @wrkq/client.
#
#   just install                  # clean worktree required
#   just install no-sync=1        # skip syncing downstream repos on a producer node
#   just install allow-dirty=1    # install over uncommitted tracked changes
#
# Options are parsed here rather than declared as recipe parameters because just
# binds `name=value` after a recipe name POSITIONALLY, not by name: with two
# parameters, `just install allow-dirty=1` would silently land in the first one
# and the flag would do nothing. Parsing the pairs ourselves keeps every option
# order-independent and makes a typo an error instead of a no-op.
install *flags:
  #!/usr/bin/env bash
  set -euo pipefail
  allow_dirty=""
  no_sync=""
  install_armed=""
  dirty=""
  for flag in {{flags}} ""; do
    [ -n "$flag" ] || continue
    case "$flag" in
      allow-dirty=*) allow_dirty="${flag#allow-dirty=}" ;;
      no-sync=*)     no_sync="${flag#no-sync=}" ;;
      *)
        echo "install: unknown option '$flag'" >&2
        echo "         want: just install [no-sync=1] [allow-dirty=1]" >&2
        exit 2
        ;;
    esac
  done
  # DIRTY-TREE GUARD (T-07631). `just install` publishes whatever is on disk:
  # binaries to ~/.local/bin, and on a producer node @wrkq/client to the local
  # registry every downstream repo then syncs from. Several implementation seats
  # share this worktree, so an uncommitted tracked edit that rides along is often
  # a *different* seat's half-finished fix — and once published, nothing records
  # what actually shipped. Refuse before `just build`, so a refused install
  # leaves the tree exactly as it found it.
  #
  # Untracked files are ignored: scratch files are not published. One tracked
  # path is excluded because `just install` writes it itself —
  # packages/client/bun.lock, rewritten by the `bun install` inside
  # client-publish-dev. Without the exclusion a successful install could arm the
  # guard against the next one over churn nobody authored.
  if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    dirty="$(git status --porcelain --untracked-files=no -- . ':(exclude)packages/client/bun.lock')"
    if [ -n "$dirty" ]; then
      if [ -z "$allow_dirty" ]; then
        {
          echo "✗ install refused: the worktree has uncommitted tracked changes."
          printf '%s\n' "$dirty" | sed 's/^/    /'
          echo ""
          echo "  just install publishes whatever is on disk. In a worktree several seats"
          echo "  share, the change that ships may not be yours."
          echo ""
          echo "  Commit (or stash) first, or install deliberately:"
          echo "    just install allow-dirty=1"
        } >&2
        exit 1
      fi
      echo "⚠️  allow-dirty=1: installing uncommitted tracked changes"
      printf '%s\n' "$dirty" | sed 's/^/    /'
      echo ""
    fi
  fi
  just build
  echo "Installing to ~/.local/bin/..."
  mkdir -p ~/.local/bin
  # Remove old binaries first to avoid crashes when overwriting running binaries
  # Replace wrkqd by remove-then-copy. Overwriting in place kills handoff with OS_REASON_CODESIGNING.
  rm -f ~/.local/bin/wrkq ~/.local/bin/wrkf ~/.local/bin/wrkc ~/.local/bin/wrkp ~/.local/bin/wrkqadm ~/.local/bin/wrkqd ~/.local/bin/wrkq-rpccli
  cp bin/wrkq ~/.local/bin/wrkq
  cp bin/wrkf ~/.local/bin/wrkf
  cp bin/wrkc ~/.local/bin/wrkc
  cp bin/wrkp ~/.local/bin/wrkp
  cp bin/wrkqadm ~/.local/bin/wrkqadm
  cp bin/wrkqd ~/.local/bin/wrkqd
  chmod +x ~/.local/bin/wrkq
  chmod +x ~/.local/bin/wrkf
  chmod +x ~/.local/bin/wrkc
  chmod +x ~/.local/bin/wrkp
  chmod +x ~/.local/bin/wrkqadm
  chmod +x ~/.local/bin/wrkqd
  if [ -n "$dirty" ]; then
    echo "Skipping wrkq client staging for the dirty build"
  else
    bash scripts/stage-wrkq-client.sh
  fi
  # launchd runs wrkqd from this fixed path; a stable signature keeps its TCC
  # grants across rebuilds (T-12226). A signing failure is reported but does not
  # stop the install: the ad-hoc binary still runs.
  bash scripts/codesign-local.sh ~/.local/bin/wrkqd com.praesidium.wrkqd || true
  # The just shim hands every `just` to `wrkp just`, which posts run.settled
  # for justfiles that opt in (`wrkp info`) and otherwise execs the real
  # just (T-08917). ~/.local/bin must precede the real just on PATH.
  rm -f ~/.local/bin/just
  cp tools/just/just ~/.local/bin/just
  chmod +x ~/.local/bin/just
  echo "✓ Installed to ~/.local/bin/wrkq"
  echo "✓ Installed to ~/.local/bin/wrkf"
  echo "✓ Installed to ~/.local/bin/wrkc"
  echo "✓ Installed to ~/.local/bin/wrkp"
  echo "✓ Installed to ~/.local/bin/wrkqadm"
  echo "✓ Installed to ~/.local/bin/wrkqd"
  echo "✓ Installed just shim to ~/.local/bin/just (real just: $(WRKP_JUST_BIN= ~/.local/bin/just --version 2>&1 | head -1))"
  echo ""
  if [[ ":$PATH:" != *":$HOME/.local/bin:"* ]]; then
    echo "⚠️  Add ~/.local/bin to your PATH:"
    echo "   export PATH=\"\$HOME/.local/bin:\$PATH\""
    echo ""
  fi
  echo "✓ Run 'wrkq version', 'wrkf --help', 'wrkc info', 'wrkp info', 'wrkqadm version', and 'wrkqd --help' to verify"
  echo ""
  # A rebuilt wrkqd carries a fresh adhoc cdhash, so a launchd job still running
  # the previous image is armed to die on its next respawn (keepalive, crash,
  # reboot, anyone's restart) with OS_REASON_CODESIGNING. Say so at install time:
  # the operator who installs and the one who trips the respawn are often
  # different people, hours apart.
  if [ "$(uname -s)" = "Darwin" ]; then
    label="${WRKQ_LAUNCHD_LABEL:-com.praesidium.wrkq-server}"
    job_print="$(launchctl print "gui/$(id -u)/$label" 2>/dev/null || true)"
    job_pid="$(printf '%s\n' "$job_print" | awk -F'= ' '/^\tpid = /{print $2}')"
    job_program="$(printf '%s\n' "$job_print" | awk -F'= ' '/^\tprogram = /{print $2}')"
    if [ -n "$job_pid" ] && [ -n "$job_program" ]; then
      disk_hash="$(codesign -dvvv "$job_program" 2>&1 | awk -F= '/^CDHash=/{print $2}')"
      live_hash="$(codesign -dvvv "+$job_pid" 2>&1 | awk -F= '/^CDHash=/{print $2}')"
      if [ -n "$disk_hash" ] && [ -n "$live_hash" ] && [ "$disk_hash" != "$live_hash" ]; then
        echo "⚠️  launchd job $label (pid $job_pid) is still running the previous $job_program."
        echo "    installed ${disk_hash:0:12} != running ${live_hash:0:12} — its next respawn will be SIGKILLed."
        # T-07649: an install that stops here leaves the daemon armed to die, and a
        # restart run BEFORE the install is silently self-defeating (it boots the
        # old image, then the copy lands underneath it). So the install finishes
        # the job itself — unless the new binary carries a migration the live
        # database has not applied, in which case the restarted daemon would
        # refuse to start (exit 1: requires migration) and launchd would respawn
        # into the same failure. Then the order is install → migrate → restart,
        # and a human takes the middle step with a database backup in hand.
        #
        # The database is the JOB's (T-08927): its --db argument or its own
        # environment, resolved by scripts/resolve-job-db.sh. Never the caller's
        # shell WRKQ_DB_PATH, which on mini names a stub. Every outcome that is
        # not a clean restart leaves the daemon armed, so it sets install_armed and
        # the recipe exits non-zero once the rest of the install has run.
        armed_msg="    The daemon stays ARMED: its next respawn will be SIGKILLed until it is restarted on the new image."
        # Never migrate under a serving daemon: 000069 corrupted the canonical store that way (T-10158).
        offline_mig="launchctl bootout gui/$(id -u)/$label  (wait until launchctl print fails)  &&  wrkqadm --db DB migrate  &&  launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/$label.plist  &&  wrkq server health"
        if ! job_db="$(printf '%s\n' "$job_print" | bash scripts/resolve-job-db.sh 2>&1)"; then
          echo "    ✗ NOT restarting: could not resolve the job's database ($job_db)."
          echo "$armed_msg"
          echo "    Resolve the DB by hand from:  launchctl print gui/$(id -u)/$label"
          echo "    then:  wrkqadm --db <path> migrate --dry-run; if pending, use the OFFLINE sequence:"
          echo "      ${offline_mig//DB/<path>}"
          echo ""
          install_armed="unresolved job database"
        elif [ ! -f "$job_db" ]; then
          echo "    ✗ NOT restarting: the job's database $job_db does not exist."
          echo "$armed_msg"
          echo "    Check the job with:  launchctl print gui/$(id -u)/$label"
          echo "    then, with the daemon stopped:  ${offline_mig//DB/<path>}"
          echo ""
          install_armed="job database $job_db missing"
        elif ! dry_run="$(~/.local/bin/wrkqadm --db "$job_db" migrate --dry-run 2>&1)"; then
          echo "    ✗ NOT restarting: the pending-migration probe failed on $job_db:"
          printf '%s\n' "$dry_run" | sed 's/^/      /'
          echo "$armed_msg"
          echo "    Fix that, then (daemon stopped):  ${offline_mig//DB/$job_db}"
          echo ""
          install_armed="migration probe failed on $job_db"
        elif pending="$(printf '%s\n' "$dry_run" | awk '/^Total: [1-9]/{print}')" && [ -n "$pending" ]; then
          echo "    ✗ NOT restarting: the new wrkqd carries a migration $job_db has not applied ($pending)."
          echo "    An unmigrated daemon exits 1 on start and launchd respawns into the same failure."
          echo "$armed_msg"
          echo "    Back up $job_db, then migrate OFFLINE (never under the serving daemon):"
          echo "      ${offline_mig//DB/$job_db}"
          echo ""
          install_armed="pending migrations on $job_db"
        elif ! printf '%s\n' "$dry_run" | grep -q '^No pending migrations'; then
          echo "    ✗ NOT restarting: unrecognized migration probe output for $job_db:"
          printf '%s\n' "$dry_run" | sed 's/^/      /'
          echo "$armed_msg"
          echo "    Check by hand with the daemon offline:  ${offline_mig//DB/$job_db}"
          echo ""
          install_armed="unrecognized migration probe output for $job_db"
        else
          echo "    No pending migrations on $job_db — restarting the job now so the install lands live."
          if ~/.local/bin/wrkq server restart; then
            echo "✓ wrkqd restarted on the installed image"
          else
            echo "❌ wrkq server restart FAILED — the daemon may be down or armed; run 'wrkq server health' now"
            exit 1
          fi
          echo ""
        fi
      fi
    fi
  fi
  node_role="$(bash scripts/resolve-node-role.sh)"
  if [ "$node_role" = "producer" ]; then
    just client-publish-dev
    if [ -z "$no_sync" ]; then
      just sync-downstream
    else
      echo "[install] skipping downstream sync (no-sync=1)"
    fi
  else
    echo "[install] consumer node role; skipping client publish and downstream sync"
  fi
  if [ -n "$install_armed" ]; then
    echo "✗ install finished but wrkqd was NOT restarted ($install_armed); see the remediation above." >&2
    exit 1
  fi

# Sync downstream repos that consume @wrkq/client from local Verdaccio.
sync-downstream:
  bun scripts/sync-downstream.ts

# Validate the downstream consumer inventory and fail-closed sync driver.
sync-downstream-test:
  bun test test/sync-downstream.test.ts

# Covers the launchd-install/uninstall recipes and overwrite guard (T-08044, T-10825) too.

# Validate the launchd job database resolver behind just install's restart probe (T-08927)
install-probe-test:
  bun test test/t08927_install_job_db.test.ts test/t08044_install_launchd_guard.test.ts test/t10825_launchd_recipes.test.ts

# global/launchd-jobs §2. Each copy goes through the T-08044 guard: a differing
# installed plist (on mini, the canonical tailnet wrkqd, which this repo's
# loopback dev plist would downgrade) refuses unless --force. Name jobs by label
# or short name (`just launchd-install llama-server`) to install only those;
# an unknown name refuses. Reload is bootout + bootstrap, never kickstart -k.
# llama-server (dense embeddings for search) answers curl http://127.0.0.1:18480/health.

# Copy, adopt and bootstrap shared launchd/ jobs; pass --force or job names (macOS)
launchd-install *args:
  #!/usr/bin/env bash
  set -euo pipefail
  force=""
  jobs=()
  for arg in {{args}}; do
    case "$arg" in
      --force) force="--force" ;;
      -*) echo "launchd-install: unknown flag $arg" >&2; exit 2 ;;
      *) jobs+=("$arg") ;;
    esac
  done
  srcs="$(bash scripts/launchd-jobs.sh "${jobs[@]+"${jobs[@]}"}")"
  # launchd does not create StandardOutPath/StandardErrorPath directories (logging.md L1).
  mkdir -p "$HOME/Library/LaunchAgents" "$HOME/praesidium/var/logs/wrkq"
  while IFS= read -r src; do
    dst="$HOME/Library/LaunchAgents/$(basename "$src")"
    LAUNCHD_INSTALL_OVERRIDE="just launchd-install --force $(basename "$src" .plist)" bash scripts/launchd-install.sh "$src" "$dst" $force
    if command -v praesidium-adopt >/dev/null; then praesidium-adopt "$dst"; fi
    launchctl bootout "gui/$(id -u)" "$dst" 2>/dev/null || true
    # bootout can return before launchd releases the label; bootstrap then fails with error 5.
    for attempt in 1 2 3 4 5; do
      launchctl bootstrap "gui/$(id -u)" "$dst" && break
      [ "$attempt" = 5 ] && { echo "✗ launchctl bootstrap $dst failed after $attempt attempts" >&2; exit 1; }
      sleep "${LAUNCHD_BOOTSTRAP_RETRY_SLEEP:-2}"
    done
    echo "✓ Bootstrapped $(basename "$src" .plist)"
  done <<<"$srcs"

# Same T-08044 guard: an installed copy that differs from the repo plist (mini's
# canonical wrkqd) is not this repo's job to remove, so it refuses unless --force.

# Boot out and remove installed shared launchd/ jobs; pass --force or job names (macOS)
launchd-uninstall *args:
  #!/usr/bin/env bash
  set -euo pipefail
  force=""
  jobs=()
  for arg in {{args}}; do
    case "$arg" in
      --force) force=1 ;;
      -*) echo "launchd-uninstall: unknown flag $arg" >&2; exit 2 ;;
      *) jobs+=("$arg") ;;
    esac
  done
  srcs="$(bash scripts/launchd-jobs.sh "${jobs[@]+"${jobs[@]}"}")"
  while IFS= read -r src; do
    dst="$HOME/Library/LaunchAgents/$(basename "$src")"
    if [ -z "$force" ]; then
      LAUNCHD_INSTALL_OVERRIDE="just launchd-uninstall --force $(basename "$src" .plist)" bash scripts/launchd-install.sh "$src" "$dst" --check
    fi
    launchctl bootout "gui/$(id -u)" "$dst" 2>/dev/null || true
    rm -f "$dst"
    echo "✓ Removed $(basename "$src" .plist)"
  done <<<"$srcs"

# Install CLI binaries to /usr/local/bin (requires sudo - run manually)
install-system:
  #!/usr/bin/env bash
  set -euo pipefail
  echo "Building wrkq binaries..."
  LDFLAGS="$(scripts/ldflags.sh)"
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkq ./cmd/wrkq
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkf ./cmd/wrkf
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkc ./cmd/wrkc
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkp ./cmd/wrkp
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkqadm ./cmd/wrkqadm
  go build -tags "{{go_tags}}" -ldflags "$LDFLAGS" -o bin/wrkqd ./cmd/wrkqd
  echo "Installing to /usr/local/bin/wrkq (requires sudo)..."
  # Remove old binary first to avoid crashes when overwriting running binaries
  sudo rm -f /usr/local/bin/wrkq
  sudo rm -f /usr/local/bin/wrkf
  sudo rm -f /usr/local/bin/wrkp
  sudo rm -f /usr/local/bin/wrkqadm
  sudo rm -f /usr/local/bin/wrkqd
  sudo cp bin/wrkq /usr/local/bin/wrkq
  sudo cp bin/wrkf /usr/local/bin/wrkf
  sudo cp bin/wrkp /usr/local/bin/wrkp
  sudo cp bin/wrkqadm /usr/local/bin/wrkqadm
  sudo cp bin/wrkqd /usr/local/bin/wrkqd
  sudo chmod +x /usr/local/bin/wrkq
  sudo chmod +x /usr/local/bin/wrkf
  sudo chmod +x /usr/local/bin/wrkp
  sudo chmod +x /usr/local/bin/wrkqadm
  sudo chmod +x /usr/local/bin/wrkqd
  echo "✓ Installed to /usr/local/bin/wrkq"
  echo "✓ Installed to /usr/local/bin/wrkf"
  echo "✓ Installed to /usr/local/bin/wrkp"
  echo "✓ Installed to /usr/local/bin/wrkqadm"
  echo "✓ Installed to /usr/local/bin/wrkqd"
  echo "✓ Run 'wrkq --version' to verify"

# Upgrade the wrkq client on thestill (Lance's laptop): a client-only node with
# no wrkqd and no build toolchain in its ssh PATH. Copies this node's installed
# ~/.local/bin/wrkq (darwin/arm64), keeps the previous copy as wrkq.bak, and
# proves the new one talks to the canonical wrkqd. Run `just install` here first
# if this node is behind.
install-thestill host="thestill":
  #!/usr/bin/env bash
  set -euo pipefail
  src="$HOME/.local/bin/wrkq"
  [ -x "$src" ] || { echo "✗ $src missing; run 'just install' first" >&2; exit 1; }
  echo "Copying $("$src" version --json | grep '"commit"' | tr -d ' ,') to {{host}}..."
  scp -q "$src" "{{host}}:.local/bin/wrkq.new"
  ssh "{{host}}" 'cd ~/.local/bin && { [ ! -e wrkq ] || cp -p wrkq wrkq.bak; } && mv wrkq.new wrkq'
  # The login shell supplies PATH; a plain ssh shell does not see ~/.local/bin.
  ssh "{{host}}" 'zsh -lic "wrkq version --json | grep \"\\\"commit\\\"\" && wrkq tree --project wrkq >/dev/null"'
  echo "✓ {{host}} wrkq upgraded and reaches wrkqd"

# Uninstall CLI binaries from ~/.local/bin
uninstall:
  #!/usr/bin/env bash
  set -euo pipefail
  UNINSTALLED=0
  if [ -f ~/.local/bin/wrkq ]; then
    echo "Removing ~/.local/bin/wrkq..."
    rm ~/.local/bin/wrkq
    echo "✓ Uninstalled wrkq from ~/.local/bin"
    UNINSTALLED=1
  fi
  if [ -f ~/.local/bin/wrkf ]; then
    echo "Removing ~/.local/bin/wrkf..."
    rm ~/.local/bin/wrkf
    echo "✓ Uninstalled wrkf from ~/.local/bin"
    UNINSTALLED=1
  fi
  if [ -f ~/.local/bin/wrkqadm ]; then
    echo "Removing ~/.local/bin/wrkqadm..."
    rm ~/.local/bin/wrkqadm
    echo "✓ Uninstalled wrkqadm from ~/.local/bin"
    UNINSTALLED=1
  fi
  if [ -f ~/.local/bin/wrkqd ]; then
    echo "Removing ~/.local/bin/wrkqd..."
    rm ~/.local/bin/wrkqd
    echo "✓ Uninstalled wrkqd from ~/.local/bin"
    UNINSTALLED=1
  fi
  if [ -f /usr/local/bin/wrkq ]; then
    echo "Removing /usr/local/bin/wrkq (requires sudo)..."
    sudo rm /usr/local/bin/wrkq
    echo "✓ Uninstalled wrkq from /usr/local/bin"
    UNINSTALLED=1
  fi
  if [ -f /usr/local/bin/wrkf ]; then
    echo "Removing /usr/local/bin/wrkf (requires sudo)..."
    sudo rm /usr/local/bin/wrkf
    echo "✓ Uninstalled wrkf from /usr/local/bin"
    UNINSTALLED=1
  fi
  if [ -f /usr/local/bin/wrkqadm ]; then
    echo "Removing /usr/local/bin/wrkqadm (requires sudo)..."
    sudo rm /usr/local/bin/wrkqadm
    echo "✓ Uninstalled wrkqadm from /usr/local/bin"
    UNINSTALLED=1
  fi
  if [ -f /usr/local/bin/wrkqd ]; then
    echo "Removing /usr/local/bin/wrkqd (requires sudo)..."
    sudo rm /usr/local/bin/wrkqd
    echo "✓ Uninstalled wrkqd from /usr/local/bin"
    UNINSTALLED=1
  fi
  if [ $UNINSTALLED -eq 0 ]; then
    echo "wrkq, wrkf, and wrkqadm are not installed"
  fi

# Format CLI code
fmt:
  go fmt ./...

# Lint all code (Go + JS/TS when available)
lint:
  @echo "Linting Golang code..."
  golangci-lint run
  @echo "✓ Golang linting complete"

# Fail on ungoverned nolint suppressions and report governed counts by rule
suppression-lint:
  go run ./cmd/suppression-lint --root . --exclude vendor --exclude testdata

# Fail on forbidden transitive Go layer-boundary imports and report governed exceptions
layer-boundary:
  go run ./cmd/layer-boundary --root . --exclude vendor --exclude testdata

# Fail on stale TDD-phase comments in first-party test files (rot sensor)
rot-sensor:
  go run ./cmd/rot-sensor --root .

# Fail on new wrkf.* RPC surfaces registered without test/smoke evidence or a governed ARCH-EXCEPTION
surface-guard:
  go run ./cmd/surface-guard --root .

# Fail on unreachable links and repo paths in router/canonical docs
doc-links:
  go run ./cmd/doc-link-check --root .

# Install tracked Git hooks into .git/hooks — only when ABSENT, never clobbering
hooks-install:
  #!/usr/bin/env bash
  set -euo pipefail
  # Git does not track .git/hooks, so a fresh clone has no hooks until this runs.
  # NON-CLOBBERING ON PURPOSE: an existing hook is left untouched. Bootstrapping
  # absence is not the same as overwriting divergence, and only the first is
  # safe to automate.
  hook_dir="$(git rev-parse --git-path hooks)"
  mkdir -p "$hook_dir"
  for name in pre-push post-commit; do
    hook="$hook_dir/$name"
    if [[ -e "$hook" ]]; then
      echo "hooks-install: .git/hooks/$name already present — left untouched"
      continue
    fi
    cp "tools/hooks/$name" "$hook"
    chmod +x "$hook"
    echo "hooks-install: installed .git/hooks/$name from tools/hooks/$name"
  done

# Emit machine-readable per-predicate verify evidence: json, ndjson, recipe, predicate_id, exit_code, diagnostic.
verify-evidence-summary format="":
  @: "json ndjson recipe predicate_id exit_code diagnostic"
  @node tools/verify-evidence-summary.mjs "{{format}}"

# Run all tests (Go + Node.js when available)
test:
  @echo "Running Golang tests..."
  go test -tags "{{go_tags}}" ./...
  @echo "✓ Golang tests complete"

# Copy the shared scope grammar fixture from the sibling agent-spaces checkout
# (contract: agent-spaces contracts/agent-scope/conformance/README.md). The
# scope conformance test fails while the copy differs from the sibling file.
sync-scope-fixture:
  cp ../agent-spaces/contracts/agent-scope/conformance/scope-cases.json internal/scope/testdata/scope-cases.json
  @echo "✓ internal/scope/testdata/scope-cases.json synced from ../agent-spaces"

# Run all tests with verbose logs
test-verbose:
  go test -v -tags "{{go_tags}}" ./...

# Verify code quality (suppression meta-lint + layer boundary + lint + test + rot sensor + surface guard + doc links + downstream sync + install probe + @wrkq/client unit+integration RPC)
verify summary="": suppression-lint layer-boundary lint test rot-sensor surface-guard doc-links sync-downstream-test install-probe-test verify-rpc
  @just verify-evidence-summary "{{summary}}"
  @echo "✓ All checks passed"

# Run the full slow backstop tier (verify [incl. RPC] + smoke + canonical adoption probe)
verify-full: verify smoke check-wrkf-adoption
  @echo "✓ Full verification passed"

# --- Documentation tasks ---

# Serve standalone HTML docs from docs/html
serve-docs port="8000" host="0.0.0.0":
  #!/usr/bin/env bash
  set -euo pipefail
  mkdir -p docs/html
  echo "Serving docs/html at http://{{host}}:{{port}}/"
  python3 -m http.server "{{port}}" --bind "{{host}}" --directory docs/html

# Run pre-commit checks
pre-commit: fmt lint test
  @echo "✓ Pre-commit checks passed"

# --- Clean tasks ---

# Clean Go build artifacts
clean:
  rm -rf bin/ coverage.out coverage.html

# Show project structure
tree:
  tree -I 'node_modules|dist|bin|coverage*|.git' -L 3

# Run quick smoke test (build + wrkqd + merge + wrkf smoke scripts)
smoke: build
  test/smoke-wrkqd.sh
  python3 test/smoke-migration-guard.py
  test/smoke-mergeadm.sh
  test/smoke-wrkf.sh
  test/smoke-wrkf-rpc.sh
  test/smoke-wrkf-wrkq-code-change.sh
  test/smoke-wrkf-adoption.sh
  test/smoke-wrkf-adoption-negative.sh
  @echo "✓ Smoke test passed"

# Probe the canonical wrkf adoption signal through the supported wrkf API.
# The durable canary selector can be overridden with WRKF_ADOPTION_TASK.
check-wrkf-adoption:
  scripts/check-wrkf-adoption.sh

# --- Environment lifecycle: env-up / env-down / e2e ---------------------------
#
# Roster convention (T-06887): env-up provisions everything the e2e suite needs
# from a fresh clone using only image substrate; env-down tears it down; e2e
# depends on env-up and runs the suite. The verbs are host-agnostic by design —
# the same three serve a laptop, CI, and the devbox container, so none of them
# may assume a host service, a shared database, or the network.
#
# WHY env-up STARTS NO DAEMON. Every test/smoke-*.sh script already owns its own
# environment: it mktemp's a private SQLite DB and, where it needs wrkqd, binds
# its own free port and reaps the process on exit. A long-lived wrkqd here would
# be provisioning something nothing consumes, and would add a shared-port flake
# to a suite that currently has none. So env-up does the two things the scripts
# genuinely cannot do for themselves — prove the substrate is present, and build
# the binaries they refuse to start without — plus a scratch DB for interactive
# poking. Projects whose suites DO need a live service should start it here, on
# a free port, recorded in the state dir. (Reference implementation for the
# roster; see T-06894.)

env_dir := justfile_directory() / "tmp/env"

# Provision the e2e environment (idempotent, self-healing, no host services)
env-up:
  #!/usr/bin/env bash
  set -euo pipefail
  echo "==> env-up: wrkq"

  # Substrate preflight. Failing here names the one missing tool, instead of
  # letting the seventh smoke script fail eight minutes in with a bare 127.
  missing=()
  for tool in go python3 jq curl; do
    command -v "$tool" >/dev/null 2>&1 || missing+=("$tool")
  done
  if (( ${#missing[@]} > 0 )); then
    echo "env-up: missing substrate: ${missing[*]}" >&2
    echo "        These are image/host substrate, not project env — wrkq does not vendor them." >&2
    echo "        go: build+test · python3: free-port helper and JSON parsing in smoke-wrkqd/smoke-wrkf-rpc" >&2
    echo "        jq: assertions in the wrkf smoke scripts · curl: wrkqd HTTP probes" >&2
    exit 1
  fi
  echo "  ok    substrate present: go python3 jq curl"

  # Self-healing: a crashed env-down can leave a half-written state dir behind,
  # so treat whatever is here as suspect and rebuild it rather than trusting it.
  mkdir -p "{{env_dir}}"
  rm -f "{{env_dir}}/wrkq.db" "{{env_dir}}/wrkq.db-wal" "{{env_dir}}/wrkq.db-shm"

  just build >/dev/null
  echo "  ok    built bin/{wrkq,wrkf,wrkqadm,wrkqd}"

  bin/wrkqadm --db "{{env_dir}}/wrkq.db" init >/dev/null
  echo "  ok    ephemeral store initialized at tmp/env/wrkq.db (scratch; the suite uses its own)"

  echo "==> env-up: ready — run 'just e2e'"

# Tear down the e2e environment (safe to run when nothing is up)
env-down:
  #!/usr/bin/env bash
  set -euo pipefail
  echo "==> env-down: wrkq"
  # Nothing long-lived is started by env-up, so teardown is the state dir alone.
  # Kept unconditional and non-failing: env-down must be safe to run twice, and
  # after a crash, without becoming the reason a room cannot clean up.
  if [[ -d "{{env_dir}}" ]]; then
    rm -rf "{{env_dir}}"
    echo "  ok    removed tmp/env"
  else
    echo "  ok    tmp/env already absent"
  fi
  echo "==> env-down: clean"

# Run the e2e suite (provisions its own environment first)
e2e: env-up
  #!/usr/bin/env bash
  set -euo pipefail
  echo "==> e2e: wrkq smoke suite"
  test/smoke-wrkqd.sh
  python3 test/smoke-migration-guard.py
  test/smoke-mergeadm.sh
  test/smoke-wrkf.sh
  test/smoke-wrkf-rpc.sh
  test/smoke-wrkf-wrkq-code-change.sh
  test/smoke-wrkf-adoption.sh
  test/smoke-wrkf-adoption-negative.sh
  echo "==> e2e: green"

# --- @wrkq/client TS package (not part of `just build`; published by `just install`) ---

# Install JS deps for the quarantined @wrkq/client package
client-install:
  cd packages/client && bun install

# Type-check + run @wrkq/client unit tests (fake transport; no binary needed)
# Depends on client-install: on a fresh clone packages/client/node_modules is
# absent, and `bun x tsc` auto-installs runtime deps only — it rewrites bun.lock
# and still leaves the @types/bun devDependency unresolved, so typecheck dies
# with TS2688 on every virgin clone (T-06894).
client-test: client-install
  cd packages/client && bun run typecheck && bun run test:unit

# Run @wrkq/client integration tests against repo-local binaries and isolated temp DBs.
# Verification must never mutate the installed CLI or publish the local client package.
client-integration: build client-install
  #!/usr/bin/env bash
  set -euo pipefail
  repo_root="$PWD"
  cd packages/client
  WRKQ_BIN="$repo_root/bin/wrkq" \
    WRKF_BIN="$repo_root/bin/wrkf" \
    WRKQADM_BIN="$repo_root/bin/wrkqadm" \
    WRKQD_BIN="$repo_root/bin/wrkqd" \
    bun run test:integration

# The ruled task guarantees run offline against a disposable daemon and SQLite store.
guarantee-gate: build
  python3 -B tools/guarantees/scratch.py

# Full RPC verification: repo-local Go build + TS unit + isolated integration
verify-rpc: client-test client-integration guarantee-gate
  @echo "✓ verify-rpc passed (@wrkq/client unit + integration green)"

# Build @wrkq/client dist (tsc → dist/{index,wrkq,wrkf,testing})
client-build: client-install
  cd packages/client && bun run build

# Publish @wrkq/client to local Verdaccio as a timestamped dev build
# (<base>-dev.YYYYMMDDHHMMSS) tagged latest — matches the agent-spaces convention.
client-publish-dev: client-build
  cd packages/client && bun scripts/publish-local-verdaccio.ts

# Validate packing of the timestamped dev build without publishing
client-publish-dev-dry-run: client-build
  cd packages/client && bun scripts/publish-local-verdaccio.ts --dry-run

# Publish @wrkq/client at its exact package.json version (e.g. 0.1.0); use for tagged releases
client-publish-source: client-build
  cd packages/client && bun scripts/publish-local-verdaccio.ts --source-versions

# Publish @wrkq/client at an explicit semver (e.g. `just client-publish-semver 0.1.1`)
client-publish-semver version tag="latest" force="": client-build
  cd packages/client && bun scripts/publish-local-verdaccio.ts --version "{{version}}" --tag "{{tag}}" {{force}}

# Validate packing of an explicit semver without publishing
client-publish-semver-dry-run version tag="latest": client-build
  cd packages/client && bun scripts/publish-local-verdaccio.ts --version "{{version}}" --tag "{{tag}}" --dry-run
