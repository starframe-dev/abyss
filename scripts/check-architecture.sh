#!/bin/sh
set -eu

module="github.com/starframe-dev/abyss"
packages=$(go list -f '{{.ImportPath}} {{join .Imports " "}}' ./internal/... .)

layer_of() {
  case "$1" in
    "$module/internal/foundation/"*) printf 0 ;;
    "$module/internal/platform/"*) printf 1 ;;
    "$module/internal/features/"*) printf 2 ;;
    "$module/internal/application/"*) printf 3 ;;
    "$module") printf 3 ;;
    *) return 1 ;;
  esac
}

printf '%s\n' "$packages" | while IFS= read -r line; do
  set -- $line
  source=$1
  shift
  case "$source" in
    "$module"|"$module/internal/"*) ;;
    *) continue ;;
  esac
  if ! source_layer=$(layer_of "$source"); then
    printf 'unclassified source package: %s\n' "$source" >&2
    exit 1
  fi
  for target in "$@"; do
    case "$target" in
      "$module"|"$module/internal/"*) ;;
      *) continue ;;
    esac
    if ! target_layer=$(layer_of "$target"); then
      printf 'unclassified target package: %s (imported by %s)\n' "$target" "$source" >&2
      exit 1
    fi
    delta=$((source_layer - target_layer))
    if [ "$delta" -lt 0 ] || [ "$delta" -gt 1 ]; then
      printf 'invalid layer dependency L%s -> L%s: %s -> %s\n' \
        "$source_layer" "$target_layer" "$source" "$target" >&2
      exit 1
    fi
  done
done
