# syntax=docker/dockerfile:1.7

FROM rust:1.88-alpine AS chef

WORKDIR /app

RUN apk add --no-cache musl-dev openssl-dev openssl-libs-static pkgconfig

RUN cargo install --locked cargo-chef

FROM chef AS planner

COPY Cargo.toml ./
COPY src ./src
COPY benches ./benches

RUN cargo chef prepare --recipe-path recipe.json

FROM chef AS builder

COPY --from=planner /app/recipe.json recipe.json
COPY Cargo.toml ./
COPY Cargo.lock ./
COPY benches ./benches

RUN --mount=type=cache,id=jalla-cargo-registry,target=/usr/local/cargo/registry,sharing=locked \
    --mount=type=cache,id=jalla-cargo-git,target=/usr/local/cargo/git/db,sharing=locked \
    --mount=type=cache,id=jalla-target,target=/cargo-target,sharing=locked \
    CARGO_TARGET_DIR=/cargo-target cargo chef cook --release --recipe-path recipe.json

COPY src ./src

RUN --mount=type=cache,id=jalla-cargo-registry,target=/usr/local/cargo/registry,sharing=locked \
    --mount=type=cache,id=jalla-cargo-git,target=/usr/local/cargo/git/db,sharing=locked \
    --mount=type=cache,id=jalla-target,target=/cargo-target,sharing=locked \
    CARGO_TARGET_DIR=/cargo-target cargo build --release --locked --bin jalla \
    && cp /cargo-target/release/jalla /app/jalla \
    && strip /app/jalla

FROM alpine:3.20 AS certs

RUN apk add --no-cache ca-certificates

FROM scratch AS jalla

COPY --from=certs /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=builder /app/jalla /jalla

EXPOSE 8787

LABEL jalla="true"

ENTRYPOINT ["/jalla"]
