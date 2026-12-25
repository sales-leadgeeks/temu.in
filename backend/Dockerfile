# syntax=docker/dockerfile:1.6
FROM golang:1.27.5-alpine AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/api ./cmd/migrate ./cmd/backup

FROM builder AS dev-builder
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 GOOS=linux go build -o /out/ ./cmd/seed ./cmd/fakes

# Development helpers only: the seed and the stand-ins for Midtrans,
# Google and WhatsApp. Nothing in
# the production stage comes from here.
FROM gcr.io/distroless/static-debian12:nonroot AS dev-tools
COPY --from=dev-builder /out/seed /out/fakes /bin/
USER nonroot:nonroot

# Makes and restores backups, and brings the tools of the same PostgreSQL version.
FROM postgres:16.16-trixie AS backup
COPY --from=builder /out/backup /bin/
# gosu changes the user when the database starts. Nothing here needs it, and it
# carries old advisories.
RUN rm /usr/local/bin/gosu && mkdir /backups && chown postgres:postgres /backups
VOLUME /backups
USER postgres
ENTRYPOINT ["/bin/backup"]
CMD ["run"]

# Last stage, so it is what a plain `docker build` produces.
FROM gcr.io/distroless/static-debian12:nonroot AS production
ENV APP_ENV=production PORT=8080
COPY --from=builder /out/api /out/migrate /bin/
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/bin/api"]
