#!/bin/bash
set -e

# ==============================================================================
# Build & Push Container Image to Code Cipta Private Registry
# Registry: registry.codecipta.web.id
# Target:   registry.codecipta.web.id/heidiweb:latest
# ==============================================================================

REGISTRY="registry.codecipta.web.id"
IMAGE_NAME="heidiweb"
TAG="latest"
FULL_IMAGE="${REGISTRY}/${IMAGE_NAME}:${TAG}"
TARGET_PLATFORM="${TARGET_PLATFORM:-linux/amd64}"
DOCKERFILE="${DOCKERFILE:-Dockerfile}"

# 1. Detect Container Engine (Podman or Docker)
if [ -n "$CONTAINER_ENGINE" ]; then
    ENGINE="$CONTAINER_ENGINE"
elif command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then
    ENGINE="docker"
elif command -v podman >/dev/null 2>&1; then
    ENGINE="podman"
elif command -v docker >/dev/null 2>&1; then
    ENGINE="docker"
else
    echo "❌ Error: Docker maupun Podman tidak ditemukan di PATH."
    exit 1
fi

echo "=================================================="
echo "🐳 CODE CIPTA CONTAINER BUILD & PUSH SCRIPT"
echo "=================================================="
echo "🔧 Engine       : $ENGINE"
echo "📦 Image Target : $FULL_IMAGE"
echo "🎯 Platform     : $TARGET_PLATFORM"
echo "📄 Dockerfile   : $DOCKERFILE"
echo "=================================================="

# Check Dockerfile existence
if [ ! -f "$DOCKERFILE" ]; then
    echo "❌ Error: File $DOCKERFILE tidak ditemukan di direktori ini."
    exit 1
fi

# Optional: Run tests first to ensure build stability
if [ "$1" != "--skip-tests" ] && [ "$SKIP_TESTS" != "true" ]; then
    echo ""
    echo "🧪 Menjalankan pengujian (go test ./...)..."
    if command -v go >/dev/null 2>&1; then
        go test ./... -count=1
        echo "✅ Semua tes lolos!"
    else
        echo "⚠️ Go tidak ditemukan di PATH, melewati tes lokal."
    fi
else
    echo "⏩ Melewati tahap pengujian (--skip-tests)."
fi

# 2. Build Container Image
echo ""
echo "🔨 Membangun container image ($FULL_IMAGE)..."
BUILD_ARGS=(
    build
    --platform "$TARGET_PLATFORM"
    -f "$DOCKERFILE"
    -t "$FULL_IMAGE"
)

if [ "$1" == "--no-cache" ] || [ "$2" == "--no-cache" ]; then
    echo "⚡ Menggunakan opsi --no-cache"
    BUILD_ARGS+=(--no-cache)
fi

BUILD_ARGS+=(.)

"$ENGINE" "${BUILD_ARGS[@]}"

echo "✅ Berhasil membangun image: $FULL_IMAGE"

# 3. Check / Prompt Registry Authentication
echo ""
echo "🔐 Memeriksa autentikasi ke registry $REGISTRY..."
NEED_LOGIN=false

# If credentials provided via ENV, login automatically
if [ -n "$REGISTRY_USER" ] && [ -n "$REGISTRY_PASSWORD" ]; then
    echo "🔑 Melakukan login otomatis menggunakan REGISTRY_USER & REGISTRY_PASSWORD..."
    echo "$REGISTRY_PASSWORD" | "$ENGINE" login "$REGISTRY" -u "$REGISTRY_USER" --password-stdin
fi

# 4. Push Image to Registry
echo ""
echo "🚀 Mendorong (push) image ke $REGISTRY..."
if ! "$ENGINE" push "$FULL_IMAGE"; then
    echo ""
    echo "⚠️ Push gagal! Kemungkinan Anda belum login ke registry."
    echo "👉 Silakan login terlebih dahulu:"
    echo "   $ENGINE login $REGISTRY"
    read -rp "Ingin mencoba login sekarang? (y/N): " DO_LOGIN
    if [[ "$DO_LOGIN" =~ ^[Yy]$ ]]; then
        "$ENGINE" login "$REGISTRY"
        echo "🔄 Mencoba push kembali..."
        "$ENGINE" push "$FULL_IMAGE"
    else
        echo "❌ Push dibatalkan."
        exit 1
    fi
fi

echo ""
echo "=================================================="
echo "🎉 Sukses! Image berhasil dipush ke registry:"
echo "   $FULL_IMAGE"
echo ""
echo "💡 Untuk mendeploy di VPS, jalankan:"
echo "   ./deploy.sh 4"
echo "   (atau ./deploy.sh heidiweb)"
echo "=================================================="
