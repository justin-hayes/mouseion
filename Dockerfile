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

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/mouseion-server /mouseion-server
# Distroless's nonroot account is 65532:65532; name it explicitly so the
# deployment can assert the image's user, and pin TMPDIR so acquisition files
# use the writable /tmp mount under a read-only root filesystem.
ENV TMPDIR=/tmp
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/mouseion-server"]
