.PHONY: run debug build test docker run-docker

run:
	cargo run

debug:
	JALLA_DEBUG_PRETTY_RESPONSE=1 RUST_LOG=jalla::request=debug,jalla::response=debug,jalla::error=debug,jalla::proxy=debug,jalla::auth=debug,tower_http=debug cargo run

build:
	cargo build

test:
	cargo test

docker:
	docker build -t jalla:prod .

run-docker: docker
	docker run --rm -p 8787:8787 --name jalla jalla:prod
