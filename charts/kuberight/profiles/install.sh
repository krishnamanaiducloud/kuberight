#!/usr/bin/env bash
# Usage: bash profiles/install.sh RELEASE NAMESPACE --profile kind --profile single -f site.yaml
set -euo pipefail
chart=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)
helm_bin=${HELM_BIN:-helm}
if [[ ${1:-} == --list ]]; then
  for f in "$chart"/profiles/deploy-*.yaml; do name=${f##*/deploy-}; printf '%s\n' "${name%.yaml}"; done
  exit 0
fi
if (( $# < 4 )); then
  echo 'Usage: install.sh RELEASE NAMESPACE --profile PLATFORM --profile MODE [--profile EXTRA] [--render] [-f SITE.yaml] [Helm options]' >&2
  exit 2
fi
release=$1
ns=$2
shift 2
platform=''
mode=''
options=()
extra=()
action=upgrade
while (( $# )); do
  case "$1" in
    --profile)
      key=${2:?missing profile name}
      [[ "$key" =~ ^[a-z0-9-]+$ && -f "$chart/profiles/deploy-$key.yaml" ]] || { echo 'Unknown profile. Run with --list.' >&2; exit 2; }
      case "$key" in
        kubernetes|kind|minikube|k3s|openshift|rancher|aks|eks|gke)
          [[ -z "$platform" ]] || { echo 'Choose one platform.' >&2; exit 2; }
          platform="$key" ;;
        single|multi)
          [[ -z "$mode" ]] || { echo 'Choose one replica mode.' >&2; exit 2; }
          mode="$key" ;;
        *)
          extra+=(-f "$chart/profiles/deploy-$key.yaml") ;;
      esac
      shift 2 ;;
    --render) action=template; shift ;;
    *) options+=("$1"); shift ;;
  esac
done
[[ -n "$platform" && -n "$mode" ]] || { echo 'Choose one platform and either single or multi.' >&2; exit 2; }
args=("$release" "$chart" --namespace "$ns" -f "$chart/profiles/deploy-$platform.yaml" -f "$chart/profiles/deploy-$mode.yaml" "${extra[@]}" "${options[@]}")
if [[ $action == template ]]; then
  exec "$helm_bin" template "${args[@]}"
fi
exec "$helm_bin" upgrade --install --create-namespace --wait --timeout 10m "${args[@]}"
