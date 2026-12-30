#!/usr/bin/env bash
set -euo pipefail

ARGOCD_VERSION="3.6.7"
GOLANGCI_VERSION="2.16.0"

echo "==> Installing ArgoCD CLI"
curl -fsSL -o /tmp/argocd "https://github.com/argoproj/argo-cd/releases/download/v${ARGOCD_VERSION}/argocd-linux-amd64"
sudo install /tmp/argocd /usr/local/bin/argocd

echo "==> Installing golangci-lint"
curl -fsSL -o /tmp/golangci.tar.gz \
  "https://github.com/golangci/golangci-lint/releases/download/v${GOLANGCI_VERSION}/golangci-lint-${GOLANGCI_VERSION}-linux-amd64.tar.gz"
tar -xzf /tmp/golangci.tar.gz -C /tmp
sudo install "/tmp/golangci-lint-${GOLANGCI_VERSION}-linux-amd64/golangci-lint" /usr/local/bin/golangci-lint

argocd version --client
golangci-lint version
