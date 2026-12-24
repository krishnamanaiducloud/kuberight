#!/usr/bin/env bash
# Called by accuracy.py. Site hooks never choose the build context or release destination.
set -Eeuo pipefail
umask 077
: "${KR_SHA:?}" "${KR_DIR:?}" "${KR_SOURCE:?}" "${KR_REGISTRY_ADDR:?}" "${KR_ADAPTER:?}"
[[ "$KR_SHA" =~ ^[a-f0-9]{40}$ && "$KR_REGISTRY_ADDR" =~ ^127\.0\.0\.1:[1-9][0-9]{0,4}$ ]]
stage=$1
export GOMAXPROCS=2 GOMEMLIMIT=450MiB
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
tar xf "$KR_SOURCE/candidate.tar" -C "$work"
cd "$work"
V=$(jq -er .version web/package.json)
chart=charts/kuberight
cv=$(awk '$1=="version:" {print $2}' "$chart/Chart.yaml")
[[ "$V" =~ ^[0-9]+\.[0-9]+\.[0-9]+-rc\.[0-9]+$ && "$cv" == "$V".* ]]
grep -Fx "appVersion: \"$V\"" "$chart/Chart.yaml"
export V
hook(){ bash "$KR_ADAPTER" "$1"; }
receipt(){
  jq -n --arg candidate "$KR_SHA" --arg stage "$stage" "$@" > "$KR_DIR/result.json"
}
# jq expressions below use jq variables, not shell expansion.
# shellcheck disable=SC2016
images(){
  receipt --arg amd64 "$(jq -er '.digest' "$1/amd64.descriptor.json")" \
          --arg arm64 "$(jq -er '.digest' "$1/arm64.descriptor.json")" \
          --arg package "$(sha256sum "$1/kuberight-$cv.tgz" | cut -d' ' -f1)" \
          '{candidate:$candidate,stage:$stage,amd64:$amd64,arm64:$arm64,chartSHA256:$package}'
}
browser(){
  KUBERIGHT_TEST_OUTPUT_DIR="$KR_DIR/$1-results" node node_modules/@playwright/test/cli.js test \
    --config "$2" --workers=2 --retries=0 --forbid-only --reporter=json > "$KR_DIR/$1.json"
  jq -e '.stats | .expected > 0 and .flaky == 0 and .skipped == 0 and .unexpected == 0' "$KR_DIR/$1.json"
}
case "$stage" in
  checks)
    : "${KUBERIGHT_TEST_DATABASE_URL:?Require a disposable integration database}"
    go mod verify
    test -z "$(gofmt -l cmd internal scripts/artifacthub)"
    go vet -p 2 ./...
    go test -count=1 -race -p 2 -coverprofile="$KR_DIR/coverage.txt" -json ./... > "$KR_DIR/go.jsonl"
    go tool cover -func="$KR_DIR/coverage.txt" > "$KR_DIR/coverage.log"
    go build -trimpath -o "$KR_DIR/kuberight" ./cmd/kuberight
    python3 -B scripts/verify-openapi-contract.py
    python3 -B -m unittest discover -s scripts -p 'test_*.py'
    python3 -B -m unittest discover -s scripts/forecast_validation
    python3 -B -m unittest discover -s scripts/eligibility
    python3 -B scripts/forecast_validation/validate.py run --output "$KR_DIR/fixture" --run-id "$KR_RUN"
    python3 -B scripts/forecast_validation/validate.py verify --output "$KR_DIR/fixture" --run-id "$KR_RUN"
    bash scripts/render-manifests.sh --check
    bash scripts/verify-monitoring.sh
    bash scripts/attribution-replay.sh --port 19794
    hook checks
    cd web
    npm ci --no-fund --no-audit
    npm run lint
    npm run typecheck
    npm test -- --maxWorkers=2
    npm run build
    KUBERIGHT_E2E_SERVER=preview browser preview playwright.config.ts
    ;;
  build)
    helm3 lint --strict "$chart"
    helm3 package "$chart" -d "$KR_DIR"
    stamp=$(date -u +%FT%TZ)
    docker buildx version > "$KR_DIR/builder.txt"
    echo "$stamp" > "$KR_DIR/date"
    for arch in amd64 arm64; do
      img="local/kr-accuracy-validated:$V-$arch"
      BUILDX_METADATA_PROVENANCE=max docker buildx build --platform "linux/$arch" --target production \
        --network host --provenance=mode=max --output "type=oci,dest=$KR_DIR/$arch.attested.tar" --progress=plain --build-arg VERSION="$V" --build-arg VCS_REF="$KR_SHA" \
        --build-arg BUILD_DATE="$stamp" --build-arg GO_BUILD_PROCS=2 \
        --metadata-file "$KR_DIR/$arch.build.json" -t "$img" .
      jq -e '."buildx.build.provenance" | type=="object" and length>0' "$KR_DIR/$arch.build.json" >/dev/null
      parent=$(jq -er '."containerimage.digest"' "$KR_DIR/$arch.build.json")
      store="$work/attested-$arch"
      dest="$work/image-$arch"
      mkdir "$store"
      tar xf "$KR_DIR/$arch.attested.tar" -C "$store"
      manifest="$store/blobs/sha256/${parent#sha256:}"
      test "$parent" = "sha256:$(sha256sum "$manifest" | cut -d' ' -f1)"
      jq -e --arg a "$arch" '[.manifests[]|select(.platform.architecture==$a and .platform.os=="linux")]|select(length==1)|.[0]' \
        "$manifest" > "$KR_DIR/$arch.descriptor.json"
      id=$(jq -er .digest "$KR_DIR/$arch.descriptor.json")
      jq -e --arg id "$id" 'any(.manifests[]; .annotations["vnd.docker.reference.digest"]==$id and
        .annotations["vnd.docker.reference.type"]=="attestation-manifest")' "$manifest"
      # An OCI layout resolver needs the selected child in its root index to
      # preserve its media type and traverse the config and all image layers.
      jq -n --slurpfile entry "$KR_DIR/$arch.descriptor.json" '{schemaVersion:2,manifests:$entry}' > "$store/index.json"
      oras cp --from-oci-layout --to-oci-layout "$store@$id" "$dest:$V-$arch"
      cfg=$(jq -er .config.digest "$dest/blobs/sha256/${id#sha256:}")
      jq -e --arg a "$arch" --arg sha "$KR_SHA" '.architecture==$a and .os=="linux" and .config.User=="65532:65532" and
        .config.Labels["org.opencontainers.image.revision"]==$sha' "$dest/blobs/sha256/${cfg#sha256:}"
      tar -C "$dest" -cf "$KR_DIR/$arch.tar" index.json oci-layout blobs
      sha256sum "$KR_DIR/$arch.tar"
    done
    images "$KR_DIR"
    exit 0
    ;;
  security) hook security ;;
  registry)
    # Use a campaign-specific local namespace. No configured registry credentials are needed.
    repo="$KR_REGISTRY_ADDR/accuracy-${KR_SHA:0:12}/kuberight"
    cd "$KR_DIR"
    export HELM_REGISTRY_CONFIG="$work/empty-config.json"
    helm3 push --plain-http "$KR_BUILD/kuberight-$cv.tgz" "oci://${repo%/*}"
    helm3 pull --plain-http "oci://$repo" --version "$cv"
    cmp "$KR_BUILD/kuberight-$cv.tgz" "kuberight-$cv.tgz"
    oras manifest fetch --plain-http --descriptor "$repo:$cv" > chart.manifest.json
    for arch in amd64 arm64; do
      id=$(jq -er --arg a "$arch" '.[$a]' "$KR_BUILD/result.json")
      dir="$work/$arch"
      mkdir "$dir"
      tar xf "$KR_BUILD/$arch.tar" -C "$dir"
      jq -e --arg id "$id" --arg arch "$arch" \
        '.manifests[]|select(.digest==$id)|{mediaType,digest,size,platform:{os:"linux",architecture:$arch}}' \
        "$dir/index.json" > "$arch.descriptor.json"
      cfg=$(jq -er .config.digest "$dir/blobs/sha256/${id#sha256:}")
      jq -e --arg a "$arch" '.architecture==$a and .os=="linux"' "$dir/blobs/sha256/${cfg#sha256:}"
      oras cp --from-oci-layout --to-plain-http "$dir@$id" "$repo:$V-$arch"
      test "$(oras resolve --plain-http "$repo:$V-$arch")" = "$id"
      echo "$repo@$id" > "$arch.ref"
    done
    jq -sc '{schemaVersion:2,mediaType:"application/vnd.oci.image.index.v1+json",manifests:.}' \
      amd64.descriptor.json arm64.descriptor.json > index.json
    oras manifest push --plain-http --media-type application/vnd.oci.image.index.v1+json "$repo:$V" index.json
    oras resolve --plain-http "$repo:$V" > index.digest
    test "$(cat index.digest)" = "sha256:$(sha256sum index.json | cut -d' ' -f1)"
    oras cp --from-plain-http --to-oci-layout "$repo@$(cat index.digest)" "layout:$V"
    for arch in amd64 arm64; do
      id=$(jq -er .digest "$arch.descriptor.json")
      cmp "$work/$arch/blobs/sha256/${id#sha256:}" "layout/blobs/sha256/${id#sha256:}"
    done
    (cd layout/blobs/sha256 && for blob in *; do echo "$blob  $blob"; done | sha256sum --check)
    images "$KR_BUILD"
    exit 0
    ;;
  install)
    hook install
    curl -fsS --max-time 10 "$KR_API/readyz" | jq -e '.status=="ready"'
    curl -fsS --max-time 10 "$KR_API/api/v1/version" | jq -e --arg sha "$KR_SHA" '.commit==$sha'
    ;;
  browsers)
    hook browsers
    cd web
    npm ci --no-fund --no-audit
    export KUBERIGHT_E2E_BASE_URL="$KR_API"
    browser live playwright.live.config.ts
    ;;
  measure)
    for mode in normal high; do
      python3 -B scripts/eligibility/report.py --decisions "$KR_DIR/$mode" --prometheus "$KR_PROM" --out "$KR_DIR/$mode-audit"
    done
    hook measure
    ;;
  treatment) hook treatment ;;
  *) exit 2 ;;
esac
# shellcheck disable=SC2016
receipt '{candidate:$candidate,stage:$stage}'
