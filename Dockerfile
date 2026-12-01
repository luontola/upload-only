# The build stage runs on the build machine's platform and cross-compiles for the target platform.
FROM --platform=$BUILDPLATFORM golang:1-trixie AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG TARGETOS TARGETARCH
RUN go generate ./... \
 && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/upload-only . \
 && mkdir /out/data

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/upload-only /upload-only
# A new named volume gets the owner of this folder, so the nonroot user (65532) can write to it.
COPY --from=build --chown=65532:65532 /out/data /data
# One variable for each ENV line: a test reads these as the defaults that README.md documents.
ENV DATA_DIR=/data
ENV CONFIG_FILE=/data/config.json
VOLUME /data
EXPOSE 8080
ENTRYPOINT ["/upload-only"]
