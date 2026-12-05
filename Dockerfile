# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine AS build

ARG TARGETOS
ARG TARGETARCH

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN chmod +x scripts/*.sh \
	&& ./scripts/build-web.sh \
	&& ./scripts/verify-reproducible-wasm.sh

RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
	-trimpath \
	-buildvcs=false \
	-ldflags="-s -w -buildid=" \
	-o /out/timeserver \
	.

FROM gcr.io/distroless/static-debian12:nonroot

LABEL org.opencontainers.image.title="timeserver" \
	org.opencontainers.image.description="Lightweight GSTime & GSTimeAssure HTTP time server with reproducible Go WebAssembly UI" \
	org.opencontainers.image.source="https://github.com/lemon-mint/timeserver" \
	org.opencontainers.image.licenses="MIT"

COPY --from=build /out/timeserver /timeserver

EXPOSE 8080
USER nonroot:nonroot

ENTRYPOINT ["/timeserver"]
