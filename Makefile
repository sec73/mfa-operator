# ── Configuration ─────────────────────────────────────────────────────────────
IMAGE_REPO ?= mfa-operator
IMAGE_TAG  ?= dev
NAMESPACE  ?= mfa-operator-system

.PHONY: all tidy fmt vet build test lint \
        docker-build docker-push \
        install uninstall deploy undeploy \
        minikube-build minikube-deploy \
        sample-minimal sample-production run status help

all: build

# ── Development ───────────────────────────────────────────────────────────────

## Tidy go modules (generates go.sum)
tidy:
	go mod tidy

## Format code
fmt:
	gofmt -s -w .

## Run go vet
vet:
	go vet ./...

## Build the operator binary locally
build: tidy fmt vet
	mkdir -p bin
	go build -o bin/manager ./cmd/main.go
	@echo "✓ Binary at bin/manager"

## Run all tests
test: tidy
	go test ./... -v -race -coverprofile=cover.out
	@echo "✓ Tests passed"

## Run linter (requires golangci-lint)
lint:
	golangci-lint run ./...

## Run operator locally against current kubeconfig
run: tidy
	go run ./cmd/main.go \
	  --health-probe-bind-address=:8081 \
	  --metrics-bind-address=:8082 \
	  --leader-elect=false

# ── Docker ────────────────────────────────────────────────────────────────────

## Build Docker image
docker-build:
	docker build -t $(IMAGE_REPO):$(IMAGE_TAG) .
	@echo "✓ Built $(IMAGE_REPO):$(IMAGE_TAG)"

## Push Docker image to registry
docker-push:
	docker push $(IMAGE_REPO):$(IMAGE_TAG)

# ── Kubernetes ────────────────────────────────────────────────────────────────

## Install CRDs into the cluster
install:
	kubectl apply -f config/crd/bases/mfaoperator.sec73.io_mfaoperators.yaml
	@echo "✓ CRDs installed"

## Uninstall CRDs from the cluster (WARNING: deletes all MFAOperator instances)
uninstall:
	kubectl delete -f config/crd/bases/mfaoperator.sec73.io_mfaoperators.yaml

## Deploy the operator (CRDs + RBAC + manager)
deploy: install
	kubectl apply -f config/rbac/role.yaml
	kubectl apply -f config/manager/manager.yaml
	@echo "✓ Operator deployed to $(NAMESPACE)"
	@echo "  Watch: kubectl get pods -n $(NAMESPACE) -w"

## Remove the operator from the cluster
undeploy:
	kubectl delete -f config/manager/manager.yaml --ignore-not-found
	kubectl delete -f config/rbac/role.yaml        --ignore-not-found
	@echo "✓ Operator removed (CRDs kept — run 'make uninstall' to remove them too)"

# ── Minikube shortcuts ────────────────────────────────────────────────────────

## Build image directly into minikube's Docker daemon (no registry needed)
minikube-build:
	@echo "→ Switching to minikube Docker daemon..."
	eval $$(minikube docker-env) && docker build -t $(IMAGE_REPO):$(IMAGE_TAG) .
	@echo "✓ Image $(IMAGE_REPO):$(IMAGE_TAG) loaded into minikube"

## Full minikube deploy: build image + install CRDs + deploy operator
minikube-deploy: minikube-build install
	kubectl apply -f config/rbac/role.yaml
	@# Patch manager.yaml on-the-fly: local image + Never pull policy
	sed \
	  -e 's|image:.*mfa-operator.*|image: $(IMAGE_REPO):$(IMAGE_TAG)|' \
	  -e 's|imagePullPolicy:.*|imagePullPolicy: Never|' \
	  config/manager/manager.yaml | kubectl apply -f -
	@echo "✓ Operator deployed to minikube"
	@echo "  Watch: kubectl get pods -n $(NAMESPACE) -w"

# ── Samples ───────────────────────────────────────────────────────────────────

## Apply the minimal (dev/test) MFAOperator sample
sample-minimal:
	kubectl apply -f config/samples/mfaoperator_v1alpha1_minimal.yaml

## Apply the production MFAOperator sample
sample-production:
	kubectl apply -f config/samples/mfaoperator_v1alpha1_production.yaml

## Show status of all MFAOperator instances across namespaces
status:
	kubectl get mfaoperator -A -o wide

# ── Help ──────────────────────────────────────────────────────────────────────

help: ## Show this help
	@echo ""
	@echo "MFAOperator Operator — available targets:"
	@echo ""
	@grep -E '^## ' $(MAKEFILE_LIST) | sed 's/## /  /'
	@echo ""
