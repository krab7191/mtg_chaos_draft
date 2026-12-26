#!/usr/bin/env bash
# Deploys from this machine: the build-and-deploy job of
# .github/workflows/deploy.yml, for when GitHub Actions has no minutes left
# (it stops if GitHub is deploying the same commit, or already did).
# Run `make ci-local` first, then commit and push main (the server pulls it).
#
#   scripts/deploy-local.sh               build, test, back up, ship, check, tag
#   scripts/deploy-local.sh --build-only  build and smoke-test the images, then stop
#
# Beyond what CI does: the images are smoke-tested here first, the database is
# backed up on the server (~/mtg-backups, newest 5 kept), and the images that
# were running are kept as :previous to go back to.
#
# One difference from CI: images are copied to the server over SSH instead of
# through ghcr.io, so no registry login is needed. Until CI deploys again,
# don't run `docker compose pull` on the server: ghcr.io has the older images.
#
# SERVER is the SSH host (default: the "mtg" entry in ~/.ssh/config).
set -euo pipefail

SERVER="${SERVER:-mtg}"
server() { ssh -o ConnectTimeout=15 "$SERVER" "$@"; }
API_IMAGE=ghcr.io/krab7191/mtg_chaos_draft-api:latest
FRONTEND_IMAGE=ghcr.io/krab7191/mtg_chaos_draft-frontend:latest
PLATFORM=linux/arm64 # the server is ARM
cd "$(dirname "$0")/.."

step() { printf '\n── %s\n' "$*"; }
die() { echo "deploy: $*" >&2; exit 1; }

build_only=false
case "${1:-}" in
	--build-only) build_only=true ;;
	"") ;;
	*) die "unknown option $1" ;;
esac

if $build_only; then
	VERSION="${VERSION:-v0.0.0-local}"
else
	step "Checking main and the server"
	[ "$(git branch --show-current)" = main ] || die "not on main"
	[ -z "$(git status --porcelain)" ] || die "there are uncommitted changes"
	git fetch --quiet --tags --force origin main # GitHub's tags win over local ones
	[ "$(git rev-parse HEAD)" = "$(git rev-parse origin/main)" ] || die "main isn't the same as origin/main: push (or pull) first"

	# GitHub deploys every push to main while it has minutes: don't race it.
	run=$(gh run list --workflow deploy.yml --branch main --commit "$(git rev-parse HEAD)" --limit 1 \
		--json status,conclusion --jq '.[0] | .status + " " + (.conclusion // "")' 2>/dev/null || true)
	case "$run" in
		"completed success") [ -n "${FORCE:-}" ] || die "GitHub already deployed this commit (FORCE=1 deploys it again)" ;;
		"completed "* | " " | "") ;; # failed, cancelled, none found, or no answer
		*) die "GitHub is deploying this commit right now: see gh run list" ;;
	esac

	server 'test -d ~/app/.git && test -f ~/app/.env' || die "no ~/app checkout with a .env on $SERVER (set SERVER=user@host)"

	# Same version rule as CI: any feat commit since the last tag is a minor bump.
	tagged=$(git tag --points-at HEAD | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -1 || true)
	if [ -n "$tagged" ]; then
		VERSION=$tagged
	else
		latest=$(git tag --sort=-v:refname | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | head -1 || true)
		[ -n "$latest" ] || die "no version tag found"
		IFS=. read -r major minor patch <<<"${latest#v}"
		feats=$(git log "$latest..HEAD" --format=%s | grep -cE '^feat(\(|!|:)' || true)
		if [ "$feats" -gt 0 ]; then
			VERSION=v$major.$((minor + 1)).0
		else
			VERSION=v$major.$minor.$((patch + 1))
		fi
	fi
fi

step "Building $VERSION for $PLATFORM"
if ! docker run --rm --platform "$PLATFORM" alpine:3.25 true >/dev/null 2>&1; then
	echo "Adding ARM emulation to Docker (lasts until WSL restarts)"
	docker run --privileged --rm tonistiigi/binfmt --install arm64 >/dev/null
fi
docker buildx build --platform "$PLATFORM" --provenance=false --load -t "$API_IMAGE" --build-arg VERSION="$VERSION" api
docker buildx build --platform "$PLATFORM" --provenance=false --load -t "$FRONTEND_IMAGE" --build-arg PUBLIC_APP_VERSION="$VERSION" frontend
for image in "$API_IMAGE" "$FRONTEND_IMAGE"; do
	arch=$(docker image inspect --format '{{.Architecture}}' "$image")
	[ "$arch" = arm64 ] || die "$image was built for $arch, not arm64"
done

step "Smoke-testing the images"
docker compose up -d --wait postgres >/dev/null 2>&1 || die "the local Postgres didn't start"
network=$(docker inspect --format '{{range $k, $_ := .NetworkSettings.Networks}}{{$k}}{{end}}' "$(docker compose ps -q postgres)")
smoke=mtg-smoke-$$
psql() { docker compose exec -T postgres psql -q -U mtg -d postgres -c "$1" >/dev/null; }
cleanup() {
	docker rm -f "$smoke-api" "$smoke-web" >/dev/null 2>&1 || true
	psql 'DROP DATABASE IF EXISTS mtg_chaos_draft_smoke WITH (FORCE)' || true
}
trap cleanup EXIT
psql 'DROP DATABASE IF EXISTS mtg_chaos_draft_smoke WITH (FORCE)'
psql 'CREATE DATABASE mtg_chaos_draft_smoke'
# No outside sites: MTGStocks and stores go to a closed port, MTGJSON to itself.
docker run -d --name "$smoke-api" --platform "$PLATFORM" --network "$network" --memory 512m \
	-e DATABASE_URL=postgres://mtg:mtg@postgres:5432/mtg_chaos_draft_smoke \
	-e GOOGLE_CLIENT_ID=smoke -e GOOGLE_CLIENT_SECRET=smoke -e ADMIN_EMAIL=smoke@example.com \
	-e GOOGLE_REDIRECT_URL=http://localhost/api/auth/callback \
	-e MTGSTOCKS_PROXY=http://127.0.0.1:9 --add-host mtgjson.com:127.0.0.1 "$API_IMAGE" >/dev/null
docker run -d --name "$smoke-web" --platform "$PLATFORM" --network "$network" --memory 256m \
	-e API_URL="http://$smoke-api:8080" -e HOST=0.0.0.0 -e PORT=4321 "$FRONTEND_IMAGE" >/dev/null
api_ok=false web_ok=false
for _ in $(seq 1 45); do
	docker exec "$smoke-web" wget -q -O/dev/null "http://$smoke-api:8080/api/health" 2>/dev/null && api_ok=true
	docker exec "$smoke-web" wget -q -O- http://127.0.0.1:4321/login 2>/dev/null | grep -q "Sign in with Google" && web_ok=true
	$api_ok && $web_ok && break
	sleep 1
done
if ! $api_ok || ! $web_ok; then
	docker logs --tail 30 "$smoke-api" >&2 || true
	docker logs --tail 30 "$smoke-web" >&2 || true
	die "smoke test failed (api: $api_ok, frontend: $web_ok); nothing was deployed"
fi
docker exec "$smoke-web" grep -rqF "$VERSION" dist || die "the frontend image doesn't carry $VERSION; nothing was deployed"
echo "Both images start and answer."
if $build_only; then
	exit 0
fi

step "Backing up the database"
# shellcheck disable=SC2016 # expanded on the server
server '
	set -e
	umask 077
	mkdir -p ~/mtg-backups
	cd ~/app
	file=~/mtg-backups/mtg-$(date -u +%Y%m%dT%H%M%SZ).dump
	docker compose exec -T postgres pg_dump -U mtg -Fc mtg_chaos_draft > "$file.part"
	docker compose exec -T postgres pg_restore --list < "$file.part" > /dev/null
	mv "$file.part" "$file"
	ls -1t ~/mtg-backups/mtg-*.dump | tail -n +6 | xargs -r rm --
	echo "Backup: $file"
' || die "the backup failed; nothing was changed"

step "Copying the images to $SERVER"
# shellcheck disable=SC2016 # expanded on the server
server '
	for image in '"$API_IMAGE $FRONTEND_IMAGE"'; do
		docker tag "$image" "${image%:latest}:previous" || exit 1
	done
' || die "couldn't keep the running images as :previous; nothing was changed"
docker save "$API_IMAGE" "$FRONTEND_IMAGE" | gzip -1 | server 'gunzip | docker load'

step "Deploying"
trap 'cleanup; echo "deploy: FAILED. To go back, on the server: docker tag each :previous image to :latest, then docker compose up -d --no-build" >&2' ERR
server '
	cd ~/app || exit 1
	git pull || { echo "git pull failed"; exit 1; }
	docker compose up -d --no-build || exit 1
	sleep 20
	curl -fsS http://localhost/api/health > /dev/null || { echo "Health check failed"; docker compose logs --tail=50; exit 1; }
	# Only after a healthy deploy, as in CI, so a failed one can still roll back.
	docker image prune -f
	echo "Deploy successful"
'
trap - ERR

if [ -z "$tagged" ]; then
	step "Tagging $VERSION"
	git fetch --quiet --tags --force origin
	if git tag --points-at HEAD | grep -qxF "$VERSION"; then
		echo "GitHub tagged it already."
		echo "Deployed $VERSION"
		exit 0
	fi
	git tag -a "$VERSION" -m "$VERSION"
	git push --no-verify origin "$VERSION" # the pre-push hook is for commits
fi
echo "Deployed $VERSION"
