#!/usr/bin/env bash
# Fresh disposable local processes; never runs against production accounts/data.
set -euo pipefail
scratch=$(mktemp -d)
pids=()
databases=()
loopback_alias_added=0
mock_llm_host=192.88.99.1
pg_port=${TEAMIE_CI_PG_PORT:-5432}
pg_user=${TEAMIE_CI_PG_USER:-postgres}
pg_password=${TEAMIE_CI_PG_PASSWORD:-ci-only-postgres}
http_base=${TEAMIE_CI_HTTP_BASE:-8080}
rpc_base=${TEAMIE_CI_RPC_BASE:-8880}
[[ $pg_port =~ ^[0-9]+$ && $http_base =~ ^[0-9]+$ && $rpc_base =~ ^[0-9]+$ && $pg_user =~ ^[a-zA-Z_][a-zA-Z0-9_]*$ ]] || exit 1
pg=(psql --host 127.0.0.1 --port "$pg_port" --username "$pg_user" --dbname postgres --set ON_ERROR_STOP=1)
cleanup() {
  for pid in "${pids[@]-}"; do [[ -n $pid ]] || continue; kill "$pid" 2>/dev/null || true; done
  for pid in "${pids[@]-}"; do [[ -n $pid ]] || continue; wait "$pid" 2>/dev/null || true; done
  for database in "${databases[@]-}"; do [[ -n $database ]] || continue; PGPASSWORD="$pg_password" "${pg[@]}" --command "DROP DATABASE $database;" >/dev/null || true; done
  if [[ $loopback_alias_added == 1 ]]; then
    sudo -n ip addr del "${mock_llm_host}/32" dev lo 2>/dev/null || ip addr del "${mock_llm_host}/32" dev lo 2>/dev/null || true
  fi
  rm -rf "$scratch"
}
trap cleanup EXIT
export APP_ORIGIN="http://127.0.0.1:$http_base" COOKIE_SECURE=false REDIS_ADDR=${TEAMIE_CI_REDIS_ADDR:-127.0.0.1:6379}
export BOOTSTRAP_INVITE_CODE=ci-agent-bootstrap-disposable-only
cp "$PWD/deploy/feature-flags.default.json" "$scratch/feature-flags.json"
export FEATURE_FLAGS_FILE="$scratch/feature-flags.json"
export IM_PRINCIPAL_CONTROL_TOKEN=ci-only-principal-control-credential IM_PRINCIPAL_RUNTIME_TOKEN=ci-only-principal-runtime-credential
export AGENT_RUNTIME_TOKEN=ci-only-agent-control-runtime-credential GATEWAY_RUNTIME_TOKEN=ci-only-model-gateway-runtime-credential
export SANDBOX_RUNTIME_TOKEN=ci-only-sandbox-runtime-credential
export GATEWAY_MASTER_KEY=abababababababababababababababababababababababababababababababab
export IDENTITY_RPC_ADDR="127.0.0.1:$((rpc_base+1))" CHAT_RPC_ADDR="127.0.0.1:$((rpc_base+2))"
export AGENT_CONTROL_RPC_ADDR="127.0.0.1:$((rpc_base+4))" GATEWAY_RPC_ADDR="127.0.0.1:$((rpc_base+6))" SANDBOX_RPC_ADDR="127.0.0.1:$((rpc_base+7))"
export GATEWAY_STREAM_URL="http://127.0.0.1:$((http_base+6))/internal/v1/chat/stream"
export IM_API_URL="http://127.0.0.1:$((http_base+2))"
export MARKETPLACE_API_URL="http://127.0.0.1:$((http_base+8))"
export IM_REALTIME_URL="http://127.0.0.1:$((http_base+3))"
if [[ ${TEAMIE_AGENT_SKIP_SANDBOX:-0} != 1 ]]; then
  : "${SANDBOX_TEST_RUNNER_IMAGE:?disposable CI runner image ID required}"
  export SANDBOX_RUNNER_IMAGE=$SANDBOX_TEST_RUNNER_IMAGE
fi
export SANDBOX_WORKSPACE_ROOT="$scratch/workspaces" SANDBOX_STATE_ROOT="$scratch/receipts"
for suffix in identity chat marketplace agent_control agent_runtime gateway; do
  database="agent_accept_$$_$suffix"
  PGPASSWORD="$pg_password" "${pg[@]}" --command "CREATE DATABASE $database;" >/dev/null
  databases+=("$database")
done
for service in identity chat realtime marketplace agent-control agent-runtime llm-gateway sandbox; do
  (cd "services/$service" && go build -o "$scratch/$service" ./cmd)
done
launch() {
  local service=$1 offset=$2 suffix=$3
  shift 3
  HTTP_ADDR=":$((http_base+offset))" DATABASE_URL="postgres://$pg_user:$pg_password@127.0.0.1:$pg_port/agent_accept_$$_$suffix?sslmode=disable" \
    "$@" "$scratch/$service" > "$scratch/$service.log" 2>&1 & pids+=("$!")
}
live_turn_enabled=0
mock_llm_cert=""
mock_llm_key=""
if [[ $(uname -s) == "Linux" ]]; then
  if command -v ip >/dev/null 2>&1 && command -v openssl >/dev/null 2>&1; then
    if sudo -n ip addr replace "${mock_llm_host}/32" dev lo 2>/dev/null || ip addr replace "${mock_llm_host}/32" dev lo 2>/dev/null; then
      loopback_alias_added=1
      mock_llm_cert="$scratch/mock-llm.crt"
      mock_llm_key="$scratch/mock-llm.key"
      openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \
        -keyout "$mock_llm_key" -out "$mock_llm_cert" \
        -days 1 -nodes -subj "/CN=${mock_llm_host}" \
        -addext "subjectAltName=IP:${mock_llm_host}" \
        -addext "basicConstraints=critical,CA:TRUE" \
        -addext "keyUsage=critical,digitalSignature,keyEncipherment,keyCertSign" \
        -addext "extendedKeyUsage=serverAuth" 2>/dev/null
      live_turn_enabled=1
    elif [[ ${CI:-} == "true" || ${GITHUB_ACTIONS:-} == "true" ]]; then
      echo "ERROR: Linux CI requires loopback alias ${mock_llm_host}/32 on lo for live turn acceptance." >&2
      exit 1
    else
      echo "SKIP: mock-upstream-LLM live turn acceptance requires CAP_NET_ADMIN for ${mock_llm_host}/32 on lo."
    fi
  elif [[ ${CI:-} == "true" || ${GITHUB_ACTIONS:-} == "true" ]]; then
    echo "ERROR: Linux CI requires ip and openssl for mock-upstream-LLM live turn acceptance." >&2
    exit 1
  else
    echo "SKIP: mock-upstream-LLM live turn acceptance requires ip and openssl."
  fi
else
  echo "SKIP: mock-upstream-LLM live turn acceptance runs on Linux CI (Go ignores SSL_CERT_FILE on macOS Keychain)."
fi
launch identity 1 identity env RPC_ADDR=":$((rpc_base+1))"
launch chat 2 chat env RPC_ADDR=":$((rpc_base+2))" REALTIME_RPC_ADDR="127.0.0.1:$((rpc_base+3))" REALTIME_RPC_TOKEN=ci-only-realtime-rpc-credential
launch realtime 3 unused env RPC_ADDR=":$((rpc_base+3))" REALTIME_RPC_TOKEN=ci-only-realtime-rpc-credential
launch marketplace 8 marketplace env
launch agent-control 4 agent_control env RPC_ADDR=":$((rpc_base+4))"
gateway_env=(env RPC_ADDR=":$((rpc_base+6))")
if [[ $live_turn_enabled == 1 ]]; then
  gateway_env+=("SSL_CERT_FILE=$mock_llm_cert")
fi
launch llm-gateway 6 gateway "${gateway_env[@]}"
offsets=(1 2 3 4 5 6 8)
if [[ ${TEAMIE_AGENT_SKIP_SANDBOX:-0} == 1 ]]; then
  echo 'SKIP: local diagnostic has no Docker supervisor; execution isolation is verified separately in required hosted CI.'
else
  launch sandbox 7 unused env RPC_ADDR=":$((rpc_base+7))"
  offsets+=(7)
fi
launch agent-runtime 5 agent_runtime env RPC_ADDR=":$((rpc_base+5))"
for offset in "${offsets[@]}"; do
  port=$((http_base+offset))
  ready=0
  for _ in {1..90}; do
    if curl --fail --silent "http://127.0.0.1:$port/readyz" -o /dev/null; then ready=1; break; fi
    sleep 1
  done
  if [[ $ready != 1 ]]; then
    # Only disposable fixture logs may be printed; production scripts never do this.
    cat "$scratch/"*.log
    echo "Disposable Agent service $port did not become ready." >&2; exit 1
  fi
done
TEAMIE_AGENT_ACCEPTANCE_DISPOSABLE=1 \
TEAMIE_AGENT_ACCEPTANCE_AUTH_RECEIPT="$scratch/auth-receipt.json" \
TEAMIE_ACCEPTANCE_URL="$APP_ORIGIN" TEAMIE_IDENTITY_URL="http://127.0.0.1:$((http_base+1))" \
TEAMIE_CHAT_URL="http://127.0.0.1:$((http_base+2))" TEAMIE_CONTROL_URL="http://127.0.0.1:$((http_base+4))" \
TEAMIE_GATEWAY_URL="http://127.0.0.1:$((http_base+6))" python3 ops/acceptance-agents.py

if [[ $live_turn_enabled == 1 ]]; then
  python3 - "$scratch/feature-flags.json" <<'PY'
import json, os, sys
path = sys.argv[1]
with open(path, "r", encoding="utf-8") as fh:
    data = json.load(fh)
data.setdefault("flags", {})["agents.presence.v1"] = False
tmp = path + ".tmp"
with open(tmp, "w", encoding="utf-8") as fh:
    json.dump(data, fh, indent=2)
os.replace(tmp, path)
PY
  if ! TEAMIE_AGENT_ACCEPTANCE_DISPOSABLE=1 \
    TEAMIE_AGENT_ACCEPTANCE_REUSE_AUTH_RECEIPT="$scratch/auth-receipt.json" \
    TEAMIE_LIVE_TURN_BIND_HOST="$mock_llm_host" \
    TEAMIE_LIVE_TURN_CERT="$mock_llm_cert" \
    TEAMIE_LIVE_TURN_KEY="$mock_llm_key" \
    TEAMIE_ACCEPTANCE_URL="$APP_ORIGIN" TEAMIE_IDENTITY_URL="http://127.0.0.1:$((http_base+1))" \
    TEAMIE_CHAT_URL="http://127.0.0.1:$((http_base+2))" TEAMIE_CONTROL_URL="http://127.0.0.1:$((http_base+4))" \
    TEAMIE_GATEWAY_URL="http://127.0.0.1:$((http_base+6))" python3 ops/acceptance-live-turn.py; then
    cat "$scratch/"*.log
    exit 1
  fi
fi
