#!/usr/bin/env bash
# uninstall.sh — remove the MFAOperator from the cluster
# WARNING: passing --delete-instances will also destroy all MFAOperator CRs
#
# Usage:
#   ./uninstall.sh
#   ./uninstall.sh --delete-instances   # also remove all MFAOperator CRs
#   ./uninstall.sh --delete-crd         # also remove the CRD itself

set -euo pipefail

DELETE_INSTANCES=false
DELETE_CRD=false
NAMESPACE="mfa-operator-system"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --delete-instances) DELETE_INSTANCES=true; shift ;;
    --delete-crd)       DELETE_CRD=true;       shift ;;
    --namespace)        NAMESPACE="$2";        shift 2 ;;
    *) echo "Unknown argument: $1"; exit 1 ;;
  esac
done

info()  { echo -e "\033[32m✓\033[0m $*"; }
warn()  { echo -e "\033[33m!\033[0m $*"; }

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

if $DELETE_INSTANCES; then
  warn "Deleting all MFAOperator instances across all namespaces..."
  kubectl delete mfaoperator --all --all-namespaces --ignore-not-found
fi

info "Removing operator deployment..."
kubectl delete -f config/manager/manager.yaml --ignore-not-found

info "Removing RBAC..."
kubectl delete -f config/rbac/role.yaml --ignore-not-found

if $DELETE_CRD; then
  warn "Removing CRD (this will delete ALL MFAOperator resources!)..."
  kubectl delete -f config/crd/bases/mfaoperator.sec73.io_mfaoperators.yaml --ignore-not-found
fi

info "Uninstall complete."
