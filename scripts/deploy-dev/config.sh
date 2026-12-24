# shellcheck shell=sh
# Sourced by deploy-dev.sh and its test (make test-deploy-dev).
#
# The supervisor reads an add-on's config.yaml when it installs or rebuilds
# it, so keep a copy of the one it read last. RUN runs a command on the host.

# config_applied RUN CONFIG APPLIED: is CONFIG the one read last?
config_applied() {
  "$1" "cmp -s '$2' '$3'"
}

# remember_config RUN CONFIG APPLIED: CONFIG was just read.
remember_config() {
  "$1" "cp '$2' '$3'"
}
