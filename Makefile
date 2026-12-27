APP_NAME := aqueduct
MODULE := github.com/vishalpatil20/$(APP_NAME)
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || echo unknown)
LDFLAGS := -s -w -X $(MODULE)/internal/version.Version=$(VERSION) -X $(MODULE)/internal/version.Commit=$(COMMIT) -X $(MODULE)/internal/version.BuildDate=$(BUILD_DATE)

IMAGE ?= $(APP_NAME):$(VERSION)
CHART_DIR := deploy/helm/$(APP_NAME)
BIN_DIR := bin

ifeq ($(OS),Windows_NT)
SHELL := cmd.exe
BIN_EXT := .exe
else
BIN_EXT :=
endif

.PHONY: help build build-migrate build-seed test race vet lint tidy docker-build compose-up compose-down migrate seed helm-lint helm-template helm-package tf-fmt tf-validate kind-create kind-delete loadtest-records loadtest-webhook

help:
	@echo "Targets: build test race vet tidy docker-build compose-up compose-down migrate seed helm-lint helm-template helm-package tf-fmt tf-validate kind-create kind-delete loadtest-records loadtest-webhook"

build:
	go build -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$(APP_NAME)$(BIN_EXT) ./cmd/$(APP_NAME)

build-migrate:
	go build -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/migrate$(BIN_EXT) ./cmd/migrate

build-seed:
	go build -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/seed$(BIN_EXT) ./cmd/seed

test:
	go test -v ./...

race:
	go test -race -count=1 ./...

vet:
	go vet ./...

lint: vet helm-lint tf-fmt

tidy:
	go mod tidy

docker-build:
	docker build --build-arg APP_NAME=$(APP_NAME) --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg BUILD_DATE=$(BUILD_DATE) -t $(IMAGE) .

compose-up:
	docker compose up --build -d

compose-down:
	docker compose down -v

migrate:
	go run ./cmd/migrate

seed:
	go run ./cmd/seed

helm-lint:
	helm lint $(CHART_DIR)

helm-template:
	helm template $(APP_NAME) $(CHART_DIR) -f $(CHART_DIR)/values-kind.yaml

helm-package:
	helm package $(CHART_DIR) -d dist

tf-fmt:
	terraform fmt -check -recursive deploy/terraform

tf-validate:
	terraform -chdir=deploy/terraform/envs/demo validate

kind-create:
	kind create cluster --name $(APP_NAME) --config deploy/kind/kind-config.yaml

kind-delete:
	kind delete cluster --name $(APP_NAME)

loadtest-records:
	k6 run loadtest/records.js

loadtest-webhook:
	k6 run loadtest/webhook.js
