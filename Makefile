.PHONY: board hub deploy docker test

# Local Hub (Go API + SPA from web/dist). Secrets stay under board/.
board hub:
	bash board/start.sh

docker:
	bash scripts/hub_docker.sh

test:
	cd server && go test ./...

deploy:
	@echo "Production deploys via Cloud Build. See docs/deploy.md"
	docker compose up -d --build
