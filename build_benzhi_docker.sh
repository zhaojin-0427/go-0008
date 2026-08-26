#!/bin/bash
set -euo pipefail

IMAGE_NAME=${1:-water-pipeline-isolation-verification}
DOCKER_PLATFORM=${2:-linux/amd64}
BUILDX_BUILDER=${BUILDX_BUILDER:-default}
GO_BASE_IMAGE=${GO_BASE_IMAGE:-}
GO_IMAGE_PREFIX="${GO_PIPELINE_DOCKER_GOLANG_IMAGE_PREFIX:-docker.1ms.run/library}"
if [[ -z "$GO_BASE_IMAGE" && -n "$GO_IMAGE_PREFIX" ]]; then
  GO_BASE_IMAGE="${GO_IMAGE_PREFIX%/}/golang:1.25.6"
fi
GO_BASE_IMAGE=${GO_BASE_IMAGE:-golang:1.25.6}
DOCKER_SERVER_OS="$(docker version --format '{{.Server.Os}}' 2>/dev/null || true)"
DOCKER_SERVER_ARCH="$(docker version --format '{{.Server.Arch}}' 2>/dev/null || true)"
case "$DOCKER_SERVER_ARCH" in
  x86_64) DOCKER_SERVER_ARCH="amd64" ;;
  aarch64) DOCKER_SERVER_ARCH="arm64" ;;
esac
BUILD_PLATFORM=${GO_PIPELINE_DOCKER_BUILD_PLATFORM:-${DOCKER_SERVER_OS:-linux}/${DOCKER_SERVER_ARCH:-amd64}}
TARGETOS=${DOCKER_PLATFORM%%/*}
TARGETARCH=${DOCKER_PLATFORM#*/}

if docker buildx version >/dev/null 2>&1; then
  docker buildx build --builder "$BUILDX_BUILDER" --load --progress plain --platform "$DOCKER_PLATFORM" --build-arg "GO_BASE_IMAGE=$GO_BASE_IMAGE" --build-arg "BUILDPLATFORM=$BUILD_PLATFORM" --build-arg "TARGETOS=$TARGETOS" --build-arg "TARGETARCH=$TARGETARCH" -f benzhi.Dockerfile -t "$IMAGE_NAME:latest" .
else
  docker build --platform "$DOCKER_PLATFORM" --build-arg "GO_BASE_IMAGE=$GO_BASE_IMAGE" --build-arg "BUILDPLATFORM=$BUILD_PLATFORM" --build-arg "TARGETOS=$TARGETOS" --build-arg "TARGETARCH=$TARGETARCH" -f benzhi.Dockerfile -t "$IMAGE_NAME:latest" .
fi

echo ""
echo "Docker image '$IMAGE_NAME:latest' built successfully."
echo ""
echo "Next step: docker run --rm -it $IMAGE_NAME:latest"
