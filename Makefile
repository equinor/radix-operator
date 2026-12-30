ENVIRONMENT ?= dev
VERSION 	?= dev
CRD_TEMP_DIR := ./.temp-resources/
CRD_CHART_DIR := ./charts/radix-operator/templates/
EASYAUTH_CHART_DIR := ./charts/radix-easyauth/templates/
JSON_SCHEMA_DIR := ./json-schema/
CONTAINER_REPO ?= radix$(ENVIRONMENT)
DOCKER_REGISTRY	?= $(CONTAINER_REPO).azurecr.io
BRANCH := $(shell git rev-parse --abbrev-ref HEAD | sed 's|/|-|g')
HASH := $(shell git rev-parse HEAD)
MAX_TAG_LENGTH := 128
TAG_HASH_LENGTH := 16
# Truncates $(1) to MAX_TAG_LENGTH by keeping a prefix and appending a short hash of the full value
limit_tag = $(shell t='$(1)'; \
	if [ $${\#t} -gt $(MAX_TAG_LENGTH) ]; then \
		h=$$(printf '%s' "$$t" | git hash-object --stdin | cut -c1-$(TAG_HASH_LENGTH)); \
		printf '%s-%s' "$$(printf '%s' "$$t" | cut -c1-$$(($(MAX_TAG_LENGTH) - $(TAG_HASH_LENGTH) - 1)))" "$$h"; \
	else \
		printf '%s' "$$t"; \
	fi)
TAG := $(call limit_tag,$(BRANCH)-$(HASH))

echo:
	@echo "ENVIRONMENT : " $(ENVIRONMENT)
	@echo "CONTAINER_REPO : " $(CONTAINER_REPO)
	@echo "DOCKER_REGISTRY : " $(DOCKER_REGISTRY)
	@echo "BRANCH : " $(BRANCH)
	@echo "VERSION : " $(VERSION)
	@echo "TAG : " $(TAG)
	@echo ""
	@echo "pipeline-runner : " $(DOCKER_REGISTRY)/radix-pipeline:$(TAG)
	@echo "radix-operator : " $(DOCKER_REGISTRY)/radix-operator:$(TAG)
	@echo "radix-webhook : " $(DOCKER_REGISTRY)/radix-webhook:$(TAG)
	@echo "radix-api-server : " $(DOCKER_REGISTRY)/radix-api-server:$(TAG)
	@echo "radix-job-scheduler : " $(DOCKER_REGISTRY)/radix-job-scheduler:$(TAG)

.PHONY: test
test:
	LOG_LEVEL=warn go test -cover `go list ./... | grep -v 'github.com/equinor/radix-operator/pkg/client' | grep -v 'github.com/equinor/radix-operator/e2e'`

.PHONY: test-e2e
test-e2e: export E2E_KIND_NODE_VERSION ?= v1.36.4
test-e2e: generate
	cd e2e && go test -count=1 -v -p 1 -timeout 30m ./...
	# Note: -p 1 is used to run tests sequentially to allow printing logs sequentially

.PHONY: mocks
mocks: bootstrap
	mockgen -source ./pkg/apis/deployment/deploymentfactory.go -destination ./pkg/apis/deployment/deploymentfactory_mock.go -package deployment
	mockgen -source ./pkg/apis/deployment/deployment.go -destination ./pkg/apis/deployment/deployment_mock.go -package deployment
	mockgen -source ./pkg/apis/deployment/auxiliaryresourcemanager.go -destination ./pkg/apis/deployment/auxiliaryresourcemanager_mock.go -package deployment
	mockgen -source ./pkg/apis/alert/alert.go -destination ./pkg/apis/alert/alert_mock.go -package alert
	mockgen -source ./pkg/apis/alert/alertfactory.go -destination ./pkg/apis/alert/alertfactory_mock.go -package alert
	mockgen -source ./pkg/apis/batch/syncer.go -destination ./pkg/apis/batch/syncer_mock.go -package batch
	mockgen -source ./operator/batch/internal/syncerfactory.go -destination ./operator/batch/internal/syncerfactory_mock.go -package internal
	mockgen -source ./pkg/apis/dnsalias/syncer.go -destination ./pkg/apis/dnsalias/syncer_mock.go -package dnsalias
	mockgen -source ./operator/dnsalias/internal/syncerfactory.go -destination ./operator/dnsalias/internal/syncerfactory_mock.go -package internal
	mockgen -source ./operator/common/handler.go -destination ./operator/common/handler_mock.go -package common
	mockgen -source ./operator/job/handler.go -destination ./operator/job/handler_mock.go -package job
	mockgen -source ./pipeline-runner/model/step.go -destination ./pipeline-runner/model/mock/step.go -package mock
	mockgen -source ./pipeline-runner/internal/wait/job.go -destination ./pipeline-runner/internal/wait/job_mock.go -package wait
	mockgen -source ./pipeline-runner/internal/watcher/radix_deployment_watcher.go -destination ./pipeline-runner/internal/watcher/radix_deployment_watcher_mock.go -package watcher
	mockgen -source ./pipeline-runner/internal/watcher/namespace.go -destination ./pipeline-runner/internal/watcher/namespace_mock.go -package watcher
	mockgen -source ./pipeline-runner/internal/watcher/service_account.go -destination ./pipeline-runner/internal/watcher/service_account_mock.go -package watcher
	mockgen -source ./pipeline-runner/internal/jobs/build/interface.go -destination ./pipeline-runner/internal/jobs/build/mock/job.go -package mock
	mockgen -source ./pipeline-runner/steps/internal/wait/pipelinerun.go -destination ./pipeline-runner/steps/internal/wait/pipelinerun_mock.go -package wait
	mockgen -source ./pipeline-runner/steps/preparepipeline/internal/context_builder.go -destination ./pipeline-runner/steps/preparepipeline/internal/context_builder_mock.go -package internal
	mockgen -source ./pipeline-runner/steps/preparepipeline/internal/subpipeline_reader.go -destination ./pipeline-runner/steps/preparepipeline/internal/subpipeline_reader_mock.go -package internal
	mockgen -source ./pipeline-runner/steps/preparepipeline/internal/radix_config_reader.go -destination ./pipeline-runner/steps/preparepipeline/internal/radix_config_reader_mock.go -package internal
	mockgen -source ./pipeline-runner/steps/internal/ownerreferences/owner_references.go -destination ./pipeline-runner/steps/internal/ownerreferences/owner_references_mock.go -package ownerreferences
	mockgen -source ./pipeline-runner/utils/git/git.go -destination ./pipeline-runner/utils/git/git_mock.go -package git
	mockgen -source ./job-scheduler/api/v1/handlers/jobs/job_handler.go -destination ./job-scheduler/api/v1/handlers/jobs/mock/job_mock.go -package mock
	mockgen -source ./job-scheduler/api/v1/handlers/batches/batch_handler.go -destination ./job-scheduler/api/v1/handlers/batches/mock/batch_mock.go -package mock
	mockgen -source ./job-scheduler/pkg/notifications/notifier.go -destination ./job-scheduler/pkg/notifications/notifier_mock.go -package notifications
	mockgen -source ./job-scheduler/pkg/batch/history.go -destination ./job-scheduler/pkg/batch/history_mock.go -package batch
	mockgen -source ./api-server/api/buildstatus/models/buildstatus.go -destination ./api-server/api/test/mock/buildstatus_mock.go -package mock
	mockgen -source ./api-server/api/deployments/deployment_handler.go -destination ./api-server/api/deployments/mock/deployment_handler_mock.go -package mock
	mockgen -source ./api-server/api/metrics/prometheus/prometheus_client.go -destination ./api-server/api/metrics/prometheus/mock/prometheus_client_mock.go -package mock
	mockgen -source ./api-server/api/metrics/metrics_handler.go -destination ./api-server/api/metrics/mock/metrics_handler_mock.go -package mock
	mockgen -source ./api-server/api/environments/job_handler.go -destination ./api-server/api/environments/mock/job_handler_mock.go -package mock
	mockgen -source ./api-server/api/environments/environment_handler.go -destination ./api-server/api/environments/mock/environment_handler_mock.go -package mock
	mockgen -source ./api-server/api/utils/tlsvalidation/interface.go -destination ./api-server/api/utils/tlsvalidation/mock/tls_secret_validator_mock.go -package mock
	mockgen -source ./api-server/api/events/event_handler.go -destination ./api-server/api/events/mock/event_handler_mock.go -package mock
	mockgen -source ./api-server/api/environmentvariables/env_vars_handler.go -destination ./api-server/api/environmentvariables/env_vars_handler_mock.go -package environmentvariables
	mockgen -source ./api-server/api/utils/token/validator.go -destination ./api-server/api/utils/token/mock/validator_mock.go -package mock


.PHONY: tidy
tidy:
	go mod tidy

.PHONY: build-pipeline
build-pipeline:
	docker buildx build -t $(DOCKER_REGISTRY)/radix-pipeline:$(VERSION) -t $(DOCKER_REGISTRY)/radix-pipeline:$(BRANCH)-$(VERSION) -t $(DOCKER_REGISTRY)/radix-pipeline:$(TAG) --platform linux/arm64,linux/amd64 -f pipeline.Dockerfile .

.PHONY: deploy-pipeline
deploy-pipeline:
	az acr login --name $(CONTAINER_REPO) --subscription S941-Radix-Development
	docker buildx build -t $(DOCKER_REGISTRY)/radix-pipeline:$(VERSION) -t $(DOCKER_REGISTRY)/radix-pipeline:$(BRANCH)-$(VERSION) -t $(DOCKER_REGISTRY)/radix-pipeline:$(TAG) --platform linux/arm64,linux/amd64 -f pipeline.Dockerfile --push .

.PHONY: deploy-pipeline-arm64
deploy-pipeline-arm64:
	az acr login --name $(CONTAINER_REPO) --subscription S941-Radix-Development
	docker buildx build -t $(DOCKER_REGISTRY)/radix-pipeline:$(VERSION) -t $(DOCKER_REGISTRY)/radix-pipeline:$(BRANCH)-$(VERSION) -t $(DOCKER_REGISTRY)/radix-pipeline:$(TAG) --platform linux/arm64 -f pipeline.Dockerfile --push .

.PHONY: build-operator
build-operator:
	docker buildx build -t $(DOCKER_REGISTRY)/radix-operator:$(VERSION) -t $(DOCKER_REGISTRY)/radix-operator:$(BRANCH)-$(VERSION) -t $(DOCKER_REGISTRY)/radix-operator:$(TAG) --platform linux/arm64,linux/amd64 -f operator.Dockerfile . --no-cache

.PHONY: deploy-operator
deploy-operator:
	az acr login --name $(CONTAINER_REPO) --subscription S941-Radix-Development
	docker buildx build -t $(DOCKER_REGISTRY)/radix-operator:$(VERSION) -t $(DOCKER_REGISTRY)/radix-operator:$(BRANCH)-$(VERSION) -t $(DOCKER_REGISTRY)/radix-operator:$(TAG) --platform linux/arm64,linux/amd64 -f operator.Dockerfile --push . --no-cache

.PHONY: build-webhook
build-webhook:
	docker buildx build -t $(DOCKER_REGISTRY)/radix-webhook:$(VERSION) -t $(DOCKER_REGISTRY)/radix-webhook:$(BRANCH)-$(VERSION) -t $(DOCKER_REGISTRY)/radix-webhook:$(TAG) --platform linux/arm64,linux/amd64 -f webhook.Dockerfile . --no-cache

.PHONY: deploy-webhook
deploy-webhook:
	az acr login --name $(CONTAINER_REPO) --subscription S941-Radix-Development
	docker buildx build -t $(DOCKER_REGISTRY)/radix-webhook:$(VERSION) -t $(DOCKER_REGISTRY)/radix-webhook:$(BRANCH)-$(VERSION) -t $(DOCKER_REGISTRY)/radix-webhook:$(TAG) --platform linux/arm64,linux/amd64 -f webhook.Dockerfile --push .

.PHONY: deploy-easyauth
deploy-easyauth:
	az acr login --name $(CONTAINER_REPO) --subscription S941-Radix-Development
	docker buildx build -t $(DOCKER_REGISTRY)/radix-easyauth:$(VERSION) -t $(DOCKER_REGISTRY)/radix-easyauth:$(BRANCH)-$(VERSION) -t $(DOCKER_REGISTRY)/radix-easyauth:$(TAG) --platform linux/arm64,linux/amd64 -f easyauth.Dockerfile --push .

.PHONY: build-api-server
build-api-server:
	docker buildx build -t $(DOCKER_REGISTRY)/radix-api-server:$(VERSION) -t $(DOCKER_REGISTRY)/radix-api-server:$(BRANCH)-$(VERSION) -t $(DOCKER_REGISTRY)/radix-api-server:$(TAG) --platform linux/arm64,linux/amd64 -f api-server.Dockerfile . --no-cache

.PHONY: deploy-api-server
deploy-api-server: 
	az acr login --name $(CONTAINER_REPO) --subscription S941-Radix-Development
	docker buildx build -t $(DOCKER_REGISTRY)/radix-api-server:$(VERSION) -t $(DOCKER_REGISTRY)/radix-api-server:$(BRANCH)-$(VERSION) -t $(DOCKER_REGISTRY)/radix-api-server:$(TAG) --platform linux/arm64,linux/amd64 -f api-server.Dockerfile --push .

.PHONY: build-job-scheduler
build-job-scheduler:
	docker buildx build -t $(DOCKER_REGISTRY)/radix-job-scheduler:$(VERSION) -t $(DOCKER_REGISTRY)/radix-job-scheduler:$(BRANCH)-$(VERSION) -t $(DOCKER_REGISTRY)/radix-job-scheduler:$(TAG) --platform linux/arm64,linux/amd64 -f job-scheduler.Dockerfile .

.PHONY: deploy-job-scheduler
deploy-job-scheduler:
	az acr login --name $(CONTAINER_REPO) --subscription S941-Radix-Development
	docker buildx build -t $(DOCKER_REGISTRY)/radix-job-scheduler:$(VERSION) -t $(DOCKER_REGISTRY)/radix-job-scheduler:$(BRANCH)-$(VERSION) -t $(DOCKER_REGISTRY)/radix-job-scheduler:$(TAG) --platform linux/arm64,linux/amd64 -f job-scheduler.Dockerfile --push .

ROOT_PACKAGE=github.com/equinor/radix-operator
CUSTOM_RESOURCE_NAME=radix
CUSTOM_RESOURCE_VERSION=v1

.PHONY: swagger
swagger: swagger-job-scheduler swagger-api-server

.PHONY: swagger-job-scheduler
swagger-job-scheduler: SHELL:=/bin/bash
swagger-job-scheduler: bootstrap
	cd job-scheduler && swagger generate spec -o ./swaggerui/html/swagger.json --scan-models --exclude-deps
	cd job-scheduler && swagger validate ./swaggerui/html/swagger.json

# This make command is only needed for local testing now
# we also do make swagger inside Dockerfile
.PHONY: swagger-api-server
swagger-api-server: SHELL:=/bin/bash
swagger-api-server: bootstrap
	cd api-server && swagger generate spec -o ./swaggerui/html/swagger.json --scan-models --exclude-deps
	cd api-server && swagger validate ./swaggerui/html/swagger.json

.PHONY: code-gen
code-gen: bootstrap
	./hack/update-codegen.sh

.PHONY: helmresources
helmresources: temp-resources radixregistration-crd radixapplication-crd radixbatch-crd radixdnsalias-crd radixdeployment-crd radixalert-crd radixenvironment-crd radixjob-crd delete-temp-resources

.PHONY: radixregistration-crd
radixregistration-crd: temp-resources
	cp $(CRD_TEMP_DIR)radix.equinor.com_radixregistrations.yaml $(CRD_CHART_DIR)radixregistration.yaml

.PHONY: radixapplication-crd
radixapplication-crd: temp-resources
	cp $(CRD_TEMP_DIR)radix.equinor.com_radixapplications.yaml $(CRD_CHART_DIR)radixapplication.yaml
	yq eval '.spec.versions[0].schema.openAPIV3Schema' -ojson $(CRD_CHART_DIR)radixapplication.yaml | jq 'del(.properties.status)' > $(JSON_SCHEMA_DIR)radixapplication.json

.PHONY: radixbatch-crd
radixbatch-crd: temp-resources
	cp $(CRD_TEMP_DIR)radix.equinor.com_radixbatches.yaml $(CRD_CHART_DIR)radixbatch.yaml

.PHONY: radixdeployment-crd
radixdeployment-crd: temp-resources
	cp $(CRD_TEMP_DIR)radix.equinor.com_radixdeployments.yaml $(CRD_CHART_DIR)radixdeployment.yaml

.PHONY: radixdnsalias-crd
radixdnsalias-crd: temp-resources
	cp $(CRD_TEMP_DIR)radix.equinor.com_radixdnsaliases.yaml $(CRD_CHART_DIR)radixdnsalias.yaml

.PHONY: radixalert-crd
radixalert-crd: temp-resources
	cp $(CRD_TEMP_DIR)radix.equinor.com_radixalerts.yaml $(CRD_CHART_DIR)radixalert.yaml

.PHONY: radixenvironment-crd
radixenvironment-crd: temp-resources
	cp $(CRD_TEMP_DIR)radix.equinor.com_radixenvironments.yaml $(CRD_CHART_DIR)radixenvironment.yaml

.PHONY: radixjob-crd
radixjob-crd: temp-resources
	cp $(CRD_TEMP_DIR)radix.equinor.com_radixjobs.yaml $(CRD_CHART_DIR)radixjob.yaml

.PHONY: temp-resources
temp-resources: bootstrap
	controller-gen +crd:crdVersions=v1 paths=./pkg/apis/radix/v1/ output:dir:=$(CRD_TEMP_DIR)

.PHONY: delete-temp-resources
delete-temp-resources:
	rm -rf $(CRD_TEMP_DIR)

.PHONY: lint
lint: lint-fmt lint-golangci lint-helm

lint-fmt: bootstrap
	go fmt ./...

lint-golangci: bootstrap
	golangci-lint run

HELM-ARGS:= \
	--set rbac.createApp.groups[0]=platform-users \
	--set config.common.appAliasBaseURL=app.radix.example.com \
	--set config.common.dnsZone=radix.example.com \
	--set config.common.clusterName=mycluster \
	--set config.common.clusterType=dev \
	--set-string config.operator.azureKeyVaultTenantID=1234 \
	--set config.common.certificateAutomation.defaultIssuer=digicert \
	--set config.common.certificateAutomation.issuers.digicert.clusterIssuerName=digicert-http01-gateway \
	--set config.common.certificateAutomation.issuers.digicert.duration=2160h \
	--set config.common.certificateAutomation.issuers.digicert.renewBefore=768h \
	--set config.operator.gateway.name=radix \
	--set config.operator.gateway.namespace=istio \
	--set config.pipelineRunner.cacheContainerRegistry=cache.example.com \
	--set config.pipelineRunner.containerRegistry=build.example.com \
	--set config.apiServer.prometheusUrl=http://prometheus.svc \
	--set config.apiServer.authenticators.azure.issuer=https://sts.windows.net/3aa4a235-b6e2-48d5-9195-7fcf05b459b0/ \
	--set config.apiServer.authenticators.azure.audience=6dae42f8-4368-4678-94ff-3960e28e3630

EASYAUTH-HELM-ARGS:= \
	--set config.clusterName=mycluster \
	--set config.dnsZone=radix.example.com \
	--set config.issuerUrl=https://simpleauth.radix.equinor.com \
	--set config.appAliasBaseURL=app.radix.example.com \
	--set dex.config.storage.type=postgres \
	--set dex.config.storage.config.host=postgres.example.com \
	--set dex.httpRoute.parentRefs[0].name=gateway

# Renders the RBAC for Dex Kubernetes storage
EASYAUTH-K8S-STORAGE-HELM-ARGS:= \
	--set config.clusterName=mycluster \
	--set config.dnsZone=radix.example.com \
	--set config.issuerUrl=https://simpleauth.radix.equinor.com \
	--set config.appAliasBaseURL=app.radix.example.com \
	--set dex.config.storage.type=kubernetes \
	--set dex.config.storage.config.inCluster=true \
	--set dex.httpRoute.parentRefs[0].name=gateway

.PHONY: lint-helm
lint-helm: lint-helm-operator lint-helm-easyauth

.PHONY: lint-helm-operator
lint-helm-operator: bootstrap
	helm lint ./charts/radix-operator $(HELM-ARGS)

.PHONY: lint-helm-easyauth
lint-helm-easyauth: bootstrap
	helm lint ./charts/radix-easyauth $(EASYAUTH-HELM-ARGS)
	helm lint ./charts/radix-easyauth $(EASYAUTH-K8S-STORAGE-HELM-ARGS)

.PHONY: helm-render
helm-render:
	helm template ./charts/radix-operator $(HELM-ARGS)

.PHONY: helm-render-easyauth
helm-render-easyauth:
	helm template ./charts/radix-easyauth $(EASYAUTH-HELM-ARGS)

.PHONY: generate
generate: bootstrap bootstrap-e2e code-gen helmresources mocks swagger

.PHONY: verify-generate
verify-generate: bootstrap tidy generate
	git diff --exit-code

HAS_GOLANGCI_LINT  := $(shell command -v golangci-lint;)
HAS_MOCKGEN        := $(shell command -v mockgen;)
HAS_CONTROLLER_GEN := $(shell command -v controller-gen;)
HAS_YQ             := $(shell command -v yq;)
HAS_SWAGGER        := $(shell command -v swagger;)

.PHONY: bootstrap
bootstrap: 
ifndef HAS_GOLANGCI_LINT
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
endif
ifndef HAS_MOCKGEN
	go install go.uber.org/mock/mockgen@v0.6.0
endif
ifndef HAS_CONTROLLER_GEN
	go install sigs.k8s.io/controller-tools/cmd/controller-gen@v0.20.0
endif
ifndef HAS_YQ
	go install github.com/mikefarah/yq/v4@latest
endif
ifndef HAS_SWAGGER
	go install github.com/go-swagger/go-swagger/cmd/swagger@v0.36.6
endif

E2E_ASSETS_DIR             := ./e2e/internal/manifests
E2E_CERT_MANAGER_VERSION   := v1.21.2
E2E_KEDA_VERSION           := 2.20.1
E2E_PROMETHEUS_OP_VERSION  := v0.82.0
E2E_GATEWAY_API_VERSION    := v1.5.1

.PHONY: bootstrap-e2e
bootstrap-e2e:
	curl -fsSL -o $(E2E_ASSETS_DIR)/cert-manager.yaml https://github.com/cert-manager/cert-manager/releases/download/$(E2E_CERT_MANAGER_VERSION)/cert-manager.yaml
	curl -fsSL -o $(E2E_ASSETS_DIR)/keda-crds.yaml https://github.com/kedacore/keda/releases/download/v$(E2E_KEDA_VERSION)/keda-$(E2E_KEDA_VERSION)-crds.yaml
	curl -fsSL -o $(E2E_ASSETS_DIR)/prometheus-operator-stripped-down-crds.yaml https://github.com/prometheus-operator/prometheus-operator/releases/download/$(E2E_PROMETHEUS_OP_VERSION)/stripped-down-crds.yaml
	curl -fsSL -o $(E2E_ASSETS_DIR)/gateway-api-standard-install.yaml https://github.com/kubernetes-sigs/gateway-api/releases/download/$(E2E_GATEWAY_API_VERSION)/standard-install.yaml
