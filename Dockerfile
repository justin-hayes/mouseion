# Dockerfile for the mouseion Go web server.
# Builds the server binary from source; migrations are embedded in the binary.
FROM golang:1.27.5 AS build
WORKDIR /src
# Cache module deps first
COPY go.mod go.sum ./
RUN go mod download
# Copy source + committed templ views + generated protobuf + embedded migrations
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY calibre-plugin/ ./calibre-plugin/
COPY koreader/ ./koreader/
COPY proto/ ./proto/
COPY gen/ ./gen/
COPY migrations/ ./migrations/
RUN CGO_ENABLED=0 go build -o /out/mouseion-server ./cmd/server
# The Library file directory, created here because the final image has no shell.
# A named volume mounted over it takes on its ownership, so the nonroot user can write it.
RUN mkdir -p /out/library-files

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/mouseion-server /mouseion-server
COPY --from=build --chown=nonroot:nonroot /out/library-files /var/lib/mouseion/library-files
EXPOSE 8080
ENTRYPOINT ["/mouseion-server"]
