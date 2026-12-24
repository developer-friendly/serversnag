# syntax=docker/dockerfile:1@sha256:572cebbc2b15e6f84c077742952674889cb63cd5e9b80abdffcbe587b6f19183
# VITE_POSTHOG_KEY is a project key that ships in every page, not a secret.
# check=skip=SecretsUsedInArgOrEnv

# ServerSnag in one image: the API and the site it serves, on one port.
#
#   docker build -t serversnag .
#
# The site is built without an operator, an origin or analytics, so the image
# speaks for whoever runs it. To build one that names you, pass the VITE_*
# build arguments below (README, "Self-hosting").

FROM --platform=$BUILDPLATFORM oven/bun:1.4.5-alpine@sha256:da816670775f4c2b4e990b6b1847cf5540dcdc721a42033dd331ce7a88ba6a3b AS site
WORKDIR /src
COPY package.json bun.lock bunfig.toml ./
RUN bun install --frozen-lockfile
COPY index.html tsconfig.json env.d.ts vite.config.ts ./
COPY public public
COPY shared shared
COPY src src
# Empty VITE_API_BASE_URL: the page calls the origin it came from.
ARG VITE_SITE_URL="" \
    VITE_API_BASE_URL="" \
    VITE_MCP_URL="" \
    VITE_LEGAL_NAME="" \
    VITE_LEGAL_REGISTRY_CODE="" \
    VITE_LEGAL_ADDRESS="" \
    VITE_PRIVACY_EMAIL="" \
    VITE_POSTHOG_KEY="" \
    VITE_POSTHOG_HOST=""
# _headers is for static hosts, and the server compresses nothing it was not
# asked to: neither belongs in the binary.
RUN bun run build && rm dist/_headers && find dist -name '*.br' -delete

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY main.go ./
COPY cmd cmd
COPY internal internal
COPY --from=site /src/dist internal/web/dist
ARG TARGETOS TARGETARCH
# VERSION may carry the tag's leading v; the binary reports it without.
ARG VERSION=dev COMMIT=none DATE=unknown
# The webui tag puts the site in the binary; the release binaries are built without it.
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -tags webui \
      -ldflags "-s -w -X main.version=${VERSION#v} -X main.commit=$COMMIT -X main.date=$DATE" \
      -o /out/serversnag . \
    && mkdir /out/data

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/serversnag /usr/local/bin/serversnag
# The database lives here: mount a volume, or the alerts go with the container.
COPY --from=build --chown=nonroot:nonroot /out/data /data
ENV HTTP_ADDR=0.0.0.0:8080 \
    DATABASE_PATH=/data/serversnag.db
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/serversnag"]
