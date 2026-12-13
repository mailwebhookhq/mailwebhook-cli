#!/usr/bin/env bash
# Test the checked-in candidate, or generate and test a different phase in isolation.
set -euo pipefail

cd "$(dirname "$0")/.."
active="$(cat generation/active-phase)"
mode="${1:-}"
phase="${2:-$active}"
case "$phase" in
    1) tags=phase1 ;;
    2) tags=phase1,phase2 ;;
    3) tags=phase1,phase2,phase3 ;;
    4) tags=phase1,phase2,phase3,phase4 ;;
    *) echo 'PHASE must be 1, 2, 3, or 4' >&2; exit 2 ;;
esac
case "$active" in
    1|2|3|4) ;;
    *) echo 'generation/active-phase must contain 1, 2, 3, or 4' >&2; exit 2 ;;
esac

# Test the CLI package alone so its binary and phase flags reach only that suite.
run_tests() {
    local binary packages package
    local -a unit_packages=()
    binary="$PWD/bin/mailwebhook"
    if [[ "$(go env GOOS)" == windows ]]; then
        binary+=".exe"
    fi
    packages="$(go list -mod=readonly -tags "$tags" ./...)" || return
    while IFS= read -r package; do
        case "$package" in
            */tests/cli) ;;
            *) unit_packages+=("$package") ;;
        esac
    done <<< "$packages"
    go test -mod=readonly -tags "$tags" "$@" "${unit_packages[@]}" || return
    go test -mod=readonly -tags "$tags" -count=1 "$@" ./tests/cli \
        -cli-binary "$binary" -cli-phase "$phase"
}

case "$mode" in
    active|run)
        run_tests
        ;;
    candidate)
        scratch="$(mktemp -d)"
        trap 'rm -rf -- "$scratch"' EXIT
        # Copy approved build inputs and tests, including feature work before it is staged.
        git ls-files -z --cached --others --exclude-standard -- \
            .speakeasy/gen.yaml .env.example Makefile go.mod go.sum LICENSE NOTICE \
            api cmd generation internal scripts tests ':(exclude,glob)**/.private/**' > "$scratch/inputs"
        mkdir "$scratch/candidate"
        rsync -r --from0 --files-from="$scratch/inputs" ./ "$scratch/candidate/"
        # Reuse cached public archives only. Generation verifies the chosen checksum.
        for archive in bin/.speakeasy/openapi-generation-v*.tar.gz; do
            [[ -f "$archive" ]] || continue
            mkdir -p "$scratch/candidate/bin/.speakeasy"
            cp "$archive" "$scratch/candidate/bin/.speakeasy/"
        done
        cd "$scratch/candidate"
        make generate PHASE="$phase"
        make build
        bash scripts/test.sh run "$phase"
        ;;
    verify)
        if [[ "$phase" != "$active" ]]; then
            printf 'Verification must match the checked-in phase (%s).\n' "$active" >&2
            exit 2
        fi
        make check-generated PHASE="$phase"
        make build
        scratch="$(mktemp -d)"
        trap 'rm -rf -- "$scratch"' EXIT
        if run_tests -json > "$scratch/results"; then
            cat "$scratch/results"
        else
            cat "$scratch/results"
            exit 1
        fi
        # Each operation requires a passing top-level wire test named TestOperation_<operationId>.
        go run -mod=readonly ./internal/generation "$phase" api/openapi.json \
            generation/commands.yaml "$scratch/operations.json"
        jq -e --slurpfile results "$scratch/results" '
                [ $results[] | select(.Action == "pass" and
                  (.Package // "" | endswith("/tests/cli"))) | .Test ] as $passed |
                [.paths | to_entries[] | .key as $path | .value | to_entries[] |
                 {name: ("TestOperation_" + .value.operationId),
                  operation: ((.key | ascii_upcase) + " " + $path)} |
                 select(.name as $name | $passed | index($name) | not)] |
                if length == 0 then true
                else error("Missing passing operation tests: " + (map(.operation + " (" + .name + ")") | join(", ")))
                end
            ' "$scratch/operations.json"
        ;;
    *)
        echo 'Usage: test.sh active|candidate|verify [PHASE]' >&2
        exit 2
        ;;
esac
