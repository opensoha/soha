#!/usr/bin/env bash
set -eo pipefail

if [[ $# -ne 2 || ! "$1" =~ ^(test|race)$ || ! "$2" =~ ^[12]$ ]]; then
  echo "usage: $0 {test|race} {1|2}" >&2
  exit 2
fi

go_flags=()
if [[ "$1" == race ]]; then
  go_flags=(-race)
fi
package_list=$(go list "${go_flags[@]}" ./... | LC_ALL=C sort -u)

shard_one=()
shard_two=()
next_shard=1
while IFS= read -r package; do
  case "$package" in
    '') continue ;;
    # Put the four slowest measured packages into two groups with similar totals.
    github.com/opensoha/soha/internal/networkproxyruntime|github.com/opensoha/soha/internal/api/handlers)
      shard_one+=("$package")
      ;;
    github.com/opensoha/soha/internal/application/identityprovider|github.com/opensoha/soha/internal/application/aigateway)
      shard_two+=("$package")
      ;;
    *)
      if [[ "$next_shard" == 1 ]]; then
        shard_one+=("$package")
        next_shard=2
      else
        shard_two+=("$package")
        next_shard=1
      fi
      ;;
  esac
done <<< "$package_list"

if (( ${#shard_one[@]} == 0 || ${#shard_two[@]} == 0 )); then
  echo 'Core Go test partition has an empty shard' >&2
  exit 1
fi

packages=("${shard_one[@]}")
if [[ "$2" == 2 ]]; then
  packages=("${shard_two[@]}")
fi
printf 'Running Core Go %s shard %s/2 (%d packages)\n' "$1" "$2" "${#packages[@]}"
exec go test "${go_flags[@]}" "${packages[@]}"
