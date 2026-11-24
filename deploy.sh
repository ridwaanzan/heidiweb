#!/bin/bash
set -e

# ==========================================================
# Multi-Service Interactive Deployment Script
# Supports:
#   1) Sistem Travel (demo.sistemtravelmurah.web.id)
#   2) Code Cipta Web (codecipta.web.id)
#   3) Apopos App / Kasir Spesial (kasirspesial.web.id)
#   4) HeidiWeb Database Manager (heidiweb.codecipta.web.id)
#   5) Deploy Semua (All 4 Services)
#
# Container Engine: Auto-detects Podman or Docker
# ==========================================================

# ----------------- Container Engine Detection -----------------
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

deploy_sistemtravel() {
    local CONTAINER_NAME="sistemtravel"
    local IMAGE_NAME="registry.codecipta.web.id/sistemtravel:latest"

    echo ""
    echo "=========================================="
    echo "🚀 Deploying: $CONTAINER_NAME (via $ENGINE)"
    echo "=========================================="

    echo "⬇️  Pulling image: $IMAGE_NAME..."
    "$ENGINE" pull "$IMAGE_NAME"

    if [ "$("$ENGINE" ps -aq -f name=^/${CONTAINER_NAME}$)" ]; then
        echo "🛑 Removing old container: $CONTAINER_NAME..."
        "$ENGINE" rm -f "$CONTAINER_NAME"
    fi

    echo "▶️  Starting container: $CONTAINER_NAME..."
    "$ENGINE" run -d \
      --name "$CONTAINER_NAME" \
      --restart unless-stopped \
      --network traefik_default \
      --network backbone-network \
      -e APP_PORT=8081 \
      -e APP_NAME=SI-Travel \
      -e APP_ENV=production \
      -e BASE_URL=https://demo.sistemtravelmurah.web.id \
      -e TZ=Asia/Jakarta \
      -e DB_USER=codecipta \
      -e DB_PASSWORD='Jaster0409-@' \
      -e DB_HOST=mariadb \
      -e DB_PORT=3306 \
      -e DB_NAME=sistemtravel \
      -e AUTO_APPLY_DB_INDEXES=true \
      -e DB_TIMEOUT=5s \
      -e DB_READ_TIMEOUT=10s \
      -e DB_WRITE_TIMEOUT=10s \
      -e DB_MAX_OPEN_CONNS=25 \
      -e DB_MAX_IDLE_CONNS=10 \
      -e DB_CONN_MAX_LIFETIME_MINUTES=30 \
      -e DB_CONN_MAX_IDLE_MINUTES=10 \
      -e MENU_CACHE_TTL_SECONDS=60 \
      -e PRIVATE_FILE_URL_TTL_SECONDS=300 \
      -e JWT_SECRET=S3cr3t_K3y_For_Tr4v3l_Sys_2026 \
      -e ENCRYPTION_KEY=S3cr3t_Encrypt_K3y_Tr4v3l_2026 \
      -e SMTP_HOST=mail.sistemtravelmurah.web.id \
      -e SMTP_PORT=465 \
      -e SMTP_FROM_NAME=SI-Travel \
      -e SMTP_FROM_EMAIL=noreply@sistemtravelmurah.web.id \
      -e SMTP_PASSWORD=Jaster0409- \
      -e KIRIMWA_API_TOKEN="F1M7AK2Q9U_R~S_XyTR5LmXU74y~hzL@Wu1VM/BqeQyO7sXB-Ridwan" \
      -e KIRIMWA_API_BASE_URL=https://api.kirimwa.id/v1 \
      -e WHATSAPP_DEVICE_WINDOW_MINUTES=60 \
      -e WHATSAPP_DEVICE_MAX_PER_WINDOW=30 \
      -e WHATSAPP_DEVICE_COOLDOWN_SECONDS=20 \
      -e WHATSAPP_DEVICE_MAX_FAILURES_PER_WINDOW=5 \
      -e WHATSAPP_DEVICE_MAX_FAILURE_RATE_PCT=40 \
      -e WHATSAPP_BULK_BATCH_SIZE=5 \
      -e WHATSAPP_BULK_BATCH_COOLDOWN_SECONDS=30 \
      -e WHATSAPP_QUEUE_POLL_SECONDS=3 \
      -e WHATSAPP_QUEUE_STALE_SECONDS=300 \
      -e WHATSAPP_QUEUE_RETRY_DELAY_SECONDS=30 \
      -e WHATSAPP_QUEUE_MAX_ATTEMPTS=5 \
      -v sistemtravel-uploads:/app/uploads \
      --label "traefik.enable=true" \
      --label 'traefik.http.routers.sistemtravel.rule=Host(`demo.sistemtravelmurah.web.id`)' \
      --label "traefik.http.routers.sistemtravel.entrypoints=websecure" \
      --label "traefik.http.routers.sistemtravel.tls=true" \
      --label "traefik.http.routers.sistemtravel.tls.certresolver=le" \
      --label "traefik.http.services.sistemtravel.loadbalancer.server.port=8081" \
      "$IMAGE_NAME"

    echo "🔗 Connecting $CONTAINER_NAME to backbone-network..."
    "$ENGINE" network connect backbone-network "$CONTAINER_NAME" 2>/dev/null || true

    echo "✅ $CONTAINER_NAME deployed!"
}

deploy_codecipta_web() {
    local CONTAINER_NAME="codecipta-web"
    local IMAGE_NAME="registry.codecipta.web.id/codecipta-web:latest"

    echo ""
    echo "=========================================="
    echo "🚀 Deploying: $CONTAINER_NAME (via $ENGINE)"
    echo "=========================================="

    echo "⬇️  Pulling image: $IMAGE_NAME..."
    "$ENGINE" pull "$IMAGE_NAME"

    if [ "$("$ENGINE" ps -aq -f name=^/${CONTAINER_NAME}$)" ]; then
        echo "🛑 Removing old container: $CONTAINER_NAME..."
        "$ENGINE" rm -f "$CONTAINER_NAME"
    fi

    echo "▶️  Starting container: $CONTAINER_NAME..."
    "$ENGINE" run -d \
      --name "$CONTAINER_NAME" \
      --restart unless-stopped \
      --network traefik_default \
      -e GIN_MODE=release \
      -e PORT=8080 \
      -e DATABASE_PATH=/app/data/database.db \
      -e TZ=Asia/Jakarta \
      -v codecipta-web-data:/app/data \
      -v codecipta-web-uploads:/app/public/uploads \
      --label "traefik.enable=true" \
      --label 'traefik.http.routers.codecipta-web.rule=Host(`codecipta.web.id`) || Host(`www.codecipta.web.id`)' \
      --label "traefik.http.routers.codecipta-web.entrypoints=websecure" \
      --label "traefik.http.routers.codecipta-web.tls=true" \
      --label "traefik.http.routers.codecipta-web.tls.certresolver=le" \
      --label "traefik.http.services.codecipta-web.loadbalancer.server.port=8080" \
      "$IMAGE_NAME"

    echo "✅ $CONTAINER_NAME deployed!"
}

deploy_apopos_app() {
    local CONTAINER_NAME="apopos-app"
    local IMAGE_NAME="registry.codecipta.web.id/kasirspesial:latest"

    echo ""
    echo "=========================================="
    echo "🚀 Deploying: $CONTAINER_NAME (via $ENGINE)"
    echo "=========================================="

    echo "⬇️  Pulling image: $IMAGE_NAME..."
    "$ENGINE" pull "$IMAGE_NAME"

    if [ "$("$ENGINE" ps -aq -f name=^/${CONTAINER_NAME}$)" ]; then
        echo "🛑 Removing old container: $CONTAINER_NAME..."
        "$ENGINE" rm -f "$CONTAINER_NAME"
    fi

    echo "▶️  Starting container: $CONTAINER_NAME..."
    "$ENGINE" run -d \
      --name "$CONTAINER_NAME" \
      --network traefik_default \
      --network backbone-network \
      --restart always \
      --env-file .env \
      -e PORT=8083 \
      -e SQLITE_DIR=/app/data/tenants \
      -v apopos_tenants:/app/data/tenants \
      -v apopos_uploads:/app/assets/uploads \
      -l "traefik.enable=true" \
      -l "traefik.docker.network=traefik_default" \
      -l 'traefik.http.routers.apopos-http.rule=Host(`kasirspesial.web.id`) || Host(`www.kasirspesial.web.id`)' \
      -l "traefik.http.routers.apopos-http.entrypoints=web" \
      -l "traefik.http.routers.apopos-http.middlewares=apopos-redirect-ssl" \
      -l "traefik.http.middlewares.apopos-redirect-ssl.redirectscheme.scheme=https" \
      -l "traefik.http.middlewares.apopos-redirect-ssl.redirectscheme.permanent=true" \
      -l 'traefik.http.routers.apopos-https.rule=Host(`kasirspesial.web.id`) || Host(`www.kasirspesial.web.id`)' \
      -l "traefik.http.routers.apopos-https.entrypoints=websecure" \
      -l "traefik.http.routers.apopos-https.tls=true" \
      -l "traefik.http.routers.apopos-https.tls.certresolver=le" \
      -l "traefik.http.services.apopos.loadbalancer.server.port=8083" \
      "$IMAGE_NAME"

    echo "✅ $CONTAINER_NAME deployed!"
}

deploy_heidiweb() {
    local CONTAINER_NAME="heidiweb"
    local IMAGE_NAME="registry.codecipta.web.id/heidiweb:latest"

    echo ""
    echo "=========================================="
    echo "🚀 Deploying: $CONTAINER_NAME (via $ENGINE)"
    echo "=========================================="

    echo "⬇️  Pulling image: $IMAGE_NAME..."
    "$ENGINE" pull "$IMAGE_NAME"

    if [ "$("$ENGINE" ps -aq -f name=^/${CONTAINER_NAME}$)" ]; then
        echo "🛑 Removing old container: $CONTAINER_NAME..."
        "$ENGINE" rm -f "$CONTAINER_NAME"
    fi

    echo "▶️  Starting container: $CONTAINER_NAME..."
    "$ENGINE" run -d \
      --name "$CONTAINER_NAME" \
      --restart unless-stopped \
      --network traefik_default \
      -e GIN_MODE=release \
      -e DBM_PORT=8080 \
      -e PORT=8080 \
      -e APP_PORT=8080 \
      -e DBM_HOST=0.0.0.0 \
      -e DBM_APP_DB=/app/data/app.db \
      -e DBM_DEMO_DB=/app/data/demo_store.db \
      -e TZ=Asia/Jakarta \
      -v heidiweb-data:/app/data \
      --label "traefik.enable=true" \
      --label "traefik.docker.network=traefik_default" \
      --label 'traefik.http.routers.heidiweb-http.rule=Host(`heidiweb.codecipta.web.id`)' \
      --label "traefik.http.routers.heidiweb-http.entrypoints=web" \
      --label "traefik.http.routers.heidiweb-http.middlewares=heidiweb-redirect-ssl" \
      --label "traefik.http.middlewares.heidiweb-redirect-ssl.redirectscheme.scheme=https" \
      --label "traefik.http.middlewares.heidiweb-redirect-ssl.redirectscheme.permanent=true" \
      --label 'traefik.http.routers.heidiweb.rule=Host(`heidiweb.codecipta.web.id`)' \
      --label "traefik.http.routers.heidiweb.entrypoints=websecure" \
      --label "traefik.http.routers.heidiweb.tls=true" \
      --label "traefik.http.routers.heidiweb.tls.certresolver=le" \
      --label "traefik.http.services.heidiweb.loadbalancer.server.port=8080" \
      "$IMAGE_NAME"

    # Hubungkan ke backbone-network jika ada agar bisa mengakses DB internal (misal: mariadb, postgres)
    if "$ENGINE" network inspect backbone-network >/dev/null 2>&1; then
        echo "🔗 Connecting $CONTAINER_NAME to backbone-network..."
        "$ENGINE" network connect backbone-network "$CONTAINER_NAME" 2>/dev/null || true
    fi

    echo "✅ $CONTAINER_NAME deployed!"
}

# ----------------- Main Menu -----------------
CHOICE="$1"

if [ -z "$CHOICE" ]; then
    echo "=========================================="
    echo "         CODE CIPTA DEPLOYMENT MENU        "
    echo "=========================================="
    echo "🔧 Engine: $ENGINE"
    echo "------------------------------------------"
    echo "Pilih service yang ingin dideploy:"
    echo "  1) Sistem Travel (demo.sistemtravelmurah.web.id)"
    echo "  2) Code Cipta Web (codecipta.web.id)"
    echo "  3) Apopos App / Kasir Spesial (kasirspesial.web.id)"
    echo "  4) HeidiWeb Database Manager (heidiweb.codecipta.web.id)"
    echo "  5) Deploy Semua (All 4 Services)"
    echo "  6) Keluar / Cancel"
    echo "=========================================="
    read -rp "Masukkan pilihan [1-6]: " CHOICE
fi

case "$CHOICE" in
    1|travel|sistemtravel)
        deploy_sistemtravel
        ;;
    2|web|codecipta)
        deploy_codecipta_web
        ;;
    3|apopos|kasir|kasirspesial)
        deploy_apopos_app
        ;;
    4|heidiweb|dbm|database-manager)
        deploy_heidiweb
        ;;
    5|all|semua)
        deploy_sistemtravel
        deploy_codecipta_web
        deploy_apopos_app
        deploy_heidiweb
        ;;
    6|q|quit|exit)
        echo "❌ Batal deploy."
        exit 0
        ;;
    *)
        echo "⚠️ Pilihan tidak valid: $CHOICE"
        exit 1
        ;;
esac

# Cleanup dangling images
echo ""
echo "🧹 Cleaning up dangling/old images..."
"$ENGINE" image prune -f

echo ""
echo "Restarting traefik service"
"$ENGINE" restart traefik

echo ""
echo "=========================================="
echo "🎉 Status Container Terkini ($ENGINE):"
echo "=========================================="
"$ENGINE" ps --filter "name=sistemtravel" --filter "name=codecipta-web" --filter "name=apopos-app" --filter "name=heidiweb"
