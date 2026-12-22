# shellcheck shell=sh
# Sourced by deploy-dev.sh and its test (make test-deploy-dev).
#
# sync_addon_tree SRC DEST: mirror the add-on source tree SRC/ into DEST/
# (local or rsync remote). Skips what git ignores, so DEST never gets
# specs/.tools, where TLC state can reach tens of GB: a local add-on folder
# that large drops out of the supervisor's store. --delete-excluded removes
# such files left by older deploys. The top-level data/ and bin/ are anchored
# so tracked folders such as webapp/src/data still sync.
sync_addon_tree() {
  rsync -az --delete --delete-excluded \
    --filter=':- .gitignore' \
    --exclude '.git' \
    --exclude 'node_modules' \
    --exclude '/webapp/dist' \
    --exclude '*.db' \
    --exclude '/data/' \
    --exclude '/bin/' \
    --exclude '.DS_Store' \
    "$1/" "$2/"
}
