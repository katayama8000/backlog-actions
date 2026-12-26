.DEFAULT_GOAL := help

DEPLOY := deploy/compose
ROLES := server worker
PREPARE := $(if $(wildcard RELEASE_IMAGE),pull,build)
COMPOSE = docker compose --env-file $(DEPLOY)/$*.env -f $(DEPLOY)/$*.yaml

.PHONY: help build test vet
help:
	@printf '%s\n' \
	  $(if $(wildcard RELEASE_IMAGE),,'Local development: make build | test | vet') \
	  'Job network: make packages-up | packages-down | internet-up | internet-down' \
	  'Self-hosting: make server-<action> or make worker-<action>' \
	  '  init    Copy the example env file unless one already exists' \
	  '  check   Validate the Compose configuration' \
	  '  up      Validate, $(PREPARE) and start the stack, then wait for health' \
	  '  ps      Show service status' \
	  '  logs    Follow the last 100 log lines and new output' \
	  '  down    Stop the stack and retain volumes' \
	  'See deploy/compose/README.md for secrets, SSH and HTTPS setup.'

build:
	go build -o backlog-actions .

test:
	go test ./...

vet:
	go vet ./...

.PHONY: $(foreach role,$(ROLES),$(addprefix $(role)-,init check up ps logs down))

$(addsuffix -init,$(ROLES)): %-init:
	test -e $(DEPLOY)/$*.env || cp -n $(DEPLOY)/$*.env.example $(DEPLOY)/$*.env

$(addsuffix -check,$(ROLES)): %-check:
	$(COMPOSE) config -q

$(addsuffix -up,$(ROLES)): %-up: %-check
	$(COMPOSE) $(PREPARE) $*
	$(COMPOSE) up -d --no-build --pull never --wait

$(addsuffix -ps,$(ROLES)): %-ps:
	$(COMPOSE) ps

$(addsuffix -logs,$(ROLES)): %-logs:
	$(COMPOSE) logs --tail=100 --follow

$(addsuffix -down,$(ROLES)): %-down:
	$(COMPOSE) down

PROXY_COMPOSE = PROXY_MODE=$(MODE) docker compose $(if $(wildcard $(DEPLOY)/worker.env),--env-file $(DEPLOY)/worker.env) -f $(DEPLOY)/packages/compose.yaml
packages-up packages-down: MODE := packages
internet-up internet-down: MODE := internet

.PHONY: packages-up packages-down internet-up internet-down
packages-up internet-up:
	$(PROXY_COMPOSE) build registry runner
	$(PROXY_COMPOSE) up -d --wait registry

packages-down internet-down:
	$(PROXY_COMPOSE) down
