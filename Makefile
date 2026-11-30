.PHONY: board hub docker test

# Local Hub (Go API + SPA from web/dist). Secrets stay under board/.
board hub:
	bash board/start.sh

docker:
	bash scripts/hub_docker.sh

test:
	cd server && go test ./...

