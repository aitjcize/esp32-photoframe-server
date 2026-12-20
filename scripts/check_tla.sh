#!/bin/sh
# Model-checks specs/ with TLC: each spec's scenarios, specs/<dir>/<Spec>_*.cfg.
set -eu

TLA_VERSION=1.7.4
TLA_SHA256=936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88
ROOT=$(cd "$(dirname "$0")/.." && pwd)
TOOLS="$ROOT/specs/.tools"
JAR="$TOOLS/tla2tools-$TLA_VERSION.jar"

if [ ! -f "$JAR" ]; then
    mkdir -p "$TOOLS"
    curl -fsSL -o "$JAR.part" \
        "https://github.com/tlaplus/tlaplus/releases/download/v$TLA_VERSION/tla2tools.jar"
    echo "$TLA_SHA256  $JAR.part" | shasum -a 256 -c - >/dev/null
    mv "$JAR.part" "$JAR"
fi

tlc() {
    java -XX:+UseParallelGC -cp "$JAR" tlc2.TLC -workers auto -cleanup \
        -metadir "$TOOLS/states" "$@"
}

check() {
    cd "$ROOT/specs/$1"
    for cfg in "$2"_*.cfg; do
        printf '%s: ' "$cfg"
        if tlc -config "$cfg" "$2.tla" >"$TOOLS/run.log" 2>&1; then
            grep -o '[0-9]* distinct states found' "$TOOLS/run.log" | tail -1
        else
            echo FAILED
            cat "$TOOLS/run.log"
            exit 1
        fi
    done
}

check sync ConfigSync
