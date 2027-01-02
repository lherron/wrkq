# Sourced by the install recipes under bash -euo pipefail.
# Use the clean index, including embedded assets. Untracked inputs, a dirty
# override or a checkout without Git must never seed or hit a clean receipt.
install_inputs() {
  [ -z "${dirty:-}" ] && git rev-parse --verify HEAD >/dev/null 2>&1 || return 1
  local extra
  extra="$(git ls-files --others --exclude-standard -- "$@")" || return 1
  [ -z "$extra" ] || return 1
  git ls-files --stage -z -- "$@"
}

native_inputs() {
  # The six commands share version and protocol metadata. Keep them together.
  install_inputs cmd/{wrkq,wrkf,wrkc,wrkp,wrkqadm,wrkqd} internal pkg vendor go.mod go.sum \
    scripts/{go-tags,ldflags,codesign-local,stage-wrkq-client,install-inputs}.sh \
    ':(exclude)*_test.go' ':(exclude)**/testdata/**' || return 1
  [ -z "$(go env GOWORK)" ] || return 1
  git tag --points-at HEAD || return 1
  go env GOVERSION GOOS GOARCH GOAMD64 GOARM64 GOFLAGS GOEXPERIMENT CGO_ENABLED CC \
    CGO_CFLAGS CGO_CPPFLAGS CGO_LDFLAGS || return 1
  printf '%s\n' "${PRAESIDIUM_CODESIGN_IDENTITY:-}" "${PRAESIDIUM_CODESIGN_KEYCHAIN:-}"
}

client_inputs() {
  install_inputs packages/client/{src,package.json,tsconfig.json,tsconfig.build.json,README.md,LICENSE,scripts} || return 1
  # The dirty-tree guard exempts bun.lock, so read the actual file.
  git hash-object packages/client/bun.lock || return 1
  printf '%s\n' "${VERDACCIO_REGISTRY:-http://mini:4873/}"
}

# Detect a missing or independently replaced executable (including self-update)
# without rereading all the installed bytes on every install.
installed_outputs() {
  local path
  for path in "$@"; do
    [ -x "$path" ] || return 1
  done
  case "$(uname -s)" in
    Darwin) stat -f '%d:%i:%z:%m:%c' "$@" ;;
    *) stat -c '%d:%i:%s:%y:%z' "$@" ;;
  esac
}

record_install() {
  local file="$1"
  shift
  printf '%s\n' "$@" > "$file.$$"
  mv -f "$file.$$" "$file"
}

# Reuse a preceding explicit build at this revision. Verification and other
# recipes can overwrite bin/, so match the outputs as well as the build inputs.
build_commands() {
  local receipt="$1" out="$2" tags="$3" key="" outputs revision flags
  shift 3
  local -a files=()
  local -a packages=()
  local name
  for name in "$@"; do
    if [[ "$out" == */ ]]; then files+=("$out$name"); else files+=("$out"); fi
    packages+=("./cmd/$name")
  done
  if revision="$(git rev-parse --verify HEAD 2>/dev/null)" && git diff --quiet HEAD --; then
    key="$(native_inputs | git hash-object --stdin)" || key=""
    if [ -n "$key" ]; then key="$revision $tags $key"; fi
  fi
  if [ -n "$key" ] && [ -f "$receipt" ] && outputs="$(installed_outputs "${files[@]}")" &&
     [ "$(<"$receipt")" = "$(printf '%s\n' "$key" "$outputs")" ]; then
    echo "[build] current: $*"
    return
  fi
  rm -f "$receipt"
  flags="$(scripts/ldflags.sh)"
  go build -tags "$tags" -ldflags "$flags" -o "$out" "${packages[@]}"
  if [ -n "$key" ] && outputs="$(installed_outputs "${files[@]}")"; then
    record_install "$receipt" "$key" "$outputs"
  fi
}
