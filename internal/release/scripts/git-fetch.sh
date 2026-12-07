#!/bin/sh
set -eu

repository_url="$1"
ref="$2"
shift 2

if [ -f /run/secrets/git-token ]; then
  cat > /tmp/git-askpass <<'EOF'
#!/bin/sh
case "$1" in
  *Username*) printf '%s\n' x-access-token ;;
  *Password*) cat /run/secrets/git-token ;;
esac
EOF
  chmod 700 /tmp/git-askpass
  export GIT_ASKPASS=/tmp/git-askpass
  export GIT_TERMINAL_PROMPT=0
  git clone "$repository_url" /work/repository
else
  git clone "$repository_url" /work/repository
fi

git -C /work/repository fetch --depth 1 origin "$ref"
commit="$(git -C /work/repository rev-parse FETCH_HEAD)"
git -C /work/repository reset --hard "$commit"
git -C /work/repository submodule update --init --recursive
# Optional path/ref pairs refresh only explicitly configured submodules.
# Without overrides, every app retains the parent repository's pinned commits.
while [ "$#" -gt 0 ]; do
  if [ "$#" -lt 2 ]; then
    echo 'fatal: submodule update requires a path and ref' >&2
    exit 1
  fi
  module_path="$1"
  module_ref="$2"
  shift 2
  case "$module_ref" in
    ''|-*) echo 'fatal: invalid submodule ref' >&2; exit 1 ;;
  esac
  if ! git -C /work/repository ls-files --stage -- "$module_path" |
      awk -v wanted="$module_path" '$1 == "160000" && $4 == wanted { found=1 } END { exit !found }'; then
    echo "fatal: configured path is not a registered submodule: $module_path" >&2
    exit 1
  fi
  git -C "/work/repository/$module_path" fetch --depth 1 origin "$module_ref"
  git -C "/work/repository/$module_path" checkout --detach FETCH_HEAD
  git -C "/work/repository/$module_path" submodule update --init --recursive
  module_commit="$(git -C "/work/repository/$module_path" rev-parse HEAD)"
  printf 'NOOPS_SUBMODULE %s %s %s\n' "$module_path" "$module_ref" "$module_commit"
done
git -C /work/repository rev-parse HEAD
