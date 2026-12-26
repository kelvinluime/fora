.PHONY: run test docker docker-build docker-run

ifneq (,$(wildcard .env))
    include .env
    export
endif

run:
	GOWORK=off go run .

test:
	GOWORK=off go test ./...

docker: docker-build docker-run

docker-build:
	docker build -t fora .

docker-run:
	@mkdir -p .docker-data
	@docker run -it --rm \
		-e TRELLO_API_KEY=$(TRELLO_API_KEY) \
		-e TRELLO_API_TOKEN=$(TRELLO_API_TOKEN) \
		-v $(PWD)/.docker-data:/home/fora/.fora \
		fora
