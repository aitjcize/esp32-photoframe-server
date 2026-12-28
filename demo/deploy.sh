#!/bin/sh
# Puts the demo of this checkout on Cloud Run: deploy.sh PROJECT [REGION]
# Safe to run again: the address and the password stay. The project needs
# billing on.
set -eu
project="${1:?usage: deploy.sh PROJECT [REGION]}"
region="${2:-us-central1}"
name=photoframe-demo
account="$name@$project.iam.gserviceaccount.com"
image="$region-docker.pkg.dev/$project/$name/demo"
cd "$(dirname "$0")/.."
g() { gcloud --project "$project" --quiet "$@"; }
describe() { g run services describe "$name" --region "$region" --format="$1" 2>/dev/null; }

g services enable run.googleapis.com cloudbuild.googleapis.com artifactregistry.googleapis.com
g artifacts repositories describe "$name" --location "$region" >/dev/null 2>&1 ||
  g artifacts repositories create "$name" --location "$region" --repository-format docker
# With no role in the project: a visitor who got at its token could do nothing
g iam service-accounts describe "$account" >/dev/null 2>&1 ||
  g iam service-accounts create "$name"

g builds submit . --config demo/cloudbuild.yaml --substitutions "_IMAGE=$image"

# One instance, which keeps what a visitor changes and limits what anybody can
# have it cost. Its CPU is only paid for while it answers.
new=
url="$(describe 'value(status.url)')" || {
  new="DEMO_PASSWORD=$(openssl rand -hex 8),"
  url=
}
deploy() {
  g run deploy "$name" --image "$image" --region "$region" --service-account "$account" \
    --allow-unauthenticated --min-instances 0 --max-instances 1 --concurrency 40 \
    --cpu 2 --memory 2Gi --cpu-boost --timeout 120 --update-env-vars "$new""DEMO_URL=$1"
}
deploy "$url"
if [ -z "$url" ]; then
  new=
  url="$(describe 'value(status.url)')"
  g run services update "$name" --region "$region" --update-env-vars "DEMO_URL=$url"
fi

echo "The demo is at $url, with the username demo. Its password is DEMO_PASSWORD in"
echo "https://console.cloud.google.com/run/detail/$region/$name/revisions?project=$project"
